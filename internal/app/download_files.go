package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/egoist/mygo"

	"lilt/internal/audiotag"
	"lilt/internal/qqmusic"
)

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
	options := []downloadQualityOption{
		{level: "standard", label: "标准 128k", ext: "mp3", size: tr.Size128},
		{level: "exhigh", label: "极高 320k", ext: "mp3", size: tr.Size320},
		{level: "lossless", label: "无损", ext: "flac", size: tr.SizeFLAC},
		{level: "hires", label: "Hi-Res", ext: "flac", size: tr.SizeHiRes},
	}
	var available []downloadQualityOption
	for _, option := range options {
		if option.size > 0 {
			available = append(available, option)
		}
	}
	if len(available) == 0 {
		return options[:3]
	}
	return available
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

func (a *app) enqueueDownloadWithQuality(tr qqmusic.Track, quality string) {
	if a.downloads == nil {
		return
	}
	res := a.downloads.enqueue([]qqmusic.Track{tr}, quality, a.isCached, true)
	if msg := formatDownloadEnqueueToast(res); msg != "" {
		a.toast = msg
	}
	a.refreshDownloads()
	a.refreshView()
}

func embedDownloadTags(tr qqmusic.Track, entry *downloadedTrack) {
	if entry == nil || entry.FilePath == "" {
		return
	}
	format := strings.ToLower(entry.Format)
	if format != "mp3" && format != "flac" || !hasAudioHeader(entry.FilePath, format) {
		return
	}
	var cover []byte
	if entry.CoverPath != "" {
		cover, _ = os.ReadFile(entry.CoverPath)
	}
	meta := audiotag.Metadata{
		Title: tr.Name, Artist: tr.ArtistNames(), Album: tr.Album.Name, Cover: cover,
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
	return n >= 3 && string(head[:3]) == "ID3" || head[0] == 0xff && (head[1]&0xe0) == 0xe0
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

func reserveDownloadPath(dir, filename string) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	ext := filepath.Ext(filename)
	base := strings.TrimSuffix(filename, ext)
	for i := 1; i <= 1000; i++ {
		name := filename
		if i > 1 {
			name = fmt.Sprintf("%s (%d)%s", base, i, ext)
		}
		path := filepath.Join(dir, name)
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if err := f.Close(); err != nil {
			_ = os.Remove(path)
			return "", err
		}
		return path, nil
	}
	return "", fmt.Errorf("app: no available download filename for %q", filename)
}
