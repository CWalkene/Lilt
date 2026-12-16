package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/egoist/mygo"

	"lilt/internal/audiotag"
	"lilt/internal/network"
	"lilt/internal/qqmusic"
)

const (
	maxConcurrentDownloads = 3
	downloadProgressTick   = 120 * time.Millisecond
)

type downloadStatus string

const (
	downloadQueued   downloadStatus = "queued"
	downloadRunning  downloadStatus = "running"
	downloadTagging  downloadStatus = "tagging"
	downloadDone     downloadStatus = "done"
	downloadFailed   downloadStatus = "failed"
	downloadCanceled downloadStatus = "canceled"
)

type downloadItem struct {
	ID          string         `json:"id"`
	Track       qqmusic.Track  `json:"track"`
	Quality     string         `json:"quality"`
	ActualLevel string         `json:"actualLevel,omitempty"`
	Format      string         `json:"format,omitempty"`
	FilePath    string         `json:"filePath,omitempty"`
	FileSize    int64          `json:"fileSize,omitempty"`
	Received    int64          `json:"-"`
	Total       int64          `json:"-"`
	replacePath string
	Status      downloadStatus `json:"status"`
	Err         string         `json:"err,omitempty"`
	AddedAt     time.Time      `json:"addedAt"`
	FinishedAt  time.Time      `json:"finishedAt,omitempty"`
}

func (it *downloadItem) isActive() bool {
	return it.Status == downloadQueued || it.Status == downloadRunning || it.Status == downloadTagging
}

func (it *downloadItem) isInProgressTab() bool {
	return it.Status != downloadDone
}

func (it *downloadItem) progress() float64 {
	if it.Status == downloadDone || it.Status == downloadTagging {
		return 1
	}
	if it.Total <= 0 || it.Received <= 0 {
		return 0
	}
	p := float64(it.Received) / float64(it.Total)
	if p > 1 {
		return 1
	}
	return p
}

// Test hooks for download operations.
var (
	downloadSongURL    = qqmusic.SongURLContext
	downloadFetchCover = qqmusic.Fetch
	downloadHTTPClient = func() *http.Client {
		tr := network.DefaultTransport().Clone()
		tr.ResponseHeaderTimeout = 20 * time.Second
		return &http.Client{Transport: tr}
	}()
	openDownloadPath   = mygo.Shell.OpenPath
	revealDownloadFile = mygo.Shell.ShowItemInFolder
)

type downloadManager struct {
	items   []*downloadItem
	cancels map[string]context.CancelFunc
	running int
	path    string
	saveMu  sync.Mutex
	saving  bool
	pending []downloadItem
}

func downloadsIndexPath() (string, error) {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "downloads.json"), nil
}

func defaultDownloadDir() string {
	if dir, err := mygo.App.Path(mygo.PathMusic); err == nil && dir != "" {
		return filepath.Join(dir, "Lilt")
	}
	if dir, err := mygo.App.Path(mygo.PathUserData); err == nil && dir != "" {
		return filepath.Join(dir, "Downloads")
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, "Music", "Lilt")
	}
	return ""
}

func (a *app) downloadDir() string {
	if a.settings.DownloadDir != "" {
		return a.settings.DownloadDir
	}
	return defaultDownloadDir()
}

func (a *app) ensureDownloads() *downloadManager {
	if a.downloads == nil {
		a.downloads = &downloadManager{
			cancels: map[string]context.CancelFunc{},
		}
	}
	return a.downloads
}

func (a *app) loadDownloads() {
	dm := a.ensureDownloads()
	if dm.path == "" {
		if path, err := downloadsIndexPath(); err == nil {
			dm.path = path
		}
	}
	if dm.path == "" {
		return
	}
	data, err := os.ReadFile(dm.path)
	if err != nil {
		return
	}
	var loaded []*downloadItem
	if json.Unmarshal(data, &loaded) != nil {
		return
	}
	changed := false
	for _, it := range loaded {
		if it == nil || it.ID == "" {
			continue
		}
		if it.isActive() {
			// Incomplete downloads from a previous session become retryable.
			it.Status = downloadFailed
			it.Err = "下载已中断，可点击重试"
			changed = true
		}
		dm.items = append(dm.items, it)
	}
	if changed {
		a.saveDownloads()
	}
}

