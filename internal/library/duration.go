package library

import (
	"bytes"
	"encoding/binary"
	"io"
	"math"
	"os"
	"strings"
)

// probeDuration reads the duration (seconds) straight from the container
// headers of the formats we can parse cheaply. It returns 0 when the format is
// unsupported or the header is damaged; the UI then shows "--:--" until mpv
// reports the real value during playback. A panic in a parser is contained.
func probeDuration(f *os.File, size int64, ext string) (dur float64) {
	defer func() {
		if recover() != nil {
			dur = 0
		}
	}()
	if size <= 0 {
		return 0
	}
	switch strings.ToLower(ext) {
	case ".mp3":
		return mp3Duration(f, size)
	case ".flac":
		return flacDuration(f)
	case ".m4a", ".m4b":
		return mp4Duration(f, size)
	case ".wav":
		return wavDuration(f, size)
	case ".ogg", ".oga", ".opus":
		return oggDuration(f, size)
	case ".aiff", ".aif":
		return aiffDuration(f)
	}
	return 0
}

// skipID3v2 returns the byte offset just past a leading ID3v2 tag, or 0 when
// the file does not start with one.
func skipID3v2(f *os.File) int64 {
	var h [10]byte
	n, _ := f.ReadAt(h[:], 0)
	if n < 10 || string(h[:3]) != "ID3" {
		return 0
	}
	size := int64(h[6]&0x7f)<<21 | int64(h[7]&0x7f)<<14 | int64(h[8]&0x7f)<<7 | int64(h[9]&0x7f)
	total := 10 + size
	if h[5]&0x10 != 0 { // footer present
		total += 10
	}
	return total
}

// ---- MP3 (MPEG audio frames, Xing/Info/VBRI VBR headers, CBR estimate) ----

var (
	mp3BRv1L1 = [16]int{0, 32, 64, 96, 128, 160, 192, 224, 256, 288, 320, 352, 384, 416, 448, 0}
	mp3BRv1L2 = [16]int{0, 32, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 384, 0}
	mp3BRv1L3 = [16]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 0}
	mp3BRv2L1 = [16]int{0, 32, 48, 56, 64, 80, 96, 112, 128, 144, 160, 176, 192, 224, 256, 0}
	mp3BRv2L2 = [16]int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, 0}
	mp3Rates  = [3]int{44100, 48000, 32000}
)

type mp3Header struct {
	bitrate         int // kbps
	sampleRate      int
	samplesPerFrame int
	sideInfo        int
	mono            bool
}

func parseMP3Header(b []byte) (mp3Header, bool) {
	if len(b) < 4 || b[0] != 0xFF || b[1]&0xE0 != 0xE0 {
		return mp3Header{}, false
	}
	verBits := int(b[1]>>3) & 3 // 3=MPEG1, 2=MPEG2, 0=MPEG2.5, 1=reserved
	layerBits := int(b[1]>>1) & 3
	if verBits == 1 || layerBits == 0 {
		return mp3Header{}, false
	}
	layer := 4 - layerBits // 1=I, 2=II, 3=III
	brIdx := int(b[2] >> 4)
	srIdx := int(b[2]>>2) & 3
	if brIdx == 0 || brIdx == 15 || srIdx == 3 {
		return mp3Header{}, false
	}

	var br int
	if verBits == 3 {
		switch layer {
		case 1:
			br = mp3BRv1L1[brIdx]
		case 2:
			br = mp3BRv1L2[brIdx]
		default:
			br = mp3BRv1L3[brIdx]
		}
	} else {
		if layer == 1 {
			br = mp3BRv2L1[brIdx]
		} else {
			br = mp3BRv2L2[brIdx]
		}
	}
	if br == 0 {
		return mp3Header{}, false
	}
	div := 1
	switch verBits {
	case 2:
		div = 2
	case 0:
		div = 4
	}
	sr := mp3Rates[srIdx] / div
	mono := (b[3]>>6)&3 == 3

	h := mp3Header{bitrate: br, sampleRate: sr, mono: mono}
	switch layer {
	case 1:
		h.samplesPerFrame = 384
	case 2:
		h.samplesPerFrame = 1152
	default:
		if verBits == 3 {
			h.samplesPerFrame = 1152
		} else {
			h.samplesPerFrame = 576
		}
	}
	switch {
	case verBits == 3 && mono:
		h.sideInfo = 17
	case verBits == 3:
		h.sideInfo = 32
	case mono:
		h.sideInfo = 9
	default:
		h.sideInfo = 17
	}
	return h, true
}

