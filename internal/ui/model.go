package ui

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"music-tui/internal/library"
	"music-tui/internal/mpv"
)

const (
	focusLib = iota
	focusQueue

	viewList = iota
	viewNowPlaying
)

// Model is the bubbletea model: library list, queue and playback state mirror.
type Model struct {
	dir        string
	displayDir string
	tracks     []*library.Track
	mpv        *mpv.Client

	// library view
	filtered  []*library.Track
	cursor    int
	libScroll int
	focus     int
	sortMode  library.SortMode

	// cover art (thumbnail loaded lazily for the now-playing page)
	cacheDir string
	arts     map[string]*library.Art
	artTried map[string]bool
	artBusy  map[string]bool

	// queue pane
	queue   []*library.Track
	qCursor int
	qScroll int
	qIndex  int // index into queue, -1 when nothing loaded

	// playback mirror (authoritative state lives in mpv; we keep the last values)
	playing bool
	pos     float64
	dur     float64
	vol     int
	gen     int // bumped on each load, stale poll replies are dropped
	toast   string
	errSeq  int

	shuffle bool
	repeat  int // 0 off, 1 all, 2 one

	// search
	query     string
	searching bool

	// now-playing page
	view  int
	npKey string

	width, height int
}

type (
	mpvEventMsg struct{ ev mpv.Event }
	mpvPosMsg   struct {
		gen      int
		pos, dur float64
		ok       bool
	}
	tickMsg struct{}
	errMsg  struct{ err error }
	artMsg  struct {
		path string
		art  *library.Art
		err  error
	}
)

// New builds the initial model. Callback-free: all mpv commands run from Update.
// cacheDir is where cover thumbnails may be cached ("" disables the disk cache).
// initialSort selects the starting library order (and sorts tracks in place).
func New(tracks []*library.Track, dir string, client *mpv.Client, cacheDir string, initialSort library.SortMode) Model {
	if initialSort != library.SortPath {
		library.SortTracks(tracks, initialSort)
	}
	return Model{
		dir:        dir,
		displayDir: displayDir(dir),
		tracks:     tracks,
		mpv:        client,
		filtered:   tracks,
		qIndex:     -1,
		vol:        mpv.DefaultVolume,
		sortMode:   initialSort,
		cacheDir:   cacheDir,
		arts:       make(map[string]*library.Art),
		artTried:   make(map[string]bool),
		artBusy:    make(map[string]bool),
	}
}

func displayDir(dir string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if dir == home {
			return "~"
		}
		if strings.HasPrefix(dir, home+string(filepath.Separator)) {
			return "~" + dir[len(home):]
		}
	}
	return dir
}

// Init starts the mpv event pump and the 200ms UI/position ticker.
func (m Model) Init() tea.Cmd {
	return tea.Batch(waitEvent(m.mpv.Events), tickCmd())
}

func tickCmd() tea.Cmd {
	return tea.Tick(200*time.Millisecond, func(time.Time) tea.Msg { return tickMsg{} })
}

func waitEvent(ch <-chan mpv.Event) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-ch
		if !ok {
			return nil
		}
		return mpvEventMsg{ev: ev}
	}
}

func fetchPos(c *mpv.Client, gen int) tea.Cmd {
	return func() tea.Msg {
		pos, ok, _ := c.GetFloat("time-pos")
		dur, _, _ := c.GetFloat("duration")
		return mpvPosMsg{gen: gen, pos: pos, dur: dur, ok: ok}
	}
}

// visRows is how many list rows fit in the pane at the current height.
func (m Model) visRows() int {
	v := m.height - 6 // appbar + status + keys + pane head + search row + bottom blank
	if v < 1 {
		return 1
	}
	return v
}

func (m *Model) cur() *library.Track {
	if m.qIndex >= 0 && m.qIndex < len(m.queue) {
		return m.queue[m.qIndex]
	}
	return nil
}

func (m *Model) effDur() float64 {
	if m.dur > 0 {
		return m.dur
	}
	if t := m.cur(); t != nil && t.Dur > 0 {
		return t.Dur
	}
	return 0
}

