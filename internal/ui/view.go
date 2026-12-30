package ui

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"

	"music-tui/internal/library"
)

// View renders the whole screen: top bar, main panes (or now-playing page),
// status bar and key hints. Every line is exactly m.width cells wide and the
// total is exactly m.height lines, so no cell of the terminal is left untouched.
func (m Model) View() string {
	if m.width == 0 || m.height == 0 {
		return ""
	}
	if m.width < 56 || m.height < 12 {
		return fg(cDim, cBg, "窗口太小，至少需要 56×12")
	}
	parts := []string{m.viewAppBar()}
	if m.view == viewNowPlaying {
		parts = append(parts, m.viewNP())
	} else {
		parts = append(parts, m.viewMain())
	}
	parts = append(parts, m.viewStatus(), m.viewKeys())
	return strings.Join(parts, "\n")
}

func chip(k, v string, hot bool) string {
	vc := cDim
	if hot {
		vc = cAccent
	}
	return fg(cFaint, cBar, k+" ") + fgBold(vc, cBar, v)
}

func (m Model) viewAppBar() string {
	bg := cBar
	left := fgBold(cAccent, bg, " ♫ music-tui") + fg(cFaint, bg, "  "+m.displayDir)

	rep := [...]string{"关", "列表", "单曲"}[m.repeat]
	shuf := "关"
	if m.shuffle {
		shuf = "开"
	}
	chips := strings.Join([]string{
		chip("库", fmt.Sprintf("%d 首", len(m.tracks)), false),
		chip("随机", shuf, m.shuffle),
		chip("循环", rep, m.repeat > 0),
		chip("♪", fmt.Sprintf("%d%%", m.vol), false),
	}, "  ")

	fill := m.width - lipgloss.Width(left) - lipgloss.Width(chips)
	if fill < 1 {
		left = fgBold(cAccent, bg, " ♫ music-tui")
		fill = m.width - lipgloss.Width(left) - lipgloss.Width(chips)
	}
	if fill < 0 {
		fill = 0
	}
	return left + fg(bg, bg, spaces(fill)) + chips
}

func (m Model) viewMain() string {
	mainH := m.height - 3
	vis := m.visRows()

	leftW := int(float64(m.width-1) * 0.6)
	if leftW > m.width-34 {
		leftW = m.width - 34
	}
	if leftW < 30 {
		leftW = 30
	}
	rightW := m.width - 1 - leftW
	if rightW < 24 {
		rightW = 24
		leftW = m.width - 1 - rightW
	}

	left := m.renderLeft(leftW, mainH, vis)
	right := m.renderRight(rightW, mainH, vis)
	div := fg(cDivider, cBg, "│")

	out := make([]string, mainH)
	for i := 0; i < mainH; i++ {
		out[i] = left[i] + div + right[i]
	}
	return strings.Join(out, "\n")
}

func styleText(f, bg lipgloss.Color, s string, bold bool) string {
	if bold {
		return fgBold(f, bg, s)
	}
	return fg(f, bg, s)
}

func libRow(t *library.Track, inner int, sel, cursor, on bool) string {
	bg := cBg
	fgT, fgM, fgD, fgK := cText, cDim, cFaint, cTeal
	bold := false
	if cursor && !sel {
		bg = cCursorBg
	}
	if sel {
		bg = cAccent
		fgT, fgM, fgD, fgK = cInk, cSelDim, cSelDim, cInk
		bold = true
	} else if on {
		fgT = cTeal
	}
	sp := func(n int) string { return fg(bg, bg, spaces(n)) }

	rem := inner - 12 // mark(1) + 3 gaps(6) + duration(5)
	if rem < 8 {
		rem = 8
	}
	titleW := int(float64(rem) * 0.52)
	if titleW < 6 {
		titleW = 6
	}
	metaW := rem - titleW
	if metaW < 0 {
		metaW = 0
		titleW = rem
	}

	mark := ""
	if on {
		mark = "▍"
	}
	return fg(fgK, bg, fit(mark, 1)) + sp(2) +
		styleText(fgT, bg, fit(t.Title, titleW), bold) + sp(2) +
		fg(fgM, bg, fit(metaSub(t), metaW)) + sp(2) +
		fg(fgD, bg, fit(fmtTime(t.Dur), 5))
}

