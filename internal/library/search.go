package library

import (
	"sort"
	"strings"
	"unicode"

	"github.com/mozillazg/go-pinyin"
)

// keySet holds the searchable forms of one text field:
//
//	raw — lower-cased original text, whitespace collapsed
//	py  — lower-case pinyin of Han characters joined with the Latin letters
//	ini — first letter of each Han syllable, Latin letters kept as-is
//
// e.g. "周杰伦 Jay" → raw "周杰伦 jay", py "zhoujielunjay", ini "zjljay".
type keySet struct {
	raw string
	py  string
	ini string
}

// SortMode selects the order of the library list.
type SortMode int

const (
	SortPath SortMode = iota
	SortTitle
	SortArtist
	SortAlbum
	SortYear
	SortDur
	SortModeCount
)

var sortLabels = [...]string{
	SortPath:   "按目录顺序",
	SortTitle:  "按歌名",
	SortArtist: "按歌手",
	SortAlbum:  "按专辑",
	SortYear:   "按年份（新→旧）",
	SortDur:    "按时长",
}

func (s SortMode) String() string {
	if int(s) < 0 || int(s) >= len(sortLabels) {
		return "按目录顺序"
	}
	return sortLabels[s]
}

// Next cycles through all sort modes.
func (s SortMode) Next() SortMode {
	return SortMode((int(s) + 1) % int(SortModeCount))
}

// ParseSortMode maps command-line names to a SortMode.
func ParseSortMode(name string) (SortMode, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "path", "dir", "":
		return SortPath, true
	case "title", "name":
		return SortTitle, true
	case "artist":
		return SortArtist, true
	case "album":
		return SortAlbum, true
	case "year":
		return SortYear, true
	case "duration", "dur", "time":
		return SortDur, true
	}
	return SortPath, false
}

var pinyinArgs = pinyin.NewArgs()

// makeKeys converts s into (pinyin, initials). Han characters are looked up
// one by one (go-pinyin uses its default reading for polyphonic characters);
// ASCII letters and digits are kept, punctuation and spaces dropped.
func makeKeys(s string) (py, ini string) {
	var p, in strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			p.WriteRune(r)
			in.WriteRune(r)
		case r < 128:
			// ASCII punctuation and spaces are separators only.
		case unicode.Is(unicode.Han, r):
			if syl := pinyin.SinglePinyin(r, pinyinArgs); len(syl) > 0 && syl[0] != "" {
				p.WriteString(syl[0])
				in.WriteByte(syl[0][0])
			}
		}
	}
	return p.String(), in.String()
}

func normalizeRaw(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(s))), " ")
}

func computeKeySet(s string) keySet {
	py, ini := makeKeys(s)
	return keySet{raw: normalizeRaw(s), py: py, ini: ini}
}

// ensureKeys fills keys for tracks that were constructed by hand instead of
// through the scanner (tests, callers of SortTracks). Cheap when already set.
func ensureKeys(tracks []*Track) {
	for _, t := range tracks {
		for i, s := range [3]string{t.Title, t.Artist, t.Album} {
			if t.keys[i].raw == "" && strings.TrimSpace(s) != "" {
				t.keys[i] = computeKeySet(s)
			}
		}
	}
}

// SortTracks orders tracks in place according to mode.
func SortTracks(tracks []*Track, mode SortMode) {
	ensureKeys(tracks)
	switch mode {
	case SortTitle:
		sort.SliceStable(tracks, func(i, j int) bool { return lessTitle(tracks[i], tracks[j]) })
	case SortArtist:
		sort.SliceStable(tracks, func(i, j int) bool { return lessArtist(tracks[i], tracks[j]) })
	case SortAlbum:
		sort.SliceStable(tracks, func(i, j int) bool { return lessAlbum(tracks[i], tracks[j]) })
	case SortYear:
		sort.SliceStable(tracks, func(i, j int) bool { return lessYear(tracks[i], tracks[j]) })
	case SortDur:
		sort.SliceStable(tracks, func(i, j int) bool { return lessDur(tracks[i], tracks[j]) })
	default:
		sortByPath(tracks)
	}
}