// Update is the single place where state changes happen.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.ensureVisible()
		return m, nil

	case tickMsg:
		cmds := []tea.Cmd{tickCmd()}
		if m.playing && m.cur() != nil {
			cmds = append(cmds, fetchPos(m.mpv, m.gen))
		}
		if c := m.maybeLoadArt(); c != nil {
			cmds = append(cmds, c)
		}
		return m, tea.Batch(cmds...)

	case artMsg:
		delete(m.artBusy, msg.path)
		m.artTried[msg.path] = true
		if msg.art != nil {
			m.arts[msg.path] = msg.art
		}
		return m, nil

	case mpvPosMsg:
		if msg.gen != m.gen || m.cur() == nil {
			return m, nil
		}
		if msg.dur > 0 && m.dur <= 0 {
			m.dur = msg.dur
			if t := m.cur(); t != nil && t.Dur == 0 {
				t.Dur = msg.dur
			}
		}
		if msg.ok {
			m.pos = msg.pos
			if d := m.effDur(); d > 0 && m.pos > d {
				m.pos = d
			}
		}
		return m, nil

	case mpvEventMsg:
		return m.handleEvent(msg.ev)

	case errMsg:
		m.toast = msg.err.Error()
		return m, nil

	case tea.KeyMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

func (m Model) handleEvent(ev mpv.Event) (tea.Model, tea.Cmd) {
	cmds := []tea.Cmd{waitEvent(m.mpv.Events)}
	switch ev.Kind {
	case "end-file":
		switch ev.Reason {
		case "eof":
			m.errSeq = 0
			if c := m.advanceAuto(); c != nil {
				cmds = append(cmds, c)
			}
		case "error":
			m.errSeq++
			if m.errSeq > 3 {
				m.playing = false
				m.toast = "连续播放失败，已停止"
			} else if c := m.advanceAuto(); c != nil {
				cmds = append(cmds, c)
			}
		default:
			// "stop" / "redirect" / "quit": caused by our own loadfile or exit
		}
	case "file-loaded":
		m.errSeq = 0
		m.toast = ""
	}
	return m, tea.Batch(cmds...)
}

func (m Model) handleKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	s := k.String()
	if s == "ctrl+c" {
		return m, tea.Quit
	}
	if m.searching {
		switch s {
		case "enter":
			m.searching = false
		case "esc":
			m.searching = false
			m.query = ""
			m.refilter()
		case "backspace":
			if r := []rune(m.query); len(r) > 0 {
				m.query = string(r[:len(r)-1])
				m.refilter()
			}
		case "up":
			m.move(-1)
		case "down":
			m.move(1)
		default:
			if k.Type == tea.KeyRunes {
				m.query += string(k.Runes)
				m.refilter()
			}
		}
		return m, nil
	}

	switch s {
	case "q":
		return m, tea.Quit
	case "j", "down":
		m.move(1)
	case "k", "up":
		m.move(-1)
	case "enter":
		return m, m.activate()
	case " ":
		return m, m.togglePlay()
	case "tab":
		m.focus = 1 - m.focus
	case "/":
		m.searching = true
		m.cursor = 0
		m.libScroll = 0
	case "n":
		return m, m.nextManual()
	case "p":
		return m, m.prevManual()
	case "left":
		return m, m.seek(-5)
	case "right":
		return m, m.seek(5)
	case "+", "=":
		return m, m.changeVol(5)
	case "-", "_":
		return m, m.changeVol(-5)
	case "s":
		m.toggleShuffle()
	case "r":
		m.repeat = (m.repeat + 1) % 3
	case "o":
		m.cycleSort()
	case "i":
		if m.view == viewNowPlaying {
			m.view = viewList
			return m, nil
		}
		m.view = viewNowPlaying
		return m, m.maybeLoadArt()
	case "esc":
		if m.view == viewNowPlaying {
			m.view = viewList
		}
	}
	return m, nil
}

// ---- playback actions (each returns a tea.Cmd that talks to mpv) ----

func (m *Model) playIndex(i int) tea.Cmd {
	if len(m.queue) == 0 {
		return nil
	}
	i = clampInt(i, 0, len(m.queue)-1)
	m.qIndex = i
	m.qCursor = i
	m.qScroll = fitScroll(m.qCursor, m.qScroll, len(m.queue), m.visRows())
	m.pos = 0
	m.dur = m.queue[i].Dur
	m.playing = true
	m.toast = ""
	m.gen++

	client, path := m.mpv, m.queue[i].Path
	load := func() tea.Msg {
		if err := client.LoadFile(path); err != nil {
			return errMsg{err: err}
		}
		_ = client.SetPause(false)
		return nil
	}
	if c := m.maybeLoadArt(); c != nil {
		return tea.Batch(load, c)
	}
	return load
}

