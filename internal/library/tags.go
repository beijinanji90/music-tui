package library

import (
	"bytes"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	tag "github.com/dhowden/tag"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// fileMeta is everything we know about a file before it becomes a Track.
type fileMeta struct {
	Title       string
	Artist      string
	Album       string
	AlbumArtist string
	Genre       string
	Year        int
	TrackNo     int
	Disc        int
	Dur         float64
	Format      string
}

type tagMeta struct {
	Title       string
	Artist      string
	Album       string
	AlbumArtist string
	Genre       string
	Year        int
	TrackNo     int
	Disc        int
}

// readFileMeta extracts metadata for one file. It never fails: unreadable or
// malformed files fall back to the file name, directory and zero duration.
func readFileMeta(path string, size int64) (m fileMeta) {
	stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	fbTitle, fbArtist := parseFileName(stem)
	fallback := fileMeta{
		Title:  fbTitle,
		Artist: fbArtist,
		Album:  filepath.Base(filepath.Dir(path)),
		Format: formatLabel(filepath.Ext(path)),
	}
	m = fallback
	// Last line of defence: even a panic inside a tag accessor or a malformed
	// header must only degrade this one file to its file-name metadata.
	defer func() {
		if recover() != nil {
			m = fallback
		}
	}()

	f, err := os.Open(path)
	if err != nil {
		return m
	}
	defer f.Close()

	if tm, ok := readTagMeta(f, filepath.Ext(path)); ok {
		if v := cleanText(tm.Title); v != "" {
			m.Title = v
		}
		if v := cleanText(tm.Artist); v != "" {
			m.Artist = v
		}
		if v := cleanText(tm.Album); v != "" {
			m.Album = v
		}
		m.AlbumArtist = cleanText(tm.AlbumArtist)
		m.Genre = cleanText(tm.Genre)
		m.Year = tm.Year
		m.TrackNo = tm.TrackNo
		m.Disc = tm.Disc
	}
	m.Dur = probeDuration(f, size, filepath.Ext(path))
	return m
}

// readTagMeta reads tags for formats dhowden/tag understands, plus WAV (RIFF
// INFO and embedded ID3 chunks), which it does not.
func readTagMeta(f *os.File, ext string) (out tagMeta, ok bool) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return tagMeta{}, false
	}
	if strings.EqualFold(ext, ".wav") {
		return readWAVTags(f)
	}
	md, good := readTagMetadata(f)
	if !good {
		return tagMeta{}, false
	}
	tm := metaFromTag(md)
	// The file position after ReadFrom is unspecified; helpers seek themselves.
	switch strings.ToLower(ext) {
	case ".flac", ".ogg", ".oga", ".opus":
		fillVorbisNumbers(f, strings.ToLower(ext), &tm)
	}
	return tm, true
}

// readTagMetadata wraps tag.ReadFrom with a panic guard: a damaged frame in a
// single file must never take the whole scan down.
func readTagMetadata(f *os.File) (md tag.Metadata, ok bool) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, false
	}
	defer func() {
		if recover() != nil {
			md, ok = nil, false
		}
	}()
	m, err := tag.ReadFrom(f)
	if err != nil || m == nil {
		return nil, false
	}
	return m, true
}

func metaFromTag(m tag.Metadata) tagMeta {
	trackNo, _ := m.Track()
	disc, _ := m.Disc()
	return tagMeta{
		Title:       m.Title(),
		Artist:      m.Artist(),
		Album:       m.Album(),
		AlbumArtist: m.AlbumArtist(),
		Genre:       m.Genre(),
		Year:        m.Year(),
		TrackNo:     trackNo,
		Disc:        disc,
	}
}

// parseFileName splits "Artist - Title" and strips a leading track number
// ("01 - ", "02. ", "03_"). Used only when tags are missing or incomplete.
func parseFileName(stem string) (title, artist string) {
	stem = strings.TrimSpace(stem)
	if s := stripTrackNo(stem); s != "" {
		stem = s
	}
	title = stem
	if i := strings.Index(stem, " - "); i > 0 {
		artist = strings.TrimSpace(stem[:i])
		title = strings.TrimSpace(stem[i+3:])
	}
	if title == "" {
		title = strings.TrimSpace(stem)
	}
	return title, artist
}

func stripTrackNo(s string) string {
	i := 0
	for i < len(s) && i < 3 && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == 0 || i >= len(s) {
		return s
	}
	// Allow spaces between the number and an explicit separator ("01 - Title"),
	// but reject a bare space ("7 Years" is a title, not track 7).
	j := i
	for j < len(s) && s[j] == ' ' {
		j++
	}
	if j >= len(s) {
		return s
	}
	switch s[j] {
	case '.', '_', '-':
	default:
		return s
	}
	rest := strings.TrimLeft(s[j+1:], " ._-")
	if rest == "" {
		return s
	}
	return rest
}

func formatLabel(ext string) string {
	switch strings.ToLower(ext) {
	case ".aif", ".aiff":
		return "AIFF"
	case ".oga", ".ogg":
		return "OGG"
	default:
		return strings.ToUpper(strings.TrimPrefix(ext, "."))
	}
}