func queueRow(t *library.Track, idx, inner int, sel, cursor, on bool) string {
	bg := cPanel
	fgT, fgD, fgI, fgK := cText, cFaint, cFaint, cTeal
	if cursor && !sel {
		bg = cCursorBg
	}
	if sel {
		bg = cAccent
		fgT, fgD, fgI, fgK = cInk, cSelDim, cSelDim, cInk
	} else if on {
		fgT = cTeal
		fgI = cTeal
	}
	sp := func(n int) string { return fg(bg, bg, spaces(n)) }

	titleW := inner - 12 // mark(1) + idx(2) + 3 gaps(4) + duration(5)
	if titleW < 1 {
		titleW = 1
	}
	mark := ""
	if on {
		mark = "▍"
	}
	return fg(fgK, bg, fit(mark, 1)) + sp(1) +
		fg(fgI, bg, fmt.Sprintf("%02d", idx+1)) + sp(1) +
		styleText(fgT, bg, fit(t.Title, titleW), sel) + sp(2) +
		fg(fgD, bg, fit(fmtTime(t.Dur), 5))
}

func (m Model) renderLeft(w, mainH, vis int) []string {
	bg := cBg
	inner := w - 2
	if inner < 12 {
		inner = 12
	}
	sp := func(n int) string { return fg(bg, bg, spaces(n)) }
	lines := make([]string, 0, mainH)

	// pane header
	mark, markCol := " ", cBg
	lbl := fg(cDim, bg, "音乐库")
	if m.focus == focusLib {
		mark, markCol = "▍", cAccent
		lbl = fgBold(cText, bg, "音乐库")
	}
	count := fmt.Sprintf("%d 首", len(m.filtered))
	if m.query != "" {
		count = fmt.Sprintf("筛选 %d / %d", len(m.filtered), len(m.tracks))
	}
	headR := fg(cFaint, bg, m.sortMode.String())
	line := sp(1) + fg(markCol, bg, mark) + sp(1) + lbl + sp(2) + fg(cFaint, bg, count)
	if gap := w - lipgloss.Width(line) - lipgloss.Width(headR) - 1; gap >= 0 {
		line += sp(gap) + headR + sp(1)
	}
	lines = append(lines, padTo(line, w, bg))

	// search row
	var sline string
	if m.searching {
		maxQ := inner - 3
		if maxQ < 1 {
			maxQ = 1
		}
		sline = fg(cAccent, bg, "/ ") + fg(cText, bg, truncatePlain(m.query, maxQ)) + fg(cAccent, bg, "█")
	} else if m.query != "" {
		maxQ := inner - 2
		if maxQ < 1 {
			maxQ = 1
		}
		sline = fg(cAccent, bg, "/ ") + fg(cText, bg, truncatePlain(m.query, maxQ))
	} else {
		maxQ := inner - 2
		if maxQ < 1 {
			maxQ = 1
		}
		sline = fg(cAccent, bg, "/ ") + fg(cFaint, bg, fit("歌名 / 歌手 / 专辑 / 拼音", maxQ))
	}
	lines = append(lines, padTo(sp(1)+sline, w, bg))

	// rows
	curT := m.cur()
	for i := 0; i < vis; i++ {
		if len(m.filtered) == 0 {
			if i == 0 {
				msg := "这个目录里没有找到音频文件"
				if m.query != "" {
					msg = "没有匹配的歌曲，按 Esc 清空搜索"
				}
				lines = append(lines, padTo(sp(1)+fg(cFaint, bg, fit(msg, inner)), w, bg))
			} else {
				lines = append(lines, padTo("", w, bg))
			}
			continue
		}
		idx := m.libScroll + i
		if idx >= len(m.filtered) {
			lines = append(lines, padTo("", w, bg))
			continue
		}
		t := m.filtered[idx]
		sel := m.focus == focusLib && idx == m.cursor
		cur := idx == m.cursor && m.focus != focusLib
		on := curT != nil && t == curT
		lines = append(lines, sp(1)+libRow(t, inner, sel, cur, on)+sp(1))
	}

	for len(lines) < mainH {
		lines = append(lines, padTo("", w, bg))
	}
	if len(lines) > mainH {
		lines = lines[:mainH]
	}
	return lines
}