func (m *Model) startFromLibrary() tea.Cmd {
	if len(m.filtered) == 0 {
		return nil
	}
	idx := clampInt(m.cursor, 0, len(m.filtered)-1)
	t := m.filtered[idx]

	q := append([]*library.Track(nil), m.filtered...)
	qi := idx
	if m.shuffle {
		rest := make([]*library.Track, 0, len(q)-1)
		for _, x := range q {
			if x != t {
				rest = append(rest, x)
			}
		}
		shuffleTracks(rest)
		q = append([]*library.Track{t}, rest...)
		qi = 0
	}
	m.queue = q
	return m.playIndex(qi)
}

func (m *Model) activate() tea.Cmd {
	if m.focus == focusLib {
		return m.startFromLibrary()
	}
	if len(m.queue) == 0 {
		return nil
	}
	return m.playIndex(m.qCursor)
}

func (m *Model) togglePlay() tea.Cmd {
	if m.cur() == nil {
		if m.focus == focusQueue && len(m.queue) > 0 {
			return m.playIndex(m.qCursor)
		}
		return m.startFromLibrary()
	}
	m.playing = !m.playing
	client, pause := m.mpv, !m.playing
	return func() tea.Msg {
		_ = client.SetPause(pause)
		return nil
	}
}

// advanceAuto picks the next track after natural EOF (or a failed load).
func (m *Model) advanceAuto() tea.Cmd {
	if m.qIndex < 0 || m.qIndex >= len(m.queue) {
		return nil
	}
	if m.repeat == 2 { // single track loop
		return m.playIndex(m.qIndex)
	}
	ni := m.qIndex + 1
	if ni >= len(m.queue) {
		if m.repeat == 1 { // loop the whole queue
			return m.playIndex(0)
		}
		m.playing = false
		if d := m.effDur(); d > 0 {
			m.pos = d
		}
		return nil
	}
	return m.playIndex(ni)
}

func (m *Model) nextManual() tea.Cmd {
	if m.qIndex < 0 || len(m.queue) == 0 {
		return nil
	}
	ni := m.qIndex + 1
	if ni >= len(m.queue) {
		if m.repeat == 1 {
			ni = 0
		} else {
			return nil
		}
	}
	return m.playIndex(ni)
}

func (m *Model) prevManual() tea.Cmd {
	if m.qIndex < 0 || len(m.queue) == 0 {
		return nil
	}
	if m.pos > 3 {
		m.pos = 0
		client := m.mpv
		return func() tea.Msg {
			_ = client.SeekAbsolute(0)
			return nil
		}
	}
	pi := m.qIndex - 1
	if pi < 0 {
		if m.repeat == 1 {
			pi = len(m.queue) - 1
		} else {
			m.pos = 0
			client := m.mpv
			return func() tea.Msg {
				_ = client.SeekAbsolute(0)
				return nil
			}
		}
	}
	return m.playIndex(pi)
}

func (m *Model) seek(delta float64) tea.Cmd {
	if m.cur() == nil {
		return nil
	}
	upper := m.effDur()
	if upper <= 0 {
		upper = 1e9
	}
	m.pos = clampF(m.pos+delta, 0, upper)
	client := m.mpv
	return func() tea.Msg {
		_ = client.SeekRelative(delta)
		return nil
	}
}

func (m *Model) changeVol(delta int) tea.Cmd {
	m.vol = clampInt(m.vol+delta, 0, 100)
	client, v := m.mpv, m.vol
	return func() tea.Msg {
		_ = client.SetVolume(v)
		return nil
	}
}

func (m *Model) toggleShuffle() {
	m.shuffle = !m.shuffle
	if len(m.queue) == 0 {
		return
	}
	curT := m.cur()
	if m.shuffle {
		rest := make([]*library.Track, 0, len(m.queue))
		for i, t := range m.queue {
			if i != m.qIndex {
				rest = append(rest, t)
			}
		}
		shuffleTracks(rest)
		if curT != nil {
			m.queue = append([]*library.Track{curT}, rest...)
			m.qIndex = 0
		} else {
			m.queue = rest
			m.qIndex = -1
		}
	} else {
		// restore library (path) order; track pointers are unique
		order := make(map[*library.Track]int, len(m.tracks))
		for i, t := range m.tracks {
			order[t] = i
		}
		sort.SliceStable(m.queue, func(a, b int) bool {
			return order[m.queue[a]] < order[m.queue[b]]
		})
		if curT != nil {
			for i, t := range m.queue {
				if t == curT {
					m.qIndex = i
					break
				}
			}
		}
	}
	if m.qIndex >= 0 {
		m.qCursor = m.qIndex
		m.qScroll = fitScroll(m.qCursor, m.qScroll, len(m.queue), m.visRows())
	}
}

