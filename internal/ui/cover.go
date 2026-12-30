package ui

import (
	"fmt"
	"math"
	"math/rand"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"music-tui/internal/library"
)

// coverPalettes: 4 tones each, dark → bright. Same palette set as the UI mockup.
var coverPalettes = [][4]string{
	{"#2a1c13", "#653a22", "#b8643a", "#efb25f"},
	{"#102421", "#1c4a43", "#2f8a7a", "#74d0bb"},
	{"#1c1a2e", "#3a3364", "#6a5cba", "#b6a6f5"},
	{"#2a1517", "#5c2328", "#ad443d", "#ec8a6c"},
	{"#141e29", "#243f5a", "#4474a4", "#8abde4"},
}

var coverIdlePalette = [4]string{"#11151c", "#171c25", "#1f2631", "#29313f"}

// coverN is both the mosaic width in cells and its height in pixels: 24×24
// pixels become 12 terminal rows of "▀" half blocks (▀ = upper pixel in the
// foreground, lower pixel in the background), which reads as a square on
// ordinary cell aspect ratios.
const coverN = library.ArtSize

func fnv1a(s string) uint32 {
	var h uint32 = 2166136261
	for i := 0; i < len(s); i++ {
		h ^= uint32(s[i])
		h *= 16777619
	}
	return h
}

// coverLine holds one half-block row (18 cells, upper+lower pixel merged).
type coverLine struct {
	top, bot [coverN]lipgloss.Color
}

// makeCover builds a deterministic, symmetric mosaic from a key (title|artist|album).
// It is the terminal stand-in for real cover art: 18×18 "pixels" drawn with ▀
// glyphs (foreground = upper pixel, background = lower pixel), 9 terminal rows.
func makeCover(key string, idle bool) []string {
	r := rand.New(rand.NewSource(int64(fnv1a(key))))
	pal := coverIdlePalette
	if !idle {
		pal = coverPalettes[r.Intn(len(coverPalettes))]
	}

	half := make([][]float64, coverN)
	for row := 0; row < coverN; row++ {
		half[row] = make([]float64, coverN/2)
		for c := 0; c < coverN/2; c++ {
			half[row][c] = r.Float64()
		}
	}

	tones := make([][]int, coverN)
	center := float64(coverN-1) / 2
	for row := 0; row < coverN; row++ {
		tones[row] = make([]int, coverN)
		for col := 0; col < coverN; col++ {
			ri := row
			if ri >= coverN/2 {
				ri = coverN - 1 - ri
			}
			ci := col
			if ci >= coverN/2 {
				ci = coverN - 1 - ci
			}
			dx := float64(col) - center
			dy := float64(row) - center
			d := math.Min(1, math.Hypot(dx, dy)/(coverN/2))
			v := half[ri][ci]*0.7 + (1-d)*0.5 + float64(row)/coverN*0.08
			t := 0
			switch {
			case v > 1.0:
				t = 3
			case v > 0.8:
				t = 2
			case v > 0.56:
				t = 1
			}
			tones[row][col] = t
		}
	}

	lines := make([]string, 0, coverN/2)
	for row := 0; row < coverN; row += 2 {
		var b strings.Builder
		for col := 0; col < coverN; col++ {
			top := lipgloss.Color(pal[tones[row][col]])
			bot := lipgloss.Color(pal[tones[row+1][col]])
			b.WriteString(lipgloss.NewStyle().Foreground(top).Background(bot).Render("▀"))
		}
		lines = append(lines, b.String())
	}
	return lines
}

// makeArtCover renders a real cover thumbnail as the same 24×24 half-block
// mosaic used by makeCover. It emits color escapes itself because lipgloss
// would otherwise flatten each pixel through the terminal's 256-color palette
// (turning a dark photo into saturated blocks). TrueColor terminals get exact
// 24-bit values; 256-color terminals get a nearest-palette approximation
// (including the 24-step gray ramp, which keeps dark covers intact). On
// 16-color or monochrome terminals it returns nil so the generated cover is
// used instead.
func makeArtCover(a *library.Art) []string {
	if a == nil || a.W <= 0 || a.H < 2 || len(a.Pix) < a.W*a.H {
		return nil
	}
	profile := lipgloss.ColorProfile()
	if profile != termenv.TrueColor && profile != termenv.ANSI256 {
		return nil
	}
	lines := make([]string, 0, a.H/2)
	for row := 0; row+1 < a.H; row += 2 {
		var b strings.Builder
		for col := 0; col < a.W; col++ {
			top := a.Pix[row*a.W+col]
			bot := a.Pix[(row+1)*a.W+col]
			if profile == termenv.TrueColor {
				fmt.Fprintf(&b, "\x1b[38;2;%d;%d;%dm\x1b[48;2;%d;%d;%dm▀", top.R, top.G, top.B, bot.R, bot.G, bot.B)
			} else {
				fmt.Fprintf(&b, "\x1b[38;5;%dm\x1b[48;5;%dm▀",
					nearest256(top.R, top.G, top.B), nearest256(bot.R, bot.G, bot.B))
			}
		}
		// Reset so the following padding is never tinted by the last pixel.
		b.WriteString("\x1b[0m")
		lines = append(lines, b.String())
	}
	return lines
}

var xtermCube = [6]int{0, 95, 135, 175, 215, 255}

// nearest256 maps an RGB triple to the closest xterm-256 index, choosing
// between the 6×6×6 color cube (16..231) and the 24-step gray ramp (232..255).
func nearest256(r, g, b uint8) int {
	ri, gi, bi := nearestCubeLevel(int(r)), nearestCubeLevel(int(g)), nearestCubeLevel(int(b))
	cubeIdx := 16 + 36*ri + 6*gi + bi
	cr, cg, cb := xtermCube[ri], xtermCube[gi], xtermCube[bi]
	cubeDist := sqDiff(int(r), cr) + sqDiff(int(g), cg) + sqDiff(int(b), cb)

	avg := (int(r) + int(g) + int(b)) / 3
	k := (avg - 8 + 5) / 10
	if k < 0 {
		k = 0
	}
	if k > 23 {
		k = 23
	}
	gray := 8 + 10*k
	grayDist := sqDiff(int(r), gray) + sqDiff(int(g), gray) + sqDiff(int(b), gray)
	if grayDist < cubeDist {
		return 232 + k
	}
	return cubeIdx
}

func nearestCubeLevel(v int) int {
	best := 0
	bestDist := sqDiff(v, xtermCube[0])
	for i := 1; i < len(xtermCube); i++ {
		if d := sqDiff(v, xtermCube[i]); d < bestDist {
			best, bestDist = i, d
		}
	}
	return best
}

func sqDiff(a, b int) int {
	d := a - b
	return d * d
}
