package ui

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"music-tui/internal/library"
)

func modelTracks() []*library.Track {
	return []*library.Track{
		{Path: "/a", Rel: "a", Title: "夜曲", Artist: "周杰伦", Album: "十一月的萧邦", Year: 2005, Dur: 226},
		{Path: "/b", Rel: "b", Title: "晴天", Artist: "周杰伦", Album: "叶惠美", Year: 2003, Dur: 269},
		{Path: "/c", Rel: "c", Title: "晨光", Artist: "李志", Album: "清晨", Year: 2023, Dur: 240},
		{Path: "/d", Rel: "d", Title: "山阴路的夏天", Artist: "李志", Album: "工体东路没有人", Year: 2009, Dur: 282},
		{Path: "/e", Rel: "e", Title: "The Less I Know the Better", Artist: "Tame Impala", Album: "Currents", Year: 2015, Dur: 216},
	}
}

func TestSearchRefilter(t *testing.T) {
	m := New(modelTracks(), "/tmp/music", nil, "", library.SortPath)
	m.width, m.height = 100, 30

	m.query = "yequ"
	m.refilter()
	if len(m.filtered) != 1 || m.filtered[0].Title != "夜曲" {
		t.Fatalf("yequ -> %v", titlesOf(m.filtered))
	}

	m.query = "zjl"
	m.refilter()
	if len(m.filtered) != 2 {
		t.Fatalf("zjl -> %v, want 夜曲 and 晴天", titlesOf(m.filtered))
	}

	m.query = "李志 xiatian"
	m.refilter()
	if len(m.filtered) != 1 || m.filtered[0].Title != "山阴路的夏天" {
		t.Fatalf("李志 xiatian -> %v", titlesOf(m.filtered))
	}

	m.query = "no-such-song"
	m.refilter()
	if len(m.filtered) != 0 {
		t.Fatalf("unexpected matches: %v", titlesOf(m.filtered))
	}
}

func titlesOf(ts []*library.Track) []string {
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = t.Title
	}
	return out
}

func TestCycleSortKeepsSelection(t *testing.T) {
	m := New(modelTracks(), "/tmp/music", nil, "", library.SortPath)
	m.width, m.height = 100, 30
	m.filtered = library.Search(m.tracks, m.query)
	// Select 夜曲 in the initial path order.
	m.cursor = 0
	if m.filtered[m.cursor].Title != "夜曲" {
		t.Fatalf("unexpected start order: %v", titlesOf(m.filtered))
	}

	m.cycleSort() // -> title
	if m.sortMode != library.SortTitle {
		t.Fatalf("sort mode = %v, want SortTitle", m.sortMode)
	}
	wantTitle := []string{"晨光", "晴天", "山阴路的夏天", "The Less I Know the Better", "夜曲"}
	if got := titlesOf(m.filtered); strings.Join(got, "|") != strings.Join(wantTitle, "|") {
		t.Fatalf("title order = %v, want %v", got, wantTitle)
	}
	if m.filtered[m.cursor].Title != "夜曲" {
		t.Errorf("cursor lost selection after sorting by title: %q", m.filtered[m.cursor].Title)
	}
	if m.cursor != 4 {
		t.Errorf("cursor = %d, want 4", m.cursor)
	}

	m.cycleSort() // -> artist
	if m.sortMode != library.SortArtist {
		t.Fatalf("sort mode = %v, want SortArtist", m.sortMode)
	}
	wantArtist := []string{"山阴路的夏天", "晨光", "The Less I Know the Better", "夜曲", "晴天"}
	if got := titlesOf(m.filtered); strings.Join(got, "|") != strings.Join(wantArtist, "|") {
		t.Fatalf("artist order = %v, want %v", got, wantArtist)
	}
	if m.filtered[m.cursor].Title != "夜曲" {
		t.Errorf("cursor lost selection after sorting by artist: %q", m.filtered[m.cursor].Title)
	}

	// Walk through the remaining modes and wrap back to path order.
	for i := 0; i < int(library.SortModeCount)-2; i++ {
		m.cycleSort()
	}
	if m.sortMode != library.SortPath {
		t.Fatalf("after full cycle sort mode = %v, want SortPath", m.sortMode)
	}
	if got := titlesOf(m.filtered); strings.Join(got, "|") != strings.Join([]string{"夜曲", "晴天", "晨光", "山阴路的夏天", "The Less I Know the Better"}, "|") {
		t.Errorf("path order = %v", got)
	}
}