func (a *app) saveDownloads() {
	dm := a.downloads
	if dm == nil || dm.path == "" {
		return
	}
	snapshot := make([]downloadItem, 0, len(dm.items))
	for _, it := range dm.items {
		snapshot = append(snapshot, *it)
	}
	path := dm.path
	dm.saveMu.Lock()
	dm.pending = snapshot
	if dm.saving {
		dm.saveMu.Unlock()
		return
	}
	dm.saving = true
	dm.saveMu.Unlock()

	go func() {
		for {
			dm.saveMu.Lock()
			items := dm.pending
			dm.pending = nil
			if items == nil {
				dm.saving = false
				dm.saveMu.Unlock()
				return
			}
			dm.saveMu.Unlock()
			_ = saveJSONFile(path, items)
		}
	}()
}

func (a *app) saveDownloadsSync() {
	dm := a.downloads
	if dm == nil || dm.path == "" {
		return
	}
	snapshot := make([]downloadItem, 0, len(dm.items))
	for _, it := range dm.items {
		snapshot = append(snapshot, *it)
	}
	_ = saveJSONFile(dm.path, snapshot)
}

func (a *app) shutdownDownloads() {
	dm := a.downloads
	if dm == nil {
		return
	}
	for id, cancel := range dm.cancels {
		cancel()
		delete(dm.cancels, id)
	}
	for _, it := range dm.items {
		if it.isActive() {
			it.Status = downloadFailed
			it.Err = "下载已中断，可点击重试"
		}
	}
	a.saveDownloadsSync()
}

func downloadItemKey(tr qqmusic.Track) string {
	if tr.ID > 0 {
		return fmt.Sprintf("track-%d", tr.ID)
	}
	if tr.MID != "" {
		return "mid-" + tr.MID
	}
	return fmt.Sprintf("name-%s-%s", tr.Name, tr.ArtistNames())
}

func (dm *downloadManager) find(id string) *downloadItem {
	for _, it := range dm.items {
		if it.ID == id {
			return it
		}
	}
	return nil
}

func (a *app) downloadCounts() (done, active, failed int) {
	dm := a.downloads
	if dm == nil {
		return 0, 0, 0
	}
	for _, it := range dm.items {
		switch it.Status {
		case downloadDone:
			done++
		case downloadQueued, downloadRunning, downloadTagging:
			active++
		case downloadFailed, downloadCanceled:
			failed++
		}
	}
	return done, active, failed
}

func (a *app) isTrackDownloaded(trackID int64) bool {
	if trackID <= 0 || a.downloads == nil {
		return false
	}
	key := fmt.Sprintf("track-%d", trackID)
	it := a.downloads.find(key)
	if it == nil || it.Status != downloadDone || it.FilePath == "" {
		return false
	}
	return true
}

func (a *app) isTrackDownloading(trackID int64) bool {
	if trackID <= 0 || a.downloads == nil {
		return false
	}
	key := fmt.Sprintf("track-%d", trackID)
	it := a.downloads.find(key)
	return it != nil && it.isActive()
}

func (a *app) downloadedTrackLevel(trackID int64) string {
	if trackID <= 0 || a.downloads == nil {
		return ""
	}
	key := fmt.Sprintf("track-%d", trackID)
	it := a.downloads.find(key)
	if it == nil || it.Status != downloadDone || it.FilePath == "" {
		return ""
	}
	if it.ActualLevel != "" {
		return it.ActualLevel
	}
	return it.Quality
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
		text += " · " + formatBytes(o.size)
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
		opts = append(opts, downloadQualityOption{level: "standard", label: "标准 128k", ext: "mp3"})
	}
	return opts
}