func (m *Model) move(delta int) {
	if m.focus == focusLib {
		n := len(m.filtered)
		if n == 0 {
			return
		}
		m.cursor = clampInt(m.cursor+delta, 0, n-1)
		m.libScroll = fitScroll(m.cursor, m.libScroll, n, m.visRows())
		return
	}
	if len(m.queue) == 0 {
		return
	}
	m.qCursor = clampInt(m.qCursor+delta, 0, len(m.queue)-1)
	m.qScroll = fitScroll(m.qCursor, m.qScroll, len(m.queue), m.visRows())
}

func (m *Model) refilter() {
	m.filtered = library.Search(m.tracks, m.query)
	m.cursor = 0
	m.libScroll = 0
}

// cycleSort switches to the next sort mode, reorders the library and keeps
// the cursor on the track that was selected before the change.
func (m *Model) cycleSort() {
	var anchor *library.Track
	if len(m.filtered) > 0 {
		anchor = m.filtered[clampInt(m.cursor, 0, len(m.filtered)-1)]
	}
	m.sortMode = m.sortMode.Next()
	library.SortTracks(m.tracks, m.sortMode)
	m.filtered = library.Search(m.tracks, m.query)
	m.cursor = 0
	if anchor != nil {
		for i, t := range m.filtered {
			if t == anchor {
				m.cursor = i
				break
			}
		}
	}
	m.libScroll = fitScroll(m.cursor, 0, len(m.filtered), m.visRows())
}

// maybeLoadArt starts an asynchronous cover load for the current track when
// the now-playing page is visible and the track has not been tried yet.
func (m *Model) maybeLoadArt() tea.Cmd {
	if m.view != viewNowPlaying {
		return nil
	}
	t := m.cur()
	if t == nil {
		return nil
	}
	if m.artTried[t.Path] || m.artBusy[t.Path] {
		return nil
	}
	if m.artBusy == nil {
		m.artBusy = make(map[string]bool)
	}
	m.artBusy[t.Path] = true
	path, cacheDir := t.Path, m.cacheDir
	return func() tea.Msg {
		art, err := library.LoadCover(path, cacheDir)
		return artMsg{path: path, art: art, err: err}
	}
}

func (m Model) currentArt() *library.Art {
	if t := m.cur(); t != nil && m.arts != nil {
		return m.arts[t.Path]
	}
	return nil
}

// metaDetail is the small metadata line on the now-playing page.
func metaDetail(t *library.Track) string {
	if t == nil {
		return ""
	}
	var parts []string
	if t.Year > 0 {
		parts = append(parts, fmt.Sprintf("%d", t.Year))
	}
	if t.Genre != "" {
		parts = append(parts, t.Genre)
	}
	if t.TrackNo > 0 {
		parts = append(parts, fmt.Sprintf("曲目 %d", t.TrackNo))
	}
	if t.Format != "" {
		parts = append(parts, t.Format)
	}
	return strings.Join(parts, " · ")
}

// nextUpText previews the next track on the now-playing page, following the
// current repeat mode.
func (m Model) nextUpText() string {
	if m.cur() == nil {
		return ""
	}
	if m.repeat == 2 {
		return "单曲循环 · 当前曲目"
	}
	if len(m.queue) == 0 {
		return ""
	}
	ni := m.qIndex + 1
	if ni >= len(m.queue) {
		if m.repeat == 1 {
			ni = 0
		} else {
			return "队列末尾 · 没有下一首"
		}
	}
	if ni < 0 || ni >= len(m.queue) {
		return ""
	}
	nt := m.queue[ni]
	if nt.Artist != "" {
		return "下一首 · " + nt.Title + " — " + nt.Artist
	}
	return "下一首 · " + nt.Title
}

func (m *Model) ensureVisible() {
	vis := m.visRows()
	m.cursor = clampInt(m.cursor, 0, maxInt(0, len(m.filtered)-1))
	m.libScroll = fitScroll(m.cursor, m.libScroll, len(m.filtered), vis)
	if len(m.queue) > 0 {
		m.qCursor = clampInt(m.qCursor, 0, len(m.queue)-1)
		m.qScroll = fitScroll(m.qCursor, m.qScroll, len(m.queue), vis)
	}
}

func shuffleTracks(a []*library.Track) {
	for i := len(a) - 1; i > 0; i-- {
		j := rand.Intn(i + 1)
		a[i], a[j] = a[j], a[i]
	}
}

func metaSub(t *library.Track) string {
	switch {
	case t.Artist != "" && t.Album != "":
		return fmt.Sprintf("%s · %s", t.Artist, t.Album)
	case t.Artist != "":
		return t.Artist
	default:
		return t.Album
	}
}