func mp3Duration(f *os.File, size int64) float64 {
	start := skipID3v2(f)
	if start >= size {
		return 0
	}
	n := size - start
	if n > 64*1024 {
		n = 64 * 1024
	}
	buf := make([]byte, n)
	m, _ := f.ReadAt(buf, start)
	buf = buf[:m]

	frameOff := -1
	var h mp3Header
	for i := 0; i+4 <= len(buf); i++ {
		if buf[i] != 0xFF || buf[i+1]&0xE0 != 0xE0 {
			continue
		}
		if hh, ok := parseMP3Header(buf[i : i+4]); ok {
			frameOff, h = i, hh
			break
		}
	}
	if frameOff < 0 {
		return 0
	}
	abs := start + int64(frameOff)
	sr := float64(h.sampleRate)

	// Xing / Info header lives just after the side info of the first frame.
	var xh [16]byte
	if k, _ := f.ReadAt(xh[:], abs+4+int64(h.sideInfo)); k >= 8 {
		if tag := string(xh[:4]); tag == "Xing" || tag == "Info" {
			flags := binary.BigEndian.Uint32(xh[4:8])
			if flags&1 != 0 && k >= 12 {
				if frames := binary.BigEndian.Uint32(xh[8:12]); frames > 0 {
					return float64(frames) * float64(h.samplesPerFrame) / sr
				}
			}
		}
	}
	// VBRI header (Fraunhofer encoder) sits at a fixed offset from the frame.
	var vb [18]byte
	if k, _ := f.ReadAt(vb[:], abs+4+32); k >= 18 && string(vb[:4]) == "VBRI" {
		if frames := binary.BigEndian.Uint32(vb[14:18]); frames > 0 {
			return float64(frames) * float64(h.samplesPerFrame) / sr
		}
	}

	// CBR estimate: subtract a trailing ID3v1 tag when present.
	audioBytes := size - abs
	if audioBytes > 128 {
		var tail [128]byte
		if k, _ := f.ReadAt(tail[:], size-128); k == 128 && string(tail[:3]) == "TAG" {
			audioBytes -= 128
		}
	}
	return float64(audioBytes) * 8 / (float64(h.bitrate) * 1000)
}

// ---- FLAC (STREAMINFO) ----

func flacDuration(f *os.File) float64 {
	off := skipID3v2(f)
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return 0
	}
	var magic [4]byte
	if _, err := io.ReadFull(f, magic[:]); err != nil || string(magic[:]) != "fLaC" {
		return 0
	}
	for i := 0; i < 64; i++ {
		var bh [4]byte
		if _, err := io.ReadFull(f, bh[:]); err != nil {
			return 0
		}
		last := bh[0]&0x80 != 0
		typ := bh[0] & 0x7f
		length := int(bh[1])<<16 | int(bh[2])<<8 | int(bh[3])
		if typ == 0 && length >= 18 {
			buf := make([]byte, length)
			if _, err := io.ReadFull(f, buf); err != nil {
				return 0
			}
			// bytes 10..17: sampleRate(20) channels(3) bps(5) totalSamples(36)
			v := binary.BigEndian.Uint64(buf[10:18])
			sr := int(v >> 44)
			total := int64(v & ((1 << 36) - 1))
			if sr > 0 && total > 0 {
				return float64(total) / float64(sr)
			}
			return 0
		}
		if _, err := f.Seek(int64(length), io.SeekCurrent); err != nil {
			return 0
		}
		if last {
			return 0
		}
	}
	return 0
}