func (m Model) renderRight(w, mainH, vis int) []string {
	bg := cPanel
	inner := w - 2
	if inner < 12 {
		inner = 12
	}
	sp := func(n int) string { return fg(bg, bg, spaces(n)) }
	lines := make([]string, 0, mainH)

	mark, markCol := " ", cPanel
	lbl := fg(cDim, bg, "播放队列")
	if m.focus == focusQueue {
		mark, markCol = "▍", cAccent
		lbl = fgBold(cText, bg, "播放队列")
	}
	count := fmt.Sprintf("%d 首", len(m.queue))
	headR := fg(cFaint, bg, "Enter 播放")
	line := sp(1) + fg(markCol, bg, mark) + sp(1) + lbl + sp(2) + fg(cFaint, bg, count)
	if gap := w - lipgloss.Width(line) - lipgloss.Width(headR) - 1; gap >= 0 {
		line += sp(gap) + headR + sp(1)
	}
	lines = append(lines, padTo(line, w, bg))
	// blank spacer so queue rows line up with the library rows (below its search row)
	lines = append(lines, padTo("", w, bg))

	for i := 0; i < vis; i++ {
		if len(m.queue) == 0 {
			switch i {
			case 0:
				lines = append(lines, padTo(sp(1)+fg(cFaint, bg, fit("队列是空的", inner)), w, bg))
			case 1:
				lines = append(lines, padTo(sp(1)+fg(cFaint, bg, fit("在左侧选中歌曲按 Enter 开始播放", inner)), w, bg))
			default:
				lines = append(lines, padTo("", w, bg))
			}
			continue
		}
		idx := m.qScroll + i
		if idx >= len(m.queue) {
			lines = append(lines, padTo("", w, bg))
			continue
		}
		t := m.queue[idx]
		sel := m.focus == focusQueue && idx == m.qCursor
		cur := idx == m.qCursor && m.focus != focusQueue
		on := idx == m.qIndex
		lines = append(lines, sp(1)+queueRow(t, idx, inner, sel, cur, on)+sp(1))
	}

	for len(lines) < mainH {
		lines = append(lines, padTo("", w, bg))
	}
	if len(lines) > mainH {
		lines = lines[:mainH]
	}
	return lines
}

func (m Model) viewStatus() string {
	bg := cStatusBg
	w := m.width
	t := m.cur()
	sp := func(n int) string { return fg(bg, bg, spaces(n)) }

	glyph, glyphCol := "■", cFaint
	posS, durS := "0:00", "0:00"
	if t != nil {
		posS = fmtClock(m.pos)
		durS = fmtClock(m.effDur())
		if m.playing {
			glyph, glyphCol = "▶", cTeal
		} else {
			glyph, glyphCol = "⏸", cAccent
		}
	}
	timeStr := posS + " / " + durS
	timeW := len(timeStr) // ASCII digits only

	tail, tailCol := "", cFaint
	if m.toast != "" {
		tail, tailCol = truncatePlain(m.toast, 24), cRed
	} else if len(m.queue) > 0 && m.qIndex >= 0 {
		tail = fmt.Sprintf("队列 %d/%d", m.qIndex+1, len(m.queue))
	}
	tailW := lipgloss.Width(tail)

	// 1(pad) + 1(glyph) + 1(space) + titleW + 2 + barW + 2 + timeW + gap(>=2) + tailW + 1(pad)
	barW := 26
	fixed := 8 + timeW + tailW
	titleW := 36
	if titleW > w-fixed-barW-2 {
		titleW = w - fixed - barW - 2
	}
	if titleW < 16 {
		barW = maxInt(8, w-fixed-16-2)
		titleW = w - fixed - barW - 2
	}
	if titleW < 4 {
		titleW = 4
		barW = maxInt(4, w-fixed-titleW-2)
	}
	gap := w - fixed - titleW - barW
	if gap < 2 {
		gap = 2
	}

	var titleSt string
	if t == nil {
		titleSt = fg(cFaint, bg, fit("未在播放", titleW))
	} else {
		suffix := ""
		if t.Artist != "" {
			suffix = " — " + t.Artist
		}
		tw := runewidth.StringWidth(t.Title)
		if suffix != "" && tw+runewidth.StringWidth(suffix) <= titleW {
			titleSt = fg(cText, bg, t.Title) + fg(cDim, bg, padPlain(suffix, titleW-tw))
		} else {
			titleSt = fg(cText, bg, fit(t.Title, titleW))
		}
	}

	var barSt string
	if t == nil || m.effDur() <= 0 {
		barSt = fg(cRest, bg, strings.Repeat("─", barW))
	} else {
		ratio := clampF(m.pos/m.effDur(), 0, 1)
		f := int(ratio*float64(barW-1) + 0.5)
		if f > barW-1 {
			f = barW - 1
		}
		barSt = fg(cAccent, bg, strings.Repeat("━", f)) + fg(cAccent, bg, "●") + fg(cRest, bg, strings.Repeat("─", barW-1-f))
	}

	line := sp(1) + fg(glyphCol, bg, glyph) + sp(1) + titleSt + sp(2) + barSt + sp(2) +
		fg(cDim, bg, timeStr) + sp(gap) + fg(tailCol, bg, tail) + sp(1)
	return padTo(line, w, bg)
}

