package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo"

	"lilt/internal/audiotag"
	"lilt/internal/player"
	"lilt/internal/qqmusic"
)

const maxConcurrentDownloads = 3

type downloadTaskStatus string

const (
	taskQueued   downloadTaskStatus = "queued"
	taskRunning  downloadTaskStatus = "running"
	taskFailed   downloadTaskStatus = "failed"
	taskCanceled downloadTaskStatus = "canceled"
)

type downloadTask struct {
	Track   qqmusic.Track
	Quality string
	Status  downloadTaskStatus
	Err     string
	AddedAt time.Time
	cancel  context.CancelFunc
}

type downloadQueueState struct {
	tasks   []*downloadTask
	running int
}

type downloadQualityOption struct {
	level string
	label string
	ext   string
	size  int64
}

func (o downloadQualityOption) menuLabel(current bool) string {
	text := fmt.Sprintf("%s (.%s)", o.label, o.ext)
	if o.size > 0 {
		text += " · " + formatLocalSize(o.size)
	}
	if current {
		text += "（当前）"
	}
	return text
}

func trackQualityOptions(tr qqmusic.Track) []downloadQualityOption {
	hasSizes := tr.Size128 > 0 || tr.Size320 > 0 || tr.SizeFLAC > 0 || tr.SizeHiRes > 0
	if !hasSizes {
		return []downloadQualityOption{
			{level: "standard", label: "标准 128k", ext: "mp3"},
			{level: "exhigh", label: "极高 320k", ext: "mp3"},
			{level: "lossless", label: "无损", ext: "flac"},
		}
	}
	var opts []downloadQualityOption
	if tr.Size128 > 0 {
		opts = append(opts, downloadQualityOption{level: "standard", label: "标准 128k", ext: "mp3", size: tr.Size128})
	}
	if tr.Size320 > 0 {
		opts = append(opts, downloadQualityOption{level: "exhigh", label: "极高 320k", ext: "mp3", size: tr.Size320})
	}
	if tr.SizeFLAC > 0 {
		opts = append(opts, downloadQualityOption{level: "lossless", label: "无损", ext: "flac", size: tr.SizeFLAC})
	}
	if tr.SizeHiRes > 0 {
		opts = append(opts, downloadQualityOption{level: "hires", label: "Hi-Res", ext: "flac", size: tr.SizeHiRes})
	}
	if len(opts) == 0 {
		opts = append(opts, downloadQualityOption{level: "exhigh", label: "极高 320k", ext: "mp3"})
	}
	return opts
}

func defaultDownloadDir() string {
	if dir, err := mygo.App.Path(mygo.PathDownloads); err == nil && dir != "" {
		return dir
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, "Downloads")
	}
	return ""
}

func (a *app) downloadDir() string {
	if !a.mobile {
		if a.settings.DownloadDir != "" {
			return a.settings.DownloadDir
		}
		if dir := defaultDownloadDir(); dir != "" {
			return dir
		}
	}
	if a.downloads != nil {
		return a.downloads.AudioDirectory()
	}
	return ""
}

func (a *app) downloadedTrackLevel(id int64) string {
	if entry, ok := a.downloadedTrack(id); ok {
		return entry.Quality
	}
	return ""
}

func (a *app) findDownloadTask(id int64) *downloadTask {
	for _, task := range a.downloadQueue.tasks {
		if task.Track.ID == id {
			return task
		}
	}
	return nil
}

func (a *app) isTrackDownloading(id int64) bool {
	if a.isDownloading(id) {
		return true
	}
	task := a.findDownloadTask(id)
	return task != nil && (task.Status == taskQueued || task.Status == taskRunning)
}

func (a *app) downloadCounts() (done, active, failed int) {
	if a.downloads != nil {
		done = len(a.downloads.List())
	}
	for _, task := range a.downloadQueue.tasks {
		switch task.Status {
		case taskQueued, taskRunning:
			active++
		case taskFailed, taskCanceled:
			failed++
		}
	}
	return done, active, failed
}

func (a *app) enqueueDownloadWithQuality(tr qqmusic.Track, quality string) {
	if a.downloads == nil || tr.ID <= 0 || isLocalTrack(tr) {
		return
	}
	quality = downloadQuality(quality)
	if existing := a.findDownloadTask(tr.ID); existing != nil {
		if existing.Status == taskQueued || existing.Status == taskRunning {
			a.toast = "已在下载队列中"
			a.refreshView()
			return
		}
		existing.Track = tr
		existing.Quality = quality
		existing.Status = taskQueued
		existing.Err = ""
		existing.AddedAt = time.Now()
	} else {
		a.downloadQueue.tasks = append([]*downloadTask{{
			Track:   tr,
			Quality: quality,
			Status:  taskQueued,
			AddedAt: time.Now(),
		}}, a.downloadQueue.tasks...)
	}
	a.toast = "已加入下载队列"
	a.pumpDownloadQueue()
	a.refreshView()
}

