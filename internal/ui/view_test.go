package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"

	"music-tui/internal/library"
)

func testTracks() []*library.Track {
	return []*library.Track{
		{Title: "山阴路的夏天", Artist: "李志", Album: "工体东路没有人", Dur: 282},
		{Title: "The Less I Know the Better", Artist: "Tame Impala", Album: "Currents", Dur: 216},
		{Title: "Merry Christmas Mr. Lawrence", Artist: "坂本龍一", Album: "1996", Dur: 276},
		{Title: "未打标签的一首很长的歌名用来测试截断行为是否正确", Album: "某个文件夹", Dur: 0},
	}
}

func baseModel(w, h int) Model {
	tracks := testTracks()
	m := New(tracks, "/tmp/music", nil, "", library.SortPath)
	m.width, m.height = w, h
	return m
}

func checkLayout(t *testing.T, m Model, label string) {
	t.Helper()
	v := m.View()
	lines := strings.Split(v, "\n")
	if len(lines) != m.height {
		t.Fatalf("%s: %d lines, want %d", label, len(lines), m.height)
	}
	for i, ln := range lines {
		if w := lipgloss.Width(ln); w != m.width {
			t.Errorf("%s: line %d width = %d, want %d\n%q", label, i, w, m.width, ln)
		}
	}
}

// Every view must fill the terminal exactly: m.height lines of m.width cells.
// Overflow would wrap in the real terminal and break the whole layout.
func TestViewFillsTerminalExactly(t *testing.T) {
	sizes := [][2]int{{56, 12}, {80, 24}, {100, 30}, {116, 34}, {200, 50}}

	for _, sz := range sizes {
		w, h := sz[0], sz[1]

		// idle library
		m := baseModel(w, h)
		checkLayout(t, m, "idle")

		// playing with a queue and a long title in the status bar
		m.queue = append([]*library.Track(nil), m.tracks...)
		m.qIndex = 2
		m.qCursor = 2
		m.playing = true
		m.pos = 61
		m.dur = m.queue[2].Dur
		m.toast = ""
		checkLayout(t, m, "playing")

		// error toast in the status bar
		m.toast = "mpv: property unavailable"
		checkLayout(t, m, "toast")
		m.toast = ""

		// searching with a query
		m.searching = true
		m.query = "夜"
		m.refilter()
		checkLayout(t, m, "searching")

		// no match
		m.query = "不存在的关键词"
		m.refilter()
		checkLayout(t, m, "no-match")
		m.searching = false
		m.query = ""
		m.refilter()

		// queue focused
		m.focus = focusQueue
		checkLayout(t, m, "queue-focused")
		m.focus = focusLib

		// now-playing page
		m.view = viewNowPlaying
		checkLayout(t, m, "now-playing")
		m.playing = false
		checkLayout(t, m, "now-playing-paused")
		m.pos, m.qIndex = 0, -1
		checkLayout(t, m, "now-playing-idle")
		m.view = viewList

		// empty library
		e := New(nil, "/tmp/empty", nil, "", library.SortPath)
		e.width, e.height = w, h
		checkLayout(t, e, "empty-library")
		e.view = viewNowPlaying
		checkLayout(t, e, "empty-now-playing")
	}
}

func TestViewTooSmall(t *testing.T) {
	m := baseModel(40, 10)
	if got := m.View(); !strings.Contains(got, "窗口太小") {
		t.Fatalf("expected size warning, got %q", got)
	}
}

func TestFitAndFormat(t *testing.T) {
	cases := []struct {
		in  string
		w   int
		cut bool
	}{
		{"abc", 5, false},
		{"abcdef", 5, true},
		{"山阴路的夏天", 6, true}, // 山阴 (4) + … (1) + pad (1); 的 would not fit with the ellipsis
		{"山阴路的夏天", 8, true},
		{"山阴路的夏天", 13, false}, // 6 full-width chars = 12 cells, one cell of padding
		{"", 3, false},
	}
	for _, c := range cases {
		got := fit(c.in, c.w)
		if lipgloss.Width(got) != c.w {
			t.Errorf("fit(%q, %d) = %q width %d, want %d", c.in, c.w, got, lipgloss.Width(got), c.w)
		}
		if cut := strings.HasSuffix(strings.TrimRight(got, " "), "…"); cut != c.cut {
			t.Errorf("fit(%q, %d) = %q cut=%v, want %v", c.in, c.w, got, cut, c.cut)
		}
	}
	if fmtClock(0) != "0:00" || fmtClock(61.9) != "1:01" || fmtClock(3600) != "60:00" {
		t.Errorf("fmtClock broken: %q %q %q", fmtClock(0), fmtClock(61.9), fmtClock(3600))
	}
	if fmtTime(0) != "--:--" || fmtTime(282) != "4:42" {
		t.Errorf("fmtTime broken: %q %q", fmtTime(0), fmtTime(282))
	}
}

func TestFitScroll(t *testing.T) {
	// cursor below window scrolls down
	if s := fitScroll(10, 0, 20, 5); s != 6 {
		t.Errorf("fitScroll(10,0,20,5) = %d, want 6", s)
	}
	// cursor above window scrolls up
	if s := fitScroll(2, 5, 20, 5); s != 2 {
		t.Errorf("fitScroll(2,5,20,5) = %d, want 2", s)
	}
	// never scroll past the end
	if s := fitScroll(19, 0, 20, 5); s != 15 {
		t.Errorf("fitScroll(19,0,20,5) = %d, want 15", s)
	}
	// list shorter than window never scrolls
	if s := fitScroll(1, 0, 3, 5); s != 0 {
		t.Errorf("fitScroll(1,0,3,5) = %d, want 0", s)
	}
}