func cleanText(s string) string {
	s = strings.ReplaceAll(s, "\x00", "")
	return strings.TrimSpace(s)
}

// ---- WAV: RIFF LIST/INFO and embedded ID3 chunk ----

func readWAVTags(f *os.File) (tagMeta, bool) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return tagMeta{}, false
	}
	var hdr [12]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil {
		return tagMeta{}, false
	}
	if string(hdr[0:4]) != "RIFF" || string(hdr[8:12]) != "WAVE" {
		return tagMeta{}, false
	}

	var out tagMeta
	found := false
	for {
		var ch [8]byte
		if _, err := io.ReadFull(f, ch[:]); err != nil {
			break
		}
		id := string(ch[0:4])
		size := int64(binary.LittleEndian.Uint32(ch[4:8]))

		switch id {
		case "LIST":
			if size >= 4 && size <= 4<<20 {
				buf := make([]byte, size)
				if _, err := io.ReadFull(f, buf); err != nil {
					break
				}
				if string(buf[0:4]) == "INFO" {
					if info, ok := parseRIFFInfo(buf[4:]); ok {
						mergeTagMeta(&out, info)
						found = true
					}
				}
			} else {
				if _, err := f.Seek(size, io.SeekCurrent); err != nil {
					return out, found
				}
			}
		case "id3 ", "ID3 ":
			if size > 0 && size <= 16<<20 {
				buf := make([]byte, size)
				if _, err := io.ReadFull(f, buf); err == nil {
					if md, ok := safeID3(buf); ok {
						t := metaFromTag(md)
						mergeTagMeta(&out, t)
						found = true
					}
				}
			} else if _, err := f.Seek(size, io.SeekCurrent); err != nil {
				return out, found
			}
		default:
			if _, err := f.Seek(size, io.SeekCurrent); err != nil {
				return out, found
			}
		}
		if size%2 == 1 {
			if _, err := f.Seek(1, io.SeekCurrent); err != nil {
				return out, found
			}
		}
	}
	return out, found
}

func safeID3(buf []byte) (md tag.Metadata, ok bool) {
	defer func() {
		if recover() != nil {
			md, ok = nil, false
		}
	}()
	m, err := tag.ReadID3v2Tags(bytes.NewReader(buf))
	if err != nil || m == nil {
		return nil, false
	}
	return m, true
}

func mergeTagMeta(dst *tagMeta, src tagMeta) {
	if v := cleanText(src.Title); v != "" {
		dst.Title = v
	}
	if v := cleanText(src.Artist); v != "" {
		dst.Artist = v
	}
	if v := cleanText(src.Album); v != "" {
		dst.Album = v
	}
	if v := cleanText(src.AlbumArtist); v != "" {
		dst.AlbumArtist = v
	}
	if v := cleanText(src.Genre); v != "" {
		dst.Genre = v
	}
	if src.Year > 0 {
		dst.Year = src.Year
	}
	if src.TrackNo > 0 {
		dst.TrackNo = src.TrackNo
	}
	if src.Disc > 0 {
		dst.Disc = src.Disc
	}
}

func parseRIFFInfo(buf []byte) (tagMeta, bool) {
	var out tagMeta
	found := false
	for len(buf) >= 8 {
		id := string(buf[0:4])
		n := int(binary.LittleEndian.Uint32(buf[4:8]))
		buf = buf[8:]
		if n > len(buf) {
			n = len(buf)
		}
		val := cleanText(decodeInfoText(buf[:n]))
		buf = buf[n:]
		if n%2 == 1 && len(buf) > 0 {
			buf = buf[1:]
		}
		switch id {
		case "INAM":
			if val != "" {
				out.Title, found = val, true
			}
		case "IART":
			if val != "" {
				out.Artist, found = val, true
			}
		case "IPRD":
			if val != "" {
				out.Album, found = val, true
			}
		case "IGNR":
			if val != "" {
				out.Genre, found = val, true
			}
		case "ICRD":
			if v := leadingInt(val); v > 0 {
				out.Year, found = v, true
			}
		case "ITRK", "IPRT":
			if v := leadingInt(val); v > 0 {
				out.TrackNo, found = v, true
			}
		}
	}
	return out, found
}

// decodeInfoText handles the UTF-8 that modern tools write as well as the GBK
// still found in RIFF files tagged on Chinese Windows systems.
func decodeInfoText(b []byte) string {
	b = bytes.TrimRight(b, "\x00")
	b = bytes.TrimSpace(b)
	if len(b) == 0 || utf8.Valid(b) {
		return string(b)
	}
	if dec, err := simplifiedchinese.GBK.NewDecoder().Bytes(b); err == nil {
		return string(bytes.TrimSpace(dec))
	}
	return strings.ToValidUTF8(string(b), "")
}

// leadingInt parses "3", "3/12" or "2020-05-01" into their leading integer.
func leadingInt(s string) int {
	s = strings.TrimSpace(s)
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == 0 {
		return 0
	}
	n, _ := strconv.Atoi(s[:i])
	return n
}
