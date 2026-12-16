package audiotag

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"
)

// Metadata holds basic audio tags and optional front cover artwork.
type Metadata struct {
	Title     string
	Artist    string
	Album     string
	Cover     []byte
	CoverMIME string
}

// WriteFile embeds metadata into an MP3 or FLAC file atomically.
// Unsupported formats are left untouched.
func WriteFile(path, audioType string, meta Metadata) error {
	if meta.Title == "" && meta.Artist == "" && meta.Album == "" && len(meta.Cover) == 0 {
		return nil
	}
	if len(meta.Cover) > 0 && meta.CoverMIME == "" {
		meta.CoverMIME = detectCoverMIME(meta.Cover)
	}
	switch strings.ToLower(strings.TrimPrefix(audioType, ".")) {
	case "mp3":
		return writeMP3(path, meta)
	case "flac":
		return writeFLAC(path, meta)
	default:
		return nil
	}
}

func detectCoverMIME(data []byte) string {
	mime := http.DetectContentType(data)
	if strings.HasPrefix(mime, "image/") {
		return mime
	}
	return "image/jpeg"
}

func writeMP3(path string, meta Metadata) error {
	src, err := os.Open(path)
	if err != nil {
		return err
	}
	skip, err := existingID3v2Size(src)
	if err != nil {
		_ = src.Close()
		return err
	}
	if _, err := src.Seek(skip, io.SeekStart); err != nil {
		_ = src.Close()
		return err
	}

	tag := buildID3v23(meta)
	return rewriteAtomic(path, src, func(dst io.Writer) error {
		if _, err := dst.Write(tag); err != nil {
			return err
		}
		_, err := io.Copy(dst, src)
		return err
	})
}

func existingID3v2Size(r io.ReadSeeker) (int64, error) {
	var hdr [10]byte
	n, err := io.ReadFull(r, hdr[:])
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if n < 10 || hdr[0] != 'I' || hdr[1] != 'D' || hdr[2] != '3' {
		return 0, nil
	}
	if hdr[3] == 0xff || hdr[4] == 0xff || hdr[6] >= 0x80 || hdr[7] >= 0x80 || hdr[8] >= 0x80 || hdr[9] >= 0x80 {
		return 0, nil
	}
	size := int64(hdr[6])<<21 | int64(hdr[7])<<14 | int64(hdr[8])<<7 | int64(hdr[9])
	total := int64(10) + size
	// ID3v2.4 footer flag (bit 4) adds 10 bytes.
	if hdr[3] >= 4 && hdr[5]&0x10 != 0 {
		total += 10
	}
	return total, nil
}

func buildID3v23(meta Metadata) []byte {
	var body bytes.Buffer
	if meta.Title != "" {
		writeID3TextFrame(&body, "TIT2", meta.Title)
	}
	if meta.Artist != "" {
		writeID3TextFrame(&body, "TPE1", meta.Artist)
	}
	if meta.Album != "" {
		writeID3TextFrame(&body, "TALB", meta.Album)
	}
	if len(meta.Cover) > 0 {
		writeID3APICFrame(&body, meta.CoverMIME, meta.Cover)
	}

	out := make([]byte, 10+body.Len())
	copy(out[0:3], "ID3")
	out[3] = 3 // ID3v2.3
	out[4] = 0
	out[5] = 0
	putSynchsafe(out[6:10], uint32(body.Len()))
	copy(out[10:], body.Bytes())
	return out
}

func writeID3TextFrame(dst *bytes.Buffer, id, text string) {
	u16 := utf16.Encode([]rune(text))
	payload := make([]byte, 1+2+len(u16)*2)
	payload[0] = 0x01 // UTF-16 with BOM
	payload[1] = 0xFF
	payload[2] = 0xFE
	for i, v := range u16 {
		binary.LittleEndian.PutUint16(payload[3+i*2:], v)
	}
	writeID3Frame(dst, id, payload)
}

func writeID3APICFrame(dst *bytes.Buffer, mime string, data []byte) {
	if mime == "" {
		mime = "image/jpeg"
	}
	payload := make([]byte, 0, 1+len(mime)+1+1+1+len(data))
	payload = append(payload, 0x00) // ISO-8859-1 for MIME & description
	payload = append(payload, []byte(mime)...)
	payload = append(payload, 0x00)
	payload = append(payload, 0x03) // Front cover
	payload = append(payload, 0x00) // Empty description
	payload = append(payload, data...)
	writeID3Frame(dst, "APIC", payload)
}

func writeID3Frame(dst *bytes.Buffer, id string, payload []byte) {
	var hdr [10]byte
	copy(hdr[0:4], id)
	binary.BigEndian.PutUint32(hdr[4:8], uint32(len(payload)))
	dst.Write(hdr[:])
	dst.Write(payload)
}

func putSynchsafe(dst []byte, v uint32) {
	dst[0] = byte((v >> 21) & 0x7f)
	dst[1] = byte((v >> 14) & 0x7f)
	dst[2] = byte((v >> 7) & 0x7f)
	dst[3] = byte(v & 0x7f)
}

