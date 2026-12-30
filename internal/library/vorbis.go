package library

import (
	"bytes"
	"encoding/binary"
	"io"
	"os"
	"strings"
)

// dhowden/tag parses Vorbis TRACKNUMBER with strconv.Atoi, so the very common
// "3/12" form makes Track() return 0. We read the raw Vorbis comment block for
// FLAC and Ogg and fill in track/disc numbers whenever the library left them
// empty.

func fillVorbisNumbers(f *os.File, ext string, tm *tagMeta) {
	if tm.TrackNo != 0 && tm.Disc != 0 {
		return
	}
	var comments map[string]string
	switch ext {
	case ".flac":
		comments = flacVorbisComments(f)
	case ".ogg", ".oga", ".opus":
		comments = oggVorbisComments(f)
	}
	if comments == nil {
		return
	}
	if tm.TrackNo == 0 {
		tm.TrackNo = leadingInt(comments["tracknumber"])
	}
	if tm.Disc == 0 {
		tm.Disc = leadingInt(comments["discnumber"])
	}
}

func flacVorbisComments(f *os.File) map[string]string {
	off := skipID3v2(f)
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return nil
	}
	var magic [4]byte
	if _, err := io.ReadFull(f, magic[:]); err != nil || string(magic[:]) != "fLaC" {
		return nil
	}
	for i := 0; i < 64; i++ {
		var bh [4]byte
		if _, err := io.ReadFull(f, bh[:]); err != nil {
			return nil
		}
		last := bh[0]&0x80 != 0
		typ := bh[0] & 0x7f
		length := int(bh[1])<<16 | int(bh[2])<<8 | int(bh[3])
		if length > 16<<20 {
			return nil
		}
		if typ == 4 {
			buf := make([]byte, length)
			if _, err := io.ReadFull(f, buf); err != nil {
				return nil
			}
			return parseVorbisComment(buf)
		}
		if _, err := f.Seek(int64(length), io.SeekCurrent); err != nil {
			return nil
		}
		if last {
			return nil
		}
	}
	return nil
}

// readOggPage reads one Ogg page at off and returns its payload, header type,
// last lacing value (255 means the packet continues on the next page) and the
// offset of the following page.
func readOggPage(f *os.File, off int64) (payload []byte, htype, lastLace byte, next int64, ok bool) {
	var h [27]byte
	if n, _ := f.ReadAt(h[:], off); n < 27 || string(h[:4]) != "OggS" {
		return nil, 0, 0, 0, false
	}
	nsegs := int(h[26])
	if nsegs == 0 {
		return nil, 0, 0, 0, false
	}
	table := make([]byte, nsegs)
	if n, _ := f.ReadAt(table, off+27); n < nsegs {
		return nil, 0, 0, 0, false
	}
	total := 0
	for _, s := range table {
		total += int(s)
		lastLace = s
	}
	if total > 8<<20 {
		return nil, 0, 0, 0, false
	}
	payload = make([]byte, total)
	if n, _ := f.ReadAt(payload, off+27+int64(nsegs)); n < total {
		return nil, 0, 0, 0, false
	}
	return payload, h[5], lastLace, off + 27 + int64(nsegs) + int64(total), true
}

func oggVorbisComments(f *os.File) map[string]string {
	// Page 0 is the identification header; the comment header starts on page 1.
	_, _, _, off, ok := readOggPage(f, 0)
	if !ok {
		return nil
	}
	var comment []byte
	for i := 0; i < 8; i++ {
		payload, htype, last, next, ok := readOggPage(f, off)
		if !ok {
			return nil
		}
		if i == 0 && htype&0x01 != 0 { // comment packet must start on this page
			return nil
		}
		if i > 0 && htype&0x01 == 0 { // a continued packet must set the continuation bit
			return nil
		}
		comment = append(comment, payload...)
		off = next
		if last < 255 {
			break
		}
	}
	var block []byte
	switch {
	case bytes.HasPrefix(comment, []byte("\x03vorbis")):
		block = comment[7:]
	case bytes.HasPrefix(comment, []byte("OpusTags")):
		block = comment[8:]
	default:
		return nil
	}
	return parseVorbisComment(block)
}

// parseVorbisComment decodes a Vorbis comment block into lower-cased keys.
func parseVorbisComment(buf []byte) map[string]string {
	rd := bytes.NewReader(buf)
	vendorLen, err := readU32LE(rd)
	if err != nil || vendorLen > 4<<20 {
		return nil
	}
	if _, err := rd.Seek(int64(vendorLen), io.SeekCurrent); err != nil {
		return nil
	}
	count, err := readU32LE(rd)
	if err != nil || count > 1<<20 {
		return nil
	}
	out := make(map[string]string, count)
	for i := uint32(0); i < count; i++ {
		n, err := readU32LE(rd)
		if err != nil || uint64(n) > uint64(rd.Len()) {
			break
		}
		b := make([]byte, n)
		if _, err := io.ReadFull(rd, b); err != nil {
			break
		}
		if k, v, ok := strings.Cut(string(b), "="); ok {
			out[strings.ToLower(k)] = v
		}
	}
	return out
}

func readU32LE(r io.Reader) (uint32, error) {
	var b [4]byte
	if _, err := io.ReadFull(r, b[:]); err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint32(b[:]), nil
}
