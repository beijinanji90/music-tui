package ui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// Palette frozen from ui-mockup.html (dark + amber accent).
var (
	cBg       = lipgloss.Color("#0e1014")
	cPanel    = lipgloss.Color("#101319")
	cBar      = lipgloss.Color("#14171e")
	cStatusBg = lipgloss.Color("#0c0f14")
	cKeysBg   = lipgloss.Color("#0b0e13")
	cCursorBg = lipgloss.Color("#171c25")
	cDivider  = lipgloss.Color("#1a1f28")
	cText     = lipgloss.Color("#d8dde7")
	cDim      = lipgloss.Color("#7d8698")
	cFaint    = lipgloss.Color("#4e5666")
	cAccent   = lipgloss.Color("#e8b45a")
	cInk      = lipgloss.Color("#1a1305")
	cSelDim   = lipgloss.Color("#7a5a22")
	cTeal     = lipgloss.Color("#68c3b0")
	cRest     = lipgloss.Color("#353d4b")
	cRed      = lipgloss.Color("#e06c75")
)

// fg renders s with an explicit foreground and background (every cell painted,
// so the layout looks identical regardless of the terminal's own theme).
func fg(f, bg lipgloss.Color, s string) string {
	return lipgloss.NewStyle().Foreground(f).Background(bg).Render(s)
}

func fgBold(f, bg lipgloss.Color, s string) string {
	return lipgloss.NewStyle().Foreground(f).Background(bg).Bold(true).Render(s)
}

func spaces(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.Repeat(" ", n)
}

// padTo right-pads an ANSI-styled line with background-coloured spaces to width w.
func padTo(s string, w int, bg lipgloss.Color) string {
	if d := w - lipgloss.Width(s); d > 0 {
		return s + fg(bg, bg, spaces(d))
	}
	return s
}