func TestCycleSortWithActiveQuery(t *testing.T) {
	m := New(modelTracks(), "/tmp/music", nil, "", library.SortPath)
	m.width, m.height = 100, 30
	m.query = "lizhi"
	m.refilter()
	m.cursor = 1 // 山阴路的夏天
	if m.filtered[m.cursor].Title != "山阴路的夏天" {
		t.Fatalf("setup failed: %v", titlesOf(m.filtered))
	}
	m.cycleSort() // -> sort by title, query still active
	if m.query != "lizhi" || len(m.filtered) != 2 {
		t.Fatalf("query changed: %q -> %v", m.query, titlesOf(m.filtered))
	}
	if m.filtered[m.cursor].Title != "山阴路的夏天" {
		t.Errorf("anchor lost with query active: %q", m.filtered[m.cursor].Title)
	}
}

func TestNextUpText(t *testing.T) {
	m := New(modelTracks(), "/tmp/music", nil, "", library.SortPath)
	m.queue = append([]*library.Track(nil), m.tracks[:2]...)
	m.qIndex = 0
	if got := m.nextUpText(); !strings.Contains(got, "下一首") || !strings.Contains(got, "晴天") {
		t.Errorf("next at start = %q", got)
	}
	m.qIndex = 1
	if got := m.nextUpText(); !strings.Contains(got, "队列末尾") {
		t.Errorf("next at end (repeat off) = %q", got)
	}
	m.repeat = 1
	if got := m.nextUpText(); !strings.Contains(got, "下一首") || !strings.Contains(got, "夜曲") {
		t.Errorf("next at end (repeat all) = %q", got)
	}
	m.repeat = 2
	if got := m.nextUpText(); !strings.Contains(got, "单曲循环") {
		t.Errorf("next with repeat one = %q", got)
	}
	empty := New(nil, "/tmp/music", nil, "", library.SortPath)
	if got := empty.nextUpText(); got != "" {
		t.Errorf("idle nextUpText = %q, want empty", got)
	}
}

