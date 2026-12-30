package ui

import (
	"fmt"
	"strings"

	"github.com/mattn/go-runewidth"
)

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func clampF(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// fitScroll keeps cursor inside the visible window and clamps the offset.
func fitScroll(cursor, scroll, total, vis int) int {
	if vis < 1 {
		vis = 1
	}
	if cursor < scroll {
		scroll = cursor
	}
	if cursor >= scroll+vis {
		scroll = cursor - vis + 1
	}
	maxScroll := total - vis
	if maxScroll < 0 {
		maxScroll = 0
	}
	if scroll > maxScroll {
		scroll = maxScroll
	}
	if scroll < 0 {
		scroll = 0
	}
	return scroll
}

// fmtClock formats seconds as m:ss (used for positions).
func fmtClock(sec float64) string {
	if sec < 0 {
		sec = 0
	}
	s := int(sec)
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// fmtTime formats a track duration; unknown (0) renders as "--:--".
func fmtTime(sec float64) string {
	if sec <= 0 {
		return "--:--"
	}
	return fmtClock(sec)
}

// truncatePlain cuts s to at most w cells, adding an ellipsis when cut.
func truncatePlain(s string, w int) string {
	if w <= 0 {
		return ""
	}
	return runewidth.Truncate(s, w, "…")
}

// padPlain pads s with spaces to exactly w cells (no-op when s is already wider).
func padPlain(s string, w int) string {
	if d := w - runewidth.StringWidth(s); d > 0 {
		return s + strings.Repeat(" ", d)
	}
	return s
}

// fit truncates and pads s to exactly w cells.
func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	return padPlain(truncatePlain(s, w), w)
}