func (a *app) enqueueDownloads(tracks []qqmusic.Track) {
	if a.downloads == nil || len(tracks) == 0 {
		return
	}
	quality := a.settings.downloadQuality()
	added, alreadyDone, alreadyQueued := 0, 0, 0
	for _, tr := range tracks {
		if tr.ID <= 0 || isLocalTrack(tr) || (!tr.Playable() && !a.isCached(tr.ID)) {
			continue
		}
		if _, ok := a.downloadedTrack(tr.ID); ok {
			alreadyDone++
			continue
		}
		if existing := a.findDownloadTask(tr.ID); existing != nil {
			if existing.Status == taskQueued || existing.Status == taskRunning {
				alreadyQueued++
				continue
			}
			existing.Track = tr
			existing.Quality = quality
			existing.Status = taskQueued
			existing.Err = ""
			existing.AddedAt = time.Now()
			added++
			continue
		}
		a.downloadQueue.tasks = append(a.downloadQueue.tasks, &downloadTask{
			Track:   tr,
			Quality: quality,
			Status:  taskQueued,
			AddedAt: time.Now(),
		})
		added++
	}
	switch {
	case added > 0 && alreadyDone > 0:
		a.toast = fmt.Sprintf("已加入 %d 首下载（跳过 %d 首已下载）", added, alreadyDone)
	case added > 0:
		a.toast = fmt.Sprintf("已加入 %d 首下载", added)
	case alreadyQueued > 0:
		a.toast = "所选歌曲已在下载队列中"
	case alreadyDone > 0:
		a.toast = "所选歌曲均已下载"
	default:
		a.toast = "没有可下载的歌曲"
	}
	a.pumpDownloadQueue()
	a.refreshView()
}

func (a *app) pumpDownloadQueue() {
	if a.downloads == nil || a.quitting {
		return
	}
	for a.downloadQueue.running < maxConcurrentDownloads {
		var next *downloadTask
		for _, task := range a.downloadQueue.tasks {
			if task.Status == taskQueued {
				next = task
				break
			}
		}
		if next == nil {
			return
		}
		a.startDownloadTask(next)
	}
}

func (a *app) startDownloadTask(task *downloadTask) {
	ctx, cancel := context.WithCancel(context.Background())
	task.Status = taskRunning
	task.Err = ""
	task.cancel = cancel
	a.downloadQueue.running++

	id := task.Track.ID
	tr := task.Track
	quality := task.Quality
	metaDir := a.downloads.Directory()
	audioDir := a.downloads.AudioDirectory()
	var cache *player.Cache
	if a.pl != nil {
		cache = a.pl.Cache
	}
	a.downloads.start(id)

	go func() {
		defer cancel()
		entry, err := fetchDownloadTo(ctx, metaDir, audioDir, cache, tr, quality)
		a.post(func() {
			a.downloads.finish(id)
			if a.downloadQueue.running > 0 {
				a.downloadQueue.running--
			}
			task.cancel = nil
			if errors.Is(err, context.Canceled) || task.Status == taskCanceled {
				task.Status = taskCanceled
				task.Err = "已取消"
				a.pumpDownloadQueue()
				a.refreshView()
				return
			}
			if err == nil {
				err = a.downloads.Put(entry)
			}
			if err != nil {
				task.Status = taskFailed
				task.Err = formatDownloadError(err)
			} else {
				a.removeDownloadTask(id)
				a.toast = fmt.Sprintf("下载完成：%s", tr.Name)
			}
			a.pumpDownloadQueue()
			a.refreshView()
		})
	}()
}

func (a *app) removeDownloadTask(id int64) {
	a.downloadQueue.tasks = slices.DeleteFunc(a.downloadQueue.tasks, func(t *downloadTask) bool {
		return t.Track.ID == id
	})
}

func (a *app) cancelDownloadByTrack(id int64) {
	task := a.findDownloadTask(id)
	if task == nil {
		return
	}
	if task.Status == taskRunning && task.cancel != nil {
		task.Status = taskCanceled
		task.Err = "已取消"
		task.cancel()
	} else {
		a.removeDownloadTask(id)
	}
	a.refreshView()
}

func (a *app) cancelAllDownloads() {
	kept := a.downloadQueue.tasks[:0]
	for _, task := range a.downloadQueue.tasks {
		switch task.Status {
		case taskRunning:
			task.Status = taskCanceled
			task.Err = "已取消"
			if task.cancel != nil {
				task.cancel()
			}
			kept = append(kept, task)
		case taskQueued:
			continue
		default:
			kept = append(kept, task)
		}
	}
	a.downloadQueue.tasks = kept
	a.refreshView()
}