func (a *app) enqueueDownloadWithQuality(tr qqmusic.Track, quality string) {
	if !tr.Playable() {
		a.toast = "该歌曲暂不支持下载"
		return
	}
	if quality == "" {
		quality = a.settings.Quality
	}
	if quality == "" {
		quality = "exhigh"
	}
	dm := a.ensureDownloads()
	key := downloadItemKey(tr)
	if existing := dm.find(key); existing != nil {
		if existing.isActive() {
			a.toast = "该歌曲已在下载队列中"
			return
		}
		if existing.Status == downloadDone && existing.FilePath != "" {
			if _, err := os.Stat(existing.FilePath); err == nil {
				curLevel := existing.ActualLevel
				if curLevel == "" {
					curLevel = existing.Quality
				}
				if curLevel == quality {
					a.toast = "该歌曲已是所选音质"
					return
				}
				existing.Track = tr
				existing.replacePath = existing.FilePath
				existing.Quality = quality
				existing.Status = downloadQueued
				existing.Err = ""
				existing.Received = 0
				existing.Total = 0
				existing.AddedAt = time.Now()
				a.saveDownloads()
				a.pumpDownloads()
				a.toast = "已加入队列，下载完成后将替换原文件"
				return
			}
		}
		existing.Track = tr
		existing.Quality = quality
		existing.Status = downloadQueued
		existing.Err = ""
		existing.Received = 0
		existing.Total = 0
		existing.AddedAt = time.Now()
		a.saveDownloads()
		a.pumpDownloads()
		a.toast = "已添加到下载队列"
		return
	}
	dm.items = append([]*downloadItem{{
		ID:      key,
		Track:   tr,
		Quality: quality,
		Status:  downloadQueued,
		AddedAt: time.Now(),
	}}, dm.items...)
	a.saveDownloads()
	a.pumpDownloads()
	a.toast = "已添加到下载队列"
}

func (a *app) enqueueDownload(tr qqmusic.Track) {
	if !tr.Playable() {
		a.toast = "该歌曲暂不支持下载"
		return
	}
	added, alreadyDone, alreadyQueued := a.addDownloadTracks([]qqmusic.Track{tr})
	switch {
	case added > 0:
		a.toast = "已添加到下载队列"
	case alreadyQueued > 0:
		a.toast = "该歌曲已在下载队列中"
	case alreadyDone > 0:
		a.toast = "该歌曲已下载"
	default:
		a.toast = "该歌曲暂不支持下载"
	}
}

func (a *app) enqueueDownloads(tracks []qqmusic.Track) {
	if len(tracks) == 0 {
		a.toast = "没有可下载的歌曲"
		return
	}
	added, alreadyDone, alreadyQueued := a.addDownloadTracks(tracks)
	switch {
	case added > 0:
		a.toast = fmt.Sprintf("已添加 %d 首歌曲到下载队列", added)
	case alreadyQueued > 0:
		a.toast = "所选歌曲均已在下载队列中"
	case alreadyDone > 0:
		a.toast = "所选歌曲均已下载"
	default:
		a.toast = "没有可下载的歌曲"
	}
}

func (a *app) addDownloadTracks(tracks []qqmusic.Track) (added, alreadyDone, alreadyQueued int) {
	dm := a.ensureDownloads()
	quality := a.settings.Quality
	if quality == "" {
		quality = "exhigh"
	}
	seen := make(map[string]struct{}, len(tracks))
	now := time.Now()
	for _, tr := range tracks {
		if !tr.Playable() {
			continue
		}
		key := downloadItemKey(tr)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}

		if existing := dm.find(key); existing != nil {
			if existing.isActive() {
				alreadyQueued++
				continue
			}
			if existing.Status == downloadDone {
				if existing.FilePath != "" {
					if _, err := os.Stat(existing.FilePath); err == nil {
						alreadyDone++
						continue
					}
				}
			}
			// Re-queue failed, canceled, or missing-file items.
			existing.Track = tr
			existing.Quality = quality
			existing.Status = downloadQueued
			existing.Err = ""
			existing.Received = 0
			existing.Total = 0
			existing.AddedAt = now
			added++
			continue
		}
		dm.items = append([]*downloadItem{{
			ID:      key,
			Track:   tr,
			Quality: quality,
			Status:  downloadQueued,
			AddedAt: now,
		}}, dm.items...)
		added++
	}
	if added > 0 {
		a.saveDownloads()
		a.pumpDownloads()
	}
	return added, alreadyDone, alreadyQueued
}