type flacBlock struct {
	blockType byte
	data      []byte
}

func writeFLAC(path string, meta Metadata) error {
	src, err := os.Open(path)
	if err != nil {
		return err
	}

	var magic [4]byte
	if _, err := io.ReadFull(src, magic[:]); err != nil {
		_ = src.Close()
		return err
	}
	if string(magic[:]) != "fLaC" {
		_ = src.Close()
		return fmt.Errorf("audiotag: invalid flac header")
	}

	var kept []flacBlock
	for {
		var hdr [4]byte
		if _, err := io.ReadFull(src, hdr[:]); err != nil {
			_ = src.Close()
			return err
		}
		isLast := hdr[0]&0x80 != 0
		blockType := hdr[0] & 0x7f
		length := int(hdr[1])<<16 | int(hdr[2])<<8 | int(hdr[3])

		// Replace existing vorbis comments, pictures, and padding blocks.
		if blockType == 1 || blockType == 4 || blockType == 6 {
			if _, err := src.Seek(int64(length), io.SeekCurrent); err != nil {
				_ = src.Close()
				return err
			}
		} else {
			data := make([]byte, length)
			if _, err := io.ReadFull(src, data); err != nil {
				_ = src.Close()
				return err
			}
			kept = append(kept, flacBlock{blockType: blockType, data: data})
		}
		if isLast {
			break
		}
	}

	if vc := buildVorbisComment(meta); len(vc) > 0 && len(vc) <= 0xffffff {
		kept = append(kept, flacBlock{blockType: 4, data: vc})
	}
	if len(meta.Cover) > 0 {
		pic := buildFLACPicture(meta.CoverMIME, meta.Cover)
		if len(pic) <= 0xffffff {
			kept = append(kept, flacBlock{blockType: 6, data: pic})
		}
	}

	return rewriteAtomic(path, src, func(dst io.Writer) error {
		if _, err := dst.Write([]byte("fLaC")); err != nil {
			return err
		}
		for i, blk := range kept {
			var hdr [4]byte
			hdr[0] = blk.blockType & 0x7f
			if i == len(kept)-1 {
				hdr[0] |= 0x80
			}
			n := len(blk.data)
			hdr[1] = byte(n >> 16)
			hdr[2] = byte(n >> 8)
			hdr[3] = byte(n)
			if _, err := dst.Write(hdr[:]); err != nil {
				return err
			}
			if _, err := dst.Write(blk.data); err != nil {
				return err
			}
		}
		_, err := io.Copy(dst, src)
		return err
	})
}

func buildVorbisComment(meta Metadata) []byte {
	var comments []string
	if meta.Title != "" {
		comments = append(comments, "TITLE="+meta.Title)
	}
	if meta.Artist != "" {
		comments = append(comments, "ARTIST="+meta.Artist)
	}
	if meta.Album != "" {
		comments = append(comments, "ALBUM="+meta.Album)
	}
	if len(comments) == 0 {
		return nil
	}
	const vendor = "Lilt"
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.LittleEndian, uint32(len(vendor)))
	buf.WriteString(vendor)
	_ = binary.Write(&buf, binary.LittleEndian, uint32(len(comments)))
	for _, c := range comments {
		_ = binary.Write(&buf, binary.LittleEndian, uint32(len(c)))
		buf.WriteString(c)
	}
	return buf.Bytes()
}

func buildFLACPicture(mime string, data []byte) []byte {
	if mime == "" {
		mime = "image/jpeg"
	}
	var width, height uint32
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil {
		if cfg.Width > 0 {
			width = uint32(cfg.Width)
		}
		if cfg.Height > 0 {
			height = uint32(cfg.Height)
		}
	}
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.BigEndian, uint32(3)) // Front cover
	_ = binary.Write(&buf, binary.BigEndian, uint32(len(mime)))
	buf.WriteString(mime)
	_ = binary.Write(&buf, binary.BigEndian, uint32(0)) // Description length
	_ = binary.Write(&buf, binary.BigEndian, width)
	_ = binary.Write(&buf, binary.BigEndian, height)
	_ = binary.Write(&buf, binary.BigEndian, uint32(24)) // Color depth
	_ = binary.Write(&buf, binary.BigEndian, uint32(0))  // Indexed colors
	_ = binary.Write(&buf, binary.BigEndian, uint32(len(data)))
	buf.Write(data)
	return buf.Bytes()
}

func rewriteAtomic(path string, src io.Closer, write func(io.Writer) error) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".tag-*.tmp")
	if err != nil {
		_ = src.Close()
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	writeErr := write(tmp)
	closeTmpErr := tmp.Close()
	closeSrcErr := src.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeTmpErr != nil {
		return closeTmpErr
	}
	if closeSrcErr != nil {
		return closeSrcErr
	}
	if err := os.Rename(tmpPath, path); err != nil {
		if remErr := os.Remove(path); remErr != nil {
			return err
		}
		if err2 := os.Rename(tmpPath, path); err2 != nil {
			return err2
		}
	}
	cleanup = false
	return nil
}