type keyHint struct{ k, v string }

func (m Model) viewKeys() string {
	bg := cKeysBg
	var items []keyHint
	switch {
	case m.searching:
		items = []keyHint{{"输入", "实时筛选"}, {"↑↓", "移动"}, {"Enter", "确认"}, {"Esc", "清空并关闭"}}
	case m.view == viewNowPlaying:
		items = []keyHint{{"Space", "暂停/继续"}, {"n / p", "上/下一首"}, {"← →", "快退/快进 5s"}, {"+ -", "音量"}, {"s", "随机"}, {"r", "循环"}, {"i / Esc", "返回列表"}}
	default:
		items = []keyHint{{"↑↓", "移动"}, {"Enter", "播放"}, {"Space", "暂停"}, {"Tab", "切换"}, {"/", "搜索"}, {"o", "排序"}, {"n/p", "切歌"}, {"←→", "快进"}, {"+-", "音量"}, {"s", "随机"}, {"r", "循环"}, {"i", "播放页"}}
	}

	var b strings.Builder
	width := 1
	b.WriteString(fg(bg, bg, " "))
	started := false
	for _, it := range items {
		pw := runewidth.StringWidth(it.k) + 1 + runewidth.StringWidth(it.v)
		sep := 2
		if !started {
			sep = 0
		}
		if width+sep+pw+1 > m.width {
			break
		}
		if started {
			b.WriteString(fg(bg, bg, spaces(sep)))
			width += sep
		}
		b.WriteString(fg(cDim, bg, it.k))
		b.WriteString(fg(bg, bg, " "))
		b.WriteString(fg(cFaint, bg, it.v))
		width += pw
		started = true
	}
	if d := m.width - width; d > 0 {
		b.WriteString(fg(bg, bg, spaces(d)))
	}
	return b.String()
}