func (a *app) pumpDownloads() {
	dm := a.downloads
	if dm == nil {
		return
	}
	// Start oldest queued tasks first so playlists download in track order.
	for dm.running < maxConcurrentDownloads {
		var next *downloadItem
		for i := len(dm.items) - 1; i >= 0; i-- {
			if dm.items[i].Status == downloadQueued {
				next = dm.items[i]
				break
			}
		}
		if next == nil {
			break
		}
		a.startDownloadItem(next)
	}
}

func (a *app) startDownloadItem(it *downloadItem) {
	dm := a.ensureDownloads()
	ctx, cancel := context.WithCancel(context.Background())
	dm.cancels[it.ID] = cancel
	dm.running++
	it.Status = downloadRunning
	it.Err = ""
	it.Received = 0
	it.Total = 0

	dir := a.downloadDir()
	cache := a.pl.Cache
	tr := it.Track
	quality := it.Quality
	replacePath := it.replacePath
	id := it.ID

	go func() {
		defer cancel()
		res, err := a.executeDownload(ctx, id, tr, quality, dir, replacePath, cache)
		a.post(func() {
			dm := a.downloads
			if dm == nil {
				return
			}
			delete(dm.cancels, id)
			if dm.running > 0 {
				dm.running--
			}
			cur := dm.find(id)
			if cur != nil && cur.Status != downloadCanceled {
				if err != nil {
					if errors.Is(err, context.Canceled) {
						cur.Status = downloadCanceled
						cur.Err = "已取消"
					} else {
						cur.Status = downloadFailed
						cur.Err = formatDownloadError(err)
					}
				} else {
					if cur.replacePath != "" && cur.replacePath != res.path {
						_ = os.Remove(cur.replacePath)
					}
					cur.replacePath = ""
					cur.Status = downloadDone
					if res.track.ID > 0 {
						cur.Track = res.track
					}
					cur.ActualLevel = res.level
					cur.Format = res.format
					cur.FilePath = res.path
					cur.FileSize = res.size
					cur.Received = res.size
					cur.Total = res.size
					cur.Err = ""
					cur.FinishedAt = time.Now()
					// Move newly completed item to the top of the list.
					if idx := slices.Index(dm.items, cur); idx > 0 {
						copy(dm.items[1:idx+1], dm.items[:idx])
						dm.items[0] = cur
					}
				}
			}
			a.saveDownloads()
			a.pumpDownloads()
		})
	}()
}

type downloadResult struct {
	path   string
	size   int64
	level  string
	format string
	track  qqmusic.Track
}