func (a *app) retryDownloadTask(id int64) {
	task := a.findDownloadTask(id)
	if task == nil || (task.Status != taskFailed && task.Status != taskCanceled) {
		return
	}
	task.Status = taskQueued
	task.Err = ""
	a.pumpDownloadQueue()
	a.refreshView()
}

func (a *app) retryAllFailedDownloads() {
	changed := false
	for _, task := range a.downloadQueue.tasks {
		if task.Status == taskFailed || task.Status == taskCanceled {
			task.Status = taskQueued
			task.Err = ""
			changed = true
		}
	}
	if changed {
		a.pumpDownloadQueue()
		a.refreshView()
	}
}

func (a *app) clearFailedDownloads() {
	a.downloadQueue.tasks = slices.DeleteFunc(a.downloadQueue.tasks, func(t *downloadTask) bool {
		return t.Status == taskFailed || t.Status == taskCanceled
	})
	a.refreshView()
}

func (a *app) shutdownDownloads() {
	for _, task := range a.downloadQueue.tasks {
		if task.cancel != nil {
			task.cancel()
			task.cancel = nil
		}
	}
}

func embedDownloadTags(tr qqmusic.Track, entry *downloadedTrack) {
	if entry == nil || entry.FilePath == "" {
		return
	}
	format := strings.ToLower(entry.Format)
	if format != "mp3" && format != "flac" {
		return
	}
	// Skip non-audio test fixtures or corrupt files so headers are never prepended blindly.
	if !hasAudioHeader(entry.FilePath, format) {
		return
	}
	var cover []byte
	if entry.CoverPath != "" {
		cover, _ = os.ReadFile(entry.CoverPath)
	}
	meta := audiotag.Metadata{
		Title:  tr.Name,
		Artist: tr.ArtistNames(),
		Album:  tr.Album.Name,
		Cover:  cover,
	}
	if err := audiotag.WriteFile(entry.FilePath, format, meta); err != nil {
		return
	}
	if info, err := os.Stat(entry.FilePath); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
		entry.Size = info.Size()
	}
}

func hasAudioHeader(path, format string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var head [4]byte
	n, err := f.Read(head[:])
	if err != nil || n < 2 {
		return false
	}
	if format == "flac" {
		return n >= 4 && string(head[:4]) == "fLaC"
	}
	if n >= 3 && string(head[:3]) == "ID3" {
		return true
	}
	return head[0] == 0xff && (head[1]&0xe0) == 0xe0
}

func buildDownloadFilename(tr qqmusic.Track, ext string) string {
	artist := sanitizeFilename(tr.ArtistNames())
	title := sanitizeFilename(tr.Name)
	base := title
	if artist != "" && title != "" {
		base = artist + " - " + title
	} else if artist != "" {
		base = artist
	}
	if base == "" {
		base = fmt.Sprintf("track-%d", tr.ID)
	}
	runes := []rune(base)
	if len(runes) > 120 {
		base = strings.TrimSpace(string(runes[:120]))
	}
	ext = strings.TrimPrefix(strings.ToLower(ext), ".")
	if ext == "" {
		ext = "mp3"
	}
	return base + "." + ext
}

func sanitizeFilename(name string) string {
	var b strings.Builder
	b.Grow(len(name))
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			continue
		}
		switch r {
		case '<', '>', ':', '"', '/', '\\', '|', '?', '*':
			b.WriteByte('_')
		default:
			if unicode.IsSpace(r) {
				b.WriteByte(' ')
			} else {
				b.WriteRune(r)
			}
		}
	}
	return strings.Trim(strings.TrimSpace(b.String()), ". ")
}

func uniqueDownloadPath(dir, filename string) string {
	candidate := filepath.Join(dir, filename)
	if _, err := os.Stat(candidate); errors.Is(err, os.ErrNotExist) {
		return candidate
	}
	ext := filepath.Ext(filename)
	base := strings.TrimSuffix(filename, ext)
	for i := 2; i < 1000; i++ {
		next := filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, i, ext))
		if _, err := os.Stat(next); errors.Is(err, os.ErrNotExist) {
			return next
		}
	}
	return filepath.Join(dir, fmt.Sprintf("%s-%d%s", base, time.Now().Unix(), ext))
}

func formatDownloadError(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, qqmusic.ErrUnavailable) {
		return "暂无可用音源（可能受版权或会员限制）"
	}
	return err.Error()
}

func downloadQualityBadge(level, format string) string {
	ext := strings.ToUpper(strings.TrimPrefix(format, "."))
	switch level {
	case "hires":
		if ext == "" {
			ext = "FLAC"
		}
		return "Hi-Res · " + ext
	case "lossless":
		if ext == "" {
			ext = "FLAC"
		}
		return ext
	case "exhigh":
		if ext == "" {
			ext = "MP3"
		}
		return "320k · " + ext
	default:
		if ext == "" {
			ext = "MP3"
		}
		return "128k · " + ext
	}
}