// ---- WAV (fmt + data chunks) ----

func wavDuration(f *os.File, size int64) float64 {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return 0
	}
	var hdr [12]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil {
		return 0
	}
	if string(hdr[0:4]) != "RIFF" || string(hdr[8:12]) != "WAVE" {
		return 0
	}
	var byteRate uint32
	var dataSize int64 = -1
	for {
		var ch [8]byte
		if _, err := io.ReadFull(f, ch[:]); err != nil {
			break
		}
		id := string(ch[0:4])
		n := int64(binary.LittleEndian.Uint32(ch[4:8]))
		switch id {
		case "fmt ":
			if n < 16 || n > 1024 {
				if _, err := f.Seek(n+n%2, io.SeekCurrent); err != nil {
					return 0
				}
				continue
			}
			buf := make([]byte, n)
			if _, err := io.ReadFull(f, buf); err != nil {
				return 0
			}
			byteRate = binary.LittleEndian.Uint32(buf[8:12])
			if byteRate == 0 && len(buf) >= 16 {
				channels := int(binary.LittleEndian.Uint16(buf[2:4]))
				sr := int(binary.LittleEndian.Uint32(buf[4:8]))
				bits := int(binary.LittleEndian.Uint16(buf[14:16]))
				if channels > 0 && sr > 0 && bits > 0 {
					byteRate = uint32(channels * sr * bits / 8)
				}
			}
			if n%2 == 1 {
				if _, err := f.Seek(1, io.SeekCurrent); err != nil {
					return 0
				}
			}
			continue
		case "data":
			// A size of 0xFFFFFFFF means "until end of file" (RF64/streaming).
			if n == 0 || n == 0xFFFFFFFF {
				pos, _ := f.Seek(0, io.SeekCurrent)
				n = size - pos
			}
			dataSize = n
			if byteRate > 0 && dataSize >= 0 {
				return float64(dataSize) / float64(byteRate)
			}
			if _, err := f.Seek(dataSize+dataSize%2, io.SeekCurrent); err != nil {
				return 0
			}
			continue
		}
		if _, err := f.Seek(n+n%2, io.SeekCurrent); err != nil {
			break
		}
	}
	if dataSize >= 0 && byteRate > 0 {
		return float64(dataSize) / float64(byteRate)
	}
	return 0
}

// ---- MP4 / M4A (moov/mvhd) ----

func mp4Duration(f *os.File, size int64) float64 {
	off := int64(0)
	for off+8 <= size {
		var h [16]byte
		n, _ := f.ReadAt(h[:], off)
		if n < 8 {
			break
		}
		sz := int64(binary.BigEndian.Uint32(h[0:4]))
		typ := string(h[4:8])
		hdr := int64(8)
		switch sz {
		case 0:
			sz = size - off
		case 1:
			if n < 16 {
				break
			}
			sz = int64(binary.BigEndian.Uint64(h[8:16]))
			hdr = 16
		}
		if sz < hdr || off+sz > size {
			break
		}
		if typ == "moov" {
			return mp4MoovDuration(f, off+hdr, off+sz)
		}
		off += sz
	}
	return 0
}

func mp4MoovDuration(f *os.File, start, end int64) float64 {
	best := 0.0
	off := start
	for off+8 <= end {
		var h [16]byte
		n, _ := f.ReadAt(h[:], off)
		if n < 8 {
			break
		}
		sz := int64(binary.BigEndian.Uint32(h[0:4]))
		typ := string(h[4:8])
		hdr := int64(8)
		switch sz {
		case 0:
			sz = end - off
		case 1:
			if n < 16 {
				break
			}
			sz = int64(binary.BigEndian.Uint64(h[8:16]))
			hdr = 16
		}
		if sz < hdr || off+sz > end {
			break
		}
		if typ == "mvhd" {
			// version(1) flags(3) then timescale/duration
			buf := make([]byte, 32)
			k, _ := f.ReadAt(buf, off+hdr)
			if k >= 20 {
				buf = buf[:k]
				if buf[0] == 1 && len(buf) >= 32 {
					ts := binary.BigEndian.Uint32(buf[20:24])
					d := binary.BigEndian.Uint64(buf[24:32])
					if ts > 0 {
						best = float64(d) / float64(ts)
					}
				} else if buf[0] == 0 {
					ts := binary.BigEndian.Uint32(buf[12:16])
					d := binary.BigEndian.Uint32(buf[16:20])
					if ts > 0 {
						best = float64(d) / float64(ts)
					}
				}
			}
		}
		off += sz
	}
	return best
}