// TestNowPlayingArtFlow loads a real embedded cover asynchronously, stores it
// on the model and renders the now-playing page without breaking the layout.
func TestNowPlayingArtFlow(t *testing.T) {
	// go test has no terminal; force the profile a modern terminal would have.
	oldProfile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(oldProfile)

	tracks, _, err := library.ScanCached("../library/testdata", "", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	var pick *library.Track
	for _, tr := range tracks {
		if tr.Rel == "sample.mp3" {
			pick = tr
		}
	}
	if pick == nil {
		t.Fatal("sample.mp3 missing from test fixtures")
	}

	m := New(tracks, "../library/testdata", nil, t.TempDir(), library.SortPath)
	m.width, m.height = 116, 40
	m.queue = append([]*library.Track(nil), tracks...)
	m.qIndex = 0
	for i, tr := range m.queue {
		if tr == pick {
			m.qIndex = i
		}
	}
	m.qCursor = m.qIndex
	m.playing = true
	m.view = viewNowPlaying
	m.pos = 1

	// Fallback (generated) cover before the art has loaded.
	checkLayout(t, m, "now-playing-fallback-cover")

	cmd := m.maybeLoadArt()
	if cmd == nil {
		t.Fatal("maybeLoadArt returned nil for a track with embedded art")
	}
	if again := m.maybeLoadArt(); again != nil {
		t.Error("maybeLoadArt started a second load while the first is in flight")
	}
	msg, ok := cmd().(artMsg)
	if !ok {
		t.Fatalf("art command returned %T, want artMsg", cmd())
	}
	if msg.err != nil || msg.art == nil {
		t.Fatalf("art load failed: %v", msg.err)
	}
	nm, _ := m.Update(msg)
	m = nm.(Model)
	if m.currentArt() == nil {
		t.Fatal("art was not stored on the model")
	}
	checkLayout(t, m, "now-playing-real-cover")
	if again := m.maybeLoadArt(); again != nil {
		t.Error("maybeLoadArt retried after the track was already tried")
	}

	// The mosaic of a real cover is 12 rows of 24 cells, same footprint as the
	// generated fallback.
	cover := makeArtCover(m.currentArt())
	if len(cover) != coverN/2 {
		t.Fatalf("real cover has %d rows, want %d", len(cover), coverN/2)
	}
	for i, ln := range cover {
		if w := lipgloss.Width(ln); w != coverN {
			t.Errorf("real cover row %d width = %d, want %d", i, w, coverN)
		}
	}

	// A track without art is tried once, then falls back quietly.
	noArt := library.Track{Path: "../library/testdata/sample.ogg", Title: "Ogg 船歌", Album: "水"}
	m.queue = append(m.queue, &noArt)
	m.qIndex = len(m.queue) - 1
	m.view = viewNowPlaying
	cmd = m.maybeLoadArt()
	if cmd == nil {
		t.Fatal("no-art track should still attempt a load once")
	}
	nm, _ = m.Update(cmd())
	m = nm.(Model)
	if m.currentArt() != nil {
		t.Error("no-art track should have no stored art")
	}
	if again := m.maybeLoadArt(); again != nil {
		t.Error("no-art track should not be retried")
	}
	checkLayout(t, m, "now-playing-no-art-fallback")
}

func TestMakeArtCoverProfiles(t *testing.T) {
	art, err := library.LoadCover(filepath.Join("..", "library", "testdata", "sample.mp3"), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	oldProfile := lipgloss.ColorProfile()
	defer lipgloss.SetColorProfile(oldProfile)

	lipgloss.SetColorProfile(termenv.TrueColor)
	lines := makeArtCover(art)
	if len(lines) != coverN/2 {
		t.Fatalf("truecolor cover rows = %d, want %d", len(lines), coverN/2)
	}
	for i, ln := range lines {
		if w := lipgloss.Width(ln); w != coverN {
			t.Errorf("truecolor row %d width = %d, want %d", i, w, coverN)
		}
	}
	if !strings.Contains(lines[0], "\x1b[38;2;") {
		t.Errorf("truecolor cover lacks 24-bit foreground sequence: %q", lines[0][:20])
	}

	lipgloss.SetColorProfile(termenv.ANSI256)
	lines = makeArtCover(art)
	if len(lines) != coverN/2 {
		t.Fatalf("ansi256 cover rows = %d, want %d", len(lines), coverN/2)
	}
	if !strings.Contains(lines[0], "\x1b[38;5;") || strings.Contains(lines[0], "\x1b[38;2;") {
		t.Errorf("ansi256 cover should use 256-colour sequences")
	}
	for i, ln := range lines {
		if w := lipgloss.Width(ln); w != coverN {
			t.Errorf("ansi256 row %d width = %d, want %d", i, w, coverN)
		}
	}

	// 16-colour and monochrome terminals fall back to the generated cover.
	lipgloss.SetColorProfile(termenv.ANSI)
	if got := makeArtCover(art); got != nil {
		t.Errorf("ANSI profile should not render photographic covers, got %d rows", len(got))
	}
}

func TestNearest256(t *testing.T) {
	cases := []struct {
		r, g, b uint8
		want    int
	}{
		{0, 0, 0, 16},
		{255, 255, 255, 231},
		{255, 0, 0, 196},
		{0, 255, 0, 46},
		{0, 0, 255, 21},
		{128, 128, 128, 244},
		{8, 8, 8, 232},
		{238, 238, 238, 255},
	}
	for _, c := range cases {
		if got := nearest256(c.r, c.g, c.b); got != c.want {
			t.Errorf("nearest256(%d,%d,%d) = %d, want %d", c.r, c.g, c.b, got, c.want)
		}
	}
}