func (a *app) executeDownload(ctx context.Context, id string, tr qqmusic.Track, quality, dir, replacePath string, cache interface {
	LookupSongFile(id int64, level string) (string, *qqmusic.Stream, bool)
	LookupCover(url string) ([]byte, bool)
}) (downloadResult, error) {
	if dir == "" {
		return downloadResult{}, errors.New("未设置有效的下载目录")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return downloadResult{}, fmt.Errorf("无法创建下载目录：%w", err)
	}

	var (
		stream     *qqmusic.Stream
		cachedPath string
	)
	if cache != nil && tr.ID > 0 {
		if path, st, ok := cache.LookupSongFile(tr.ID, quality); ok {
			cachedPath = path
			stream = st
		}
	}
	if stream == nil {
		st, err := downloadSongURL(ctx, tr.ID, quality)
		if err != nil {
			return downloadResult{}, err
		}
		stream = st
	}
	ext := strings.ToLower(strings.TrimPrefix(stream.Type, "."))
	if ext == "" {
		ext = "mp3"
	}

	partFile, err := os.CreateTemp(dir, ".lilt-dl-*.part")
	if err != nil {
		return downloadResult{}, fmt.Errorf("无法创建临时文件：%w", err)
	}
	partPath := partFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(partPath)
		}
	}()

	var written int64
	if cachedPath != "" {
		written, err = copyWithProgress(ctx, partFile, cachedPath, stream.Size, func(rec, total int64) {
			a.reportDownloadProgress(id, rec, total)
		})
	} else {
		written, err = fetchStreamToFile(ctx, partFile, stream.URL, stream.Size, func(rec, total int64) {
			a.reportDownloadProgress(id, rec, total)
		})
	}
	closeErr := partFile.Close()
	if err != nil {
		return downloadResult{}, err
	}
	if closeErr != nil {
		return downloadResult{}, closeErr
	}
	if written == 0 {
		return downloadResult{}, errors.New("下载的音频文件为空")
	}

	// Embed metadata and album cover before finalizing the filename.
	a.post(func() {
		if a.downloads != nil {
			if cur := a.downloads.find(id); cur != nil && cur.Status == downloadRunning {
				cur.Status = downloadTagging
			}
		}
	})

	coverData := fetchDownloadCover(ctx, tr.Album.PicURL, cache)
	meta := audiotag.Metadata{
		Title:  tr.Name,
		Artist: tr.ArtistNames(),
		Album:  tr.Album.Name,
		Cover:  coverData,
	}
	// Tagging errors are best-effort so a malformed upstream stream still saves.
	_ = audiotag.WriteFile(partPath, ext, meta)

	targetName := buildDownloadFilename(tr, ext)
	finalPath := filepath.Join(dir, targetName)
	if replacePath != "" && filepath.Clean(replacePath) == filepath.Clean(finalPath) {
		if err := replaceFile(partPath, finalPath); err != nil {
			return downloadResult{}, fmt.Errorf("无法保存文件：%w", err)
		}
	} else {
		finalPath = uniqueDownloadPath(dir, targetName)
		if err := os.Rename(partPath, finalPath); err != nil {
			return downloadResult{}, fmt.Errorf("无法保存文件：%w", err)
		}
	}
	cleanup = false

	info, err := os.Stat(finalPath)
	size := written
	if err == nil {
		size = info.Size()
	}
	var fullTrack qqmusic.Track
	if tr.ID > 0 && (tr.Size128 == 0 && tr.Size320 == 0 && tr.SizeFLAC == 0 && tr.SizeHiRes == 0 || tr.NeedsDetails) {
		if tracks, derr := qqmusic.SongDetails([]int64{tr.ID}); derr == nil && len(tracks) > 0 {
			fullTrack = tracks[0]
		}
	}
	return downloadResult{
		path:   finalPath,
		size:   size,
		level:  stream.Level,
		format: ext,
		track:  fullTrack,
	}, nil
}

func (a *app) reportDownloadProgress(id string, received, total int64) {
	a.post(func() {
		if a.downloads == nil {
			return
		}
		if cur := a.downloads.find(id); cur != nil && cur.Status == downloadRunning {
			cur.Received = received
			cur.Total = total
		}
	})
}

func copyWithProgress(ctx context.Context, dst io.Writer, srcPath string, hintSize int64, onProgress func(int64, int64)) (int64, error) {
	src, err := os.Open(srcPath)
	if err != nil {
		return 0, err
	}
	defer src.Close()
	total := hintSize
	if info, err := src.Stat(); err == nil && info.Size() > 0 {
		total = info.Size()
	}
	return copyReaderWithProgress(ctx, dst, src, total, onProgress)
}

func fetchStreamToFile(ctx context.Context, dst io.Writer, rawURL string, hintSize int64, onProgress func(int64, int64)) (int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", qqmusic.UserAgent)
	resp, err := downloadHTTPClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, fmt.Errorf("服务器返回 HTTP %d", resp.StatusCode)
	}
	total := hintSize
	if resp.ContentLength > 0 {
		total = resp.ContentLength
	}
	return copyReaderWithProgress(ctx, dst, resp.Body, total, onProgress)
}

func copyReaderWithProgress(ctx context.Context, dst io.Writer, src io.Reader, total int64, onProgress func(int64, int64)) (int64, error) {
	buf := make([]byte, 32*1024)
	var written int64
	lastTick := time.Now()
	if onProgress != nil {
		onProgress(0, total)
	}
	for {
		if err := ctx.Err(); err != nil {
			return written, err
		}
		n, rerr := src.Read(buf)
		if n > 0 {
			wn, werr := dst.Write(buf[:n])
			written += int64(wn)
			if werr != nil {
				return written, werr
			}
			if onProgress != nil && time.Since(lastTick) >= downloadProgressTick {
				lastTick = time.Now()
				onProgress(written, total)
			}
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				if onProgress != nil {
					onProgress(written, total)
				}
				return written, nil
			}
			return written, rerr
		}
	}
}