func cmpStr(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func lessTitle(a, b *Track) bool {
	if c := cmpStr(a.keys[0].py, b.keys[0].py); c != 0 {
		return c < 0
	}
	if c := cmpStr(a.keys[0].raw, b.keys[0].raw); c != 0 {
		return c < 0
	}
	if a.Rel != b.Rel {
		return a.Rel < b.Rel
	}
	return a.Path < b.Path
}

func lessTrackNo(a, b *Track) bool {
	switch {
	case a.Disc != b.Disc:
		return a.Disc < b.Disc
	case a.TrackNo == b.TrackNo:
		return false
	case a.TrackNo == 0:
		return false // unknown track numbers go after numbered ones
	case b.TrackNo == 0:
		return true
	default:
		return a.TrackNo < b.TrackNo
	}
}

func lessAlbumCore(a, b *Track) bool {
	if c := cmpStr(a.keys[2].py, b.keys[2].py); c != 0 {
		return c < 0
	}
	if c := cmpStr(a.keys[2].raw, b.keys[2].raw); c != 0 {
		return c < 0
	}
	return false
}

func lessAlbum(a, b *Track) bool {
	if lessAlbumCore(a, b) {
		return true
	}
	if lessAlbumCore(b, a) {
		return false
	}
	if a.Disc != b.Disc || a.TrackNo != b.TrackNo {
		return lessTrackNo(a, b)
	}
	return lessTitle(a, b)
}

func lessArtist(a, b *Track) bool {
	ea, eb := a.keys[1].py == "", b.keys[1].py == ""
	if ea != eb {
		return !ea // tracks with an artist come before unknown-artist ones
	}
	if c := cmpStr(a.keys[1].py, b.keys[1].py); c != 0 {
		return c < 0
	}
	if lessAlbumCore(a, b) {
		return true
	}
	if lessAlbumCore(b, a) {
		return false
	}
	if a.Disc != b.Disc || a.TrackNo != b.TrackNo {
		return lessTrackNo(a, b)
	}
	return lessTitle(a, b)
}

func lessYear(a, b *Track) bool {
	if a.Year != b.Year {
		if a.Year == 0 {
			return false // unknown year last
		}
		if b.Year == 0 {
			return true
		}
		return a.Year > b.Year // newest first
	}
	return lessAlbum(a, b)
}

func lessDur(a, b *Track) bool {
	if a.Dur != b.Dur {
		if a.Dur <= 0 {
			return false // unknown duration last
		}
		if b.Dur <= 0 {
			return true
		}
		return a.Dur < b.Dur
	}
	return lessTitle(a, b)
}

// Search filters tracks by a free-text query. Each whitespace-separated token
// must match the title, artist or album—either literally, by full pinyin or by
// pinyin initials. Matches are ranked by relevance (title exact > title prefix
// > title contains > artist > album), and equal scores keep the library order.
func Search(tracks []*Track, query string) []*Track {
	q := normalizeRaw(query)
	if q == "" {
		return tracks
	}
	tokens := strings.Fields(q)

	type hit struct {
		t     *Track
		score int
	}
	hits := make([]hit, 0, 16)
	for _, t := range tracks {
		if score, ok := scoreTrack(t, tokens, q); ok {
			hits = append(hits, hit{t, score})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })

	out := make([]*Track, len(hits))
	for i, h := range hits {
		out[i] = h.t
	}
	return out
}

func scoreTrack(t *Track, tokens []string, whole string) (int, bool) {
	var fields [3]keySet
	fields[0], fields[1], fields[2] = t.keys[0], t.keys[1], t.keys[2]
	for i, s := range [3]string{t.Title, t.Artist, t.Album} {
		if fields[i].raw == "" && strings.TrimSpace(s) != "" {
			fields[i] = computeKeySet(s)
		}
	}

	total := 0
	for _, tok := range tokens {
		best := 0
		for f := 0; f < 3; f++ {
			w := [...]int{10, 7, 5}[f]
			if s := matchKeys(fields[f], tok); s > 0 {
				if v := s * w; v > best {
					best = v
				}
			}
		}
		if best == 0 {
			return 0, false
		}
		total += best
	}

	// Whole-query bonus so "夜曲" or "zhoujielun" beats a mere contains hit.
	tk := fields[0]
	switch {
	case tk.raw == whole:
		total += 1000
	case strings.HasPrefix(tk.raw, whole):
		total += 300
	}
	if compact := compactToken(whole); compact != "" && tk.py == compact {
		total += 900
	} else if compact != "" && strings.HasPrefix(tk.py, compact) {
		total += 250
	}
	return total, true
}

func matchKeys(k keySet, tok string) int {
	best := 0
	if k.raw != "" {
		switch {
		case k.raw == tok:
			best = 100
		case strings.HasPrefix(k.raw, tok):
			best = 80
		case strings.Contains(k.raw, tok):
			best = 60
		}
	}
	if k.py != "" && isAlnumToken(tok) {
		switch {
		case k.py == tok:
			best = maxInt(best, 95)
		case strings.HasPrefix(k.py, tok):
			best = maxInt(best, 75)
		case strings.Contains(k.py, tok):
			best = maxInt(best, 55)
		}
		if k.ini != "" {
			switch {
			case k.ini == tok:
				best = maxInt(best, 90)
			case strings.HasPrefix(k.ini, tok):
				best = maxInt(best, 70)
			case strings.Contains(k.ini, tok):
				best = maxInt(best, 50)
			}
		}
	}
	return best
}

func isAlnumToken(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}

func compactToken(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