// ---- Ogg (Vorbis / Opus) ----

func oggDuration(f *os.File, size int64) float64 {
	var head [27]byte
	if k, _ := f.ReadAt(head[:], 0); k < 27 || string(head[:4]) != "OggS" {
		return 0
	}
	segs := int(head[26])
	table := make([]byte, segs)
	if k, _ := f.ReadAt(table, 27); k < segs {
		return 0
	}
	payloadLen := 0
	for _, s := range table {
		payloadLen += int(s)
	}
	payload := make([]byte, payloadLen)
	if k, _ := f.ReadAt(payload, int64(27+segs)); k < payloadLen {
		return 0
	}

	sampleRate := 0
	preSkip := int64(0)
	switch {
	case bytes.HasPrefix(payload, []byte("\x01vorbis")) && len(payload) >= 16:
		sampleRate = int(binary.LittleEndian.Uint32(payload[12:16]))
	case bytes.HasPrefix(payload, []byte("OpusHead")) && len(payload) >= 12:
		// Opus granule positions always count 48 kHz samples.
		sampleRate = 48000
		preSkip = int64(binary.LittleEndian.Uint16(payload[10:12]))
	default:
		return 0
	}
	if sampleRate <= 0 {
		return 0
	}

	tailLen := size
	if tailLen > 64*1024 {
		tailLen = 64 * 1024
	}
	tail := make([]byte, tailLen)
	if k, _ := f.ReadAt(tail, size-tailLen); k < 14 {
		return 0
	}
	idx := bytes.LastIndex(tail, []byte("OggS"))
	if idx < 0 || idx+14 > len(tail) {
		return 0
	}
	gran := int64(binary.LittleEndian.Uint64(tail[idx+6 : idx+14]))
	if gran <= 0 {
		return 0
	}
	if preSkip > 0 {
		gran -= preSkip
	}
	if gran <= 0 {
		return 0
	}
	return float64(gran) / float64(sampleRate)
}

// ---- AIFF / AIFF-C (COMM chunk, 80-bit extended sample rate) ----

func aiffDuration(f *os.File) float64 {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return 0
	}
	var hdr [12]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil {
		return 0
	}
	if string(hdr[0:4]) != "FORM" || (string(hdr[8:12]) != "AIFF" && string(hdr[8:12]) != "AIFC") {
		return 0
	}
	for {
		var ch [8]byte
		if _, err := io.ReadFull(f, ch[:]); err != nil {
			return 0
		}
		id := string(ch[0:4])
		n := int64(binary.BigEndian.Uint32(ch[4:8]))
		if id == "COMM" {
			if n < 18 || n > 1024 {
				return 0
			}
			buf := make([]byte, n)
			if _, err := io.ReadFull(f, buf); err != nil {
				return 0
			}
			frames := int64(binary.BigEndian.Uint32(buf[2:6]))
			rate := extended80(buf[8:18])
			if frames > 0 && rate > 0 {
				return float64(frames) / rate
			}
			return 0
		}
		if _, err := f.Seek(n+n%2, io.SeekCurrent); err != nil {
			return 0
		}
	}
}

// extended80 decodes the 80-bit IEEE 754 extended float used by AIFF.
func extended80(b []byte) float64 {
	exp := int(binary.BigEndian.Uint16(b[0:2]) & 0x7fff)
	mant := binary.BigEndian.Uint64(b[2:10])
	if exp == 0 || mant == 0 {
		return 0
	}
	return float64(mant) * math.Ldexp(1, exp-16383-63)
}