func fetchDownloadCover(ctx context.Context, picURL string, cache interface {
	LookupCover(url string) ([]byte, bool)
}) []byte {
	if picURL == "" || ctx.Err() != nil {
		return nil
	}
	coverURL := qqmusic.Sized(picURL, 600)
	if cache != nil {
		if data, ok := cache.LookupCover(coverURL); ok && len(data) > 0 {
			return data
		}
		if data, ok := cache.LookupCover(picURL); ok && len(data) > 0 {
			return data
		}
	}
	data, err := downloadFetchCover(coverURL)
	if err != nil || len(data) == 0 {
		return nil
	}
	return data
}

func (a *app) cancelDownload(id string) {
	dm := a.downloads
	if dm == nil {
		return
	}
	it := dm.find(id)
	if it == nil || !it.isActive() {
		return
	}
	it.Status = downloadCanceled
	it.Err = "已取消"
	if cancel, ok := dm.cancels[id]; ok {
		cancel()
	}
	a.saveDownloads()
	a.pumpDownloads()
}

func (a *app) cancelAllDownloads() {
	dm := a.downloads
	if dm == nil {
		return
	}
	for _, it := range dm.items {
		if it.isActive() {
			it.Status = downloadCanceled
			it.Err = "已取消"
			if cancel, ok := dm.cancels[it.ID]; ok {
				cancel()
			}
		}
	}
	a.saveDownloads()
}

func (a *app) retryDownload(id string) {
	dm := a.downloads
	if dm == nil {
		return
	}
	it := dm.find(id)
	if it == nil || it.isActive() || it.Status == downloadDone {
		return
	}
	if it.Quality == "" {
		it.Quality = a.settings.Quality
	}
	if it.Quality == "" {
		it.Quality = "exhigh"
	}
	it.Status = downloadQueued
	it.Err = ""
	it.Received = 0
	it.Total = 0
	a.saveDownloads()
	a.pumpDownloads()
}

func (a *app) retryAllFailedDownloads() {
	dm := a.downloads
	if dm == nil {
		return
	}
	quality := a.settings.Quality
	if quality == "" {
		quality = "exhigh"
	}
	changed := false
	for _, it := range dm.items {
		if it.Status == downloadFailed || it.Status == downloadCanceled {
			if it.Quality == "" {
				it.Quality = quality
			}
			it.Status = downloadQueued
			it.Err = ""
			it.Received = 0
			it.Total = 0
			changed = true
		}
	}
	if changed {
		a.saveDownloads()
		a.pumpDownloads()
	}
}

func (a *app) removeDownload(id string, deleteFile bool) {
	dm := a.downloads
	if dm == nil {
		return
	}
	idx := -1
	for i, it := range dm.items {
		if it.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return
	}
	it := dm.items[idx]
	if cancel, ok := dm.cancels[id]; ok {
		cancel()
	}
	if deleteFile && it.FilePath != "" {
		if err := os.Remove(it.FilePath); err != nil && !errors.Is(err, os.ErrNotExist) {
			a.toast = "无法删除本地文件"
			return
		}
	}
	dm.items = slices.Delete(dm.items, idx, idx+1)
	delete(a.downloadSelected, id)
	a.saveDownloads()
	a.pumpDownloads()
}

func (a *app) removeDownloads(ids []string, deleteFiles bool) (removed, failed int) {
	dm := a.downloads
	if dm == nil || len(ids) == 0 {
		return 0, 0
	}
	want := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		want[id] = struct{}{}
	}
	kept := dm.items[:0]
	for _, it := range dm.items {
		if _, ok := want[it.ID]; !ok {
			kept = append(kept, it)
			continue
		}
		if cancel, ok := dm.cancels[it.ID]; ok {
			cancel()
		}
		if deleteFiles && it.FilePath != "" {
			if err := os.Remove(it.FilePath); err != nil && !errors.Is(err, os.ErrNotExist) {
				failed++
				kept = append(kept, it)
				continue
			}
		}
		delete(a.downloadSelected, it.ID)
		removed++
	}
	dm.items = kept
	if removed > 0 {
		a.saveDownloads()
		a.pumpDownloads()
	}
	return removed, failed
}

func replaceFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	if err := os.Remove(dst); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Rename(src, dst)
}

func (a *app) redownloadItemWithQuality(id, quality string) bool {
	dm := a.downloads
	if dm == nil || id == "" {
		return false
	}
	it := dm.find(id)
	if it == nil || it.isActive() || !it.Track.Playable() {
		return false
	}
	if quality == "" {
		quality = a.settings.Quality
	}
	if quality == "" {
		quality = "exhigh"
	}
	if it.FilePath != "" {
		it.replacePath = it.FilePath
	}
	it.Quality = quality
	it.Status = downloadQueued
	it.Err = ""
	it.Received = 0
	it.Total = 0
	it.AddedAt = time.Now()
	a.saveDownloads()
	a.pumpDownloads()
	return true
}

func (a *app) retryDownloads(ids []string) int {
	dm := a.downloads
	if dm == nil || len(ids) == 0 {
		return 0
	}
	want := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		want[id] = struct{}{}
	}
	quality := a.settings.Quality
	if quality == "" {
		quality = "exhigh"
	}
	retried := 0
	for _, it := range dm.items {
		if _, ok := want[it.ID]; !ok {
			continue
		}
		if it.Status == downloadFailed || it.Status == downloadCanceled {
			if it.Quality == "" {
				it.Quality = quality
			}
			it.Status = downloadQueued
			it.Err = ""
			it.Received = 0
			it.Total = 0
			retried++
		}
	}
	if retried > 0 {
		a.saveDownloads()
		a.pumpDownloads()
	}
	return retried
}

func (a *app) cancelOrRemoveDownloads(ids []string) (canceled, removed int) {
	dm := a.downloads
	if dm == nil || len(ids) == 0 {
		return 0, 0
	}
	want := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		want[id] = struct{}{}
	}
	kept := dm.items[:0]
	for _, it := range dm.items {
		if _, ok := want[it.ID]; !ok {
			kept = append(kept, it)
			continue
		}
		if it.isActive() {
			it.Status = downloadCanceled
			it.Err = "已取消"
			if cancel, ok := dm.cancels[it.ID]; ok {
				cancel()
			}
			delete(a.downloadSelected, it.ID)
			canceled++
			kept = append(kept, it)
			continue
		}
		delete(a.downloadSelected, it.ID)
		removed++
	}
	dm.items = kept
	if canceled > 0 || removed > 0 {
		a.saveDownloads()
		a.pumpDownloads()
	}
	return canceled, removed
}

func (a *app) clearInactiveDownloads() {
	dm := a.downloads
	if dm == nil {
		return
	}
	kept := dm.items[:0]
	for _, it := range dm.items {
		if it.Status != downloadFailed && it.Status != downloadCanceled {
			kept = append(kept, it)
		}
	}
	dm.items = kept
	a.saveDownloads()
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
	// Keep filename comfortably within Windows/POSIX limits.
	runes := []rune(base)
	if len(runes) > 120 {
		base = strings.TrimSpace(string(runes[:120]))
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
	out := strings.TrimSpace(b.String())
	out = strings.TrimRight(out, ". ")
	return out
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
	case "higher":
		if ext == "" {
			ext = "MP3"
		}
		return "HQ · " + ext
	case "standard":
		if ext == "" {
			ext = "MP3"
		}
		return "128k · " + ext
	}
	return ext
}

func formatBytes(n int64) string {
	if n <= 0 {
		return "0 B"
	}
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case n >= gb:
		return fmt.Sprintf("%.2f GB", float64(n)/float64(gb))
	case n >= mb:
		return fmt.Sprintf("%.1f MB", float64(n)/float64(mb))
	case n >= kb:
		return fmt.Sprintf("%.0f KB", float64(n)/float64(kb))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