func (m Model) viewNP() string {
	mainH := m.height - 3
	w := m.width
	bg := cBg
	sp := func(n int) string { return fg(bg, bg, spaces(n)) }
	t := m.cur()

	coverW := coverN + 2 // 18 glyphs + one column of padding on each side
	gap := 4
	infoW := w - coverW - gap - 6
	if infoW < 20 {
		infoW = 20
	}
	barW := infoW - 2
	if barW > 40 {
		barW = 40
	}
	if barW < 12 {
		barW = 12
	}
	specN := infoW
	if specN > 34 {
		specN = 34
	}
	if specN < 8 {
		specN = 8
	}

	// Real embedded cover when the lazy load has finished; otherwise (no art,
	// or still loading) the deterministic generated mosaic stands in.
	var cover []string
	if t != nil {
		if art := m.currentArt(); art != nil {
			cover = makeArtCover(art)
		}
	}
	if len(cover) == 0 {
		key, idle := "__idle__", true
		if t != nil {
			key, idle = t.Title+"|"+t.Artist+"|"+t.Album, false
		}
		cover = makeCover(key, idle)
	}
	coverStyled := make([]string, len(cover))
	for i, ln := range cover {
		coverStyled[i] = fg(bg, bg, " ") + ln + fg(bg, bg, " ")
	}
	coverBlock := strings.Join(coverStyled, "\n")

	// info column
	tag, tagCol := "正 在 播 放", cAccent
	if t == nil {
		tag, tagCol = "空 闲", cFaint
	} else if !m.playing {
		tag, tagCol = "已 暂 停", cDim
	}
	title, sub := "未在播放", "从左侧列表选一首歌，按 Enter 开始播放"
	if t != nil {
		title, sub = t.Title, metaSub(t)
	}

	// Every line is pre-padded to infoW with the pane background so that
	// JoinHorizontal never has to pad with unstyled spaces. The 12 info lines
	// match the 12 cover rows so the two columns align.
	info := func(s string) string { return padTo(s, infoW, bg) }
	detailLine := info("")
	if d := metaDetail(t); d != "" {
		detailLine = info(fg(cFaint, bg, fit(d, infoW)))
	}
	lines := []string{
		info(fg(tagCol, bg, tag)),
		info(""),
		fgBold(cText, bg, fit(title, infoW)),
		fg(cDim, bg, fit(sub, infoW)),
		detailLine,
		info(""),
	}

	clk, tot := "0:00", "0:00"
	var barSt string
	if t == nil || m.effDur() <= 0 {
		barSt = fg(cRest, bg, strings.Repeat("─", barW))
	} else {
		clk, tot = fmtClock(m.pos), fmtClock(m.effDur())
		ratio := clampF(m.pos/m.effDur(), 0, 1)
		f := int(ratio*float64(barW-1) + 0.5)
		if f > barW-1 {
			f = barW - 1
		}
		barSt = fg(cAccent, bg, strings.Repeat("━", f)) + fg(cAccent, bg, "●") + fg(cRest, bg, strings.Repeat("─", barW-1-f))
	}
	lines = append(lines, info(barSt))
	gapN := barW - len(clk) - len(tot)
	if gapN < 2 {
		gapN = 2
	}
	lines = append(lines, info(fg(cFaint, bg, clk+spaces(gapN)+tot)))
	lines = append(lines, info(""))
	lines = append(lines, info(fg(cAccent, bg, m.spectrum(specN))))
	lines = append(lines, info(""))
	nextLine := info("")
	if nt := m.nextUpText(); nt != "" {
		nextLine = info(fg(cFaint, bg, fit(nt, infoW)))
	}
	lines = append(lines, nextLine)
	infoBlock := strings.Join(lines, "\n")

	// gap column pre-built for all cover rows (same height as cover and info)
	gapLines := make([]string, len(cover))
	for i := range gapLines {
		gapLines[i] = sp(gap)
	}
	block := lipgloss.JoinHorizontal(lipgloss.Top, coverBlock, strings.Join(gapLines, "\n"), infoBlock)
	bl := strings.Split(block, "\n")
	blockW := 0
	for _, ln := range bl {
		if lw := lipgloss.Width(ln); lw > blockW {
			blockW = lw
		}
	}
	left := (w - blockW) / 2
	if left < 0 {
		left = 0
	}
	top := (mainH - len(bl)) / 2
	if top < 0 {
		top = 0
	}

	out := make([]string, 0, mainH)
	full := sp(w)
	for i := 0; i < top && len(out) < mainH; i++ {
		out = append(out, full)
	}
	for _, ln := range bl {
		if len(out) >= mainH {
			break
		}
		right := w - left - lipgloss.Width(ln)
		if right < 0 {
			right = 0
		}
		out = append(out, sp(left)+ln+sp(right))
	}
	for len(out) < mainH {
		out = append(out, full)
	}
	return strings.Join(out, "\n")
}

var spectrumGlyphs = []rune("▁▂▃▄▅▆▇█")

func (m Model) spectrum(n int) string {
	var b strings.Builder
	now := float64(time.Now().UnixMilli()) / 1000
	playing := m.playing && m.cur() != nil
	for i := 0; i < n; i++ {
		h := 1
		if playing {
			c := math.Abs(float64(i) - float64(n-1)/2)
			env := 1 - c/(float64(n)*0.60)
			if env < 0.2 {
				env = 0.2
			}
			wob := 0.5 + 0.5*math.Sin(now*2.6+float64(i)*0.55)*math.Cos(now*1.3+float64(i)*0.21)
			h = 1 + int(math.Round(7*env*(0.3+0.7*wob)*(0.75+0.25*math.Sin(float64(i)*1.7+now*0.7))))
		}
		h = clampInt(h, 1, len(spectrumGlyphs))
		b.WriteRune(spectrumGlyphs[h-1])
	}
	return b.String()
}
