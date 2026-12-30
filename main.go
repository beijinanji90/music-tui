// music-tui — a terminal music player.
//
// M1: cached library index (tags, durations, pinyin search keys), embedded
// cover art shown as a half-block mosaic, pinyin/initials search and sorting,
// mpv playback over JSON IPC, list / queue / now-playing views.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"music-tui/internal/library"
	"music-tui/internal/mpv"
	"music-tui/internal/ui"
)

// findMPV resolves the mpv executable: explicit -mpv flag, then $PATH, then
// the copy bundled at third_party/mpv.app next to the binary or in the cwd.
func findMPV(flagVal string) string {
	if flagVal != "" && flagVal != "mpv" {
		return flagVal
	}
	if p, err := exec.LookPath("mpv"); err == nil {
		return p
	}
	var bases []string
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		bases = append(bases, dir, filepath.Join(dir, ".."))
	}
	if cwd, err := os.Getwd(); err == nil {
		bases = append(bases, cwd)
	}
	for _, b := range bases {
		for _, rel := range []string{
			filepath.Join("third_party", "mpv.app", "Contents", "MacOS", "mpv"),
			filepath.Join("mpv.app", "Contents", "MacOS", "mpv"),
		} {
			p := filepath.Join(b, rel)
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return p
			}
		}
	}
	return "mpv"
}

func main() {
	defDir := ""
	if home, err := os.UserHomeDir(); err == nil {
		defDir = filepath.Join(home, "Music")
	}

	dir := flag.String("dir", defDir, "音乐目录（递归扫描）")
	mpvFlag := flag.String("mpv", "mpv", "mpv 可执行文件路径（默认：PATH 中的 mpv，或项目内 third_party/mpv.app）")
	cacheDir := flag.String("cache", library.DefaultCacheDir(), "索引与封面缓存目录（设为空字符串可关闭缓存）")
	refresh := flag.Bool("refresh", false, "忽略已有缓存，重新解析全部文件的标签与时长")
	sortFlag := flag.String("sort", "path", "初始排序：path|title|artist|album|year|duration")
	flag.Parse()

	if *dir == "" {
		fmt.Fprintln(os.Stderr, "无法确定音乐目录，请用 -dir 指定")
		os.Exit(2)
	}
	sortMode, ok := library.ParseSortMode(*sortFlag)
	if !ok {
		fmt.Fprintf(os.Stderr, "未知的排序方式 %q（可选：path|title|artist|album|year|duration）\n", *sortFlag)
		os.Exit(2)
	}
	mpvBin := findMPV(*mpvFlag)
	if mpvBin == "mpv" {
		fmt.Fprintln(os.Stderr, "找不到 mpv：请执行 `brew install mpv`，或用 -mpv 指定路径。")
		os.Exit(1)
	}

	if st, err := os.Stat(*dir); err != nil || !st.IsDir() {
		fmt.Fprintf(os.Stderr, "音乐目录不存在: %s\n用 -dir 指定一个存放音频文件的目录。\n", *dir)
		os.Exit(1)
	}

	// First run over a large library parses tags in parallel; show a simple
	// progress line on stderr (cleared before the TUI takes over the terminal).
	var lastPrint time.Time
	printed := false
	tracks, stats, err := library.ScanCached(*dir, *cacheDir, *refresh, func(done, total int) {
		now := time.Now()
		if done == total || now.Sub(lastPrint) > 120*time.Millisecond {
			fmt.Fprintf(os.Stderr, "\r\033[K解析标签与时长 %d/%d", done, total)
			lastPrint = now
			printed = true
		}
	})
	if printed {
		fmt.Fprint(os.Stderr, "\r\033[K")
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "扫描目录失败: %v\n", err)
		os.Exit(1)
	}
	if stats.CacheErr != nil {
		fmt.Fprintf(os.Stderr, "注意：索引缓存写入失败（不影响播放）：%v\n", stats.CacheErr)
	}

	// MUSIC_TUI_MPV_ARGS lets you append extra mpv flags (e.g. "--ao=null" for
	// headless smoke tests).
	extra := strings.Fields(os.Getenv("MUSIC_TUI_MPV_ARGS"))
	client, err := mpv.Start(mpvBin, extra...)
	if err != nil {
		fmt.Fprintf(os.Stderr, "启动 mpv 失败: %v\n", err)
		os.Exit(1)
	}
	defer client.Close()

	p := tea.NewProgram(ui.New(tracks, *dir, client, *cacheDir, sortMode), tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "界面异常退出: %v\n", err)
		os.Exit(1)
	}
}
