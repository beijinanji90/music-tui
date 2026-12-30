package library

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParseFileName(t *testing.T) {
	cases := []struct {
		stem, title, artist string
	}{
		{"测试歌手 - 晨光", "晨光", "测试歌手"},
		{"01 - 测试歌手 - 晨光", "晨光", "测试歌手"},
		{"02. 晴天", "晴天", ""},
		{"03_夜曲", "夜曲", ""},
		{"1984 - 夜曲", "夜曲", "1984"}, // 4 digits: "1984" is the artist
		{"7 Years", "7 Years", ""},  // no separator after the single digit
		{"无人声 - 静默", "静默", "无人声"},
		{"纯音乐", "纯音乐", ""},
	}
	for _, c := range cases {
		title, artist := parseFileName(c.stem)
		if title != c.title || artist != c.artist {
			t.Errorf("parseFileName(%q) = (%q, %q), want (%q, %q)", c.stem, title, artist, c.title, c.artist)
		}
	}
}

func TestScanMetadataAndDuration(t *testing.T) {
	tracks, _, err := ScanCached("testdata", "", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	byRel := map[string]*Track{}
	for _, tr := range tracks {
		byRel[tr.Rel] = tr
	}
	if len(byRel) != 7 {
		t.Fatalf("scanned %d tracks, want 7", len(byRel))
	}

	type want struct {
		title, artist, album, genre, format string
		year, track, disc                   int
		dur                                 float64
	}
	wants := map[string]want{
		"sample.mp3":  {"测试之歌", "张三", "测试专辑", "电子", "MP3", 2024, 2, 1, 3.0302},
		"sample.flac": {"Lossless Echo", "The Testers", "Fixtures", "Post Rock", "FLAC", 2019, 1, 0, 4.0},
		"sample.m4a":  {"M4A 曲目", "李四", "苹果", "流行", "M4A", 2022, 5, 0, 5.0},
		"sample.wav":  {"Wav Song", "RIFF Artist", "Chunks", "Ambient", "WAV", 2018, 4, 0, 2.0},
		"sample.ogg":  {"Ogg 船歌", "河", "水", "", "OGG", 2017, 1, 0, 3.5},
		"sample.opus": {"Opus 夜航", "海", "潮", "", "OPUS", 2020, 2, 0, 2.5065},
		// AIFF tags are not readable by our tag reader: fall back to the file name
		// and the containing folder; duration still comes from the COMM chunk.
		"Analog - AIFF Sunrise.aiff": {"AIFF Sunrise", "Analog", "testdata", "", "AIFF", 0, 0, 0, 2.0},
	}
	for rel, w := range wants {
		tr := byRel[rel]
		if tr == nil {
			t.Errorf("%s: not scanned", rel)
			continue
		}
		if tr.Title != w.title || tr.Artist != w.artist || tr.Album != w.album {
			t.Errorf("%s: got (%q, %q, %q), want (%q, %q, %q)", rel, tr.Title, tr.Artist, tr.Album, w.title, w.artist, w.album)
		}
		if tr.Year != w.year || tr.TrackNo != w.track || tr.Disc != w.disc {
			t.Errorf("%s: year/track/disc = %d/%d/%d, want %d/%d/%d", rel, tr.Year, tr.TrackNo, tr.Disc, w.year, w.track, w.disc)
		}
		if tr.Format != w.format {
			t.Errorf("%s: format = %q, want %q", rel, tr.Format, w.format)
		}
		if tr.Genre != w.genre {
			t.Errorf("%s: genre = %q, want %q", rel, tr.Genre, w.genre)
		}
		if math.Abs(tr.Dur-w.dur) > 0.08 {
			t.Errorf("%s: duration = %.4f, want ~%.4f", rel, tr.Dur, w.dur)
		}
	}

	// Pinyin keys for a mixed Han/Latin title.
	m4a := byRel["sample.m4a"]
	if got := m4a.keys[0].py; got != "m4aqumu" {
		t.Errorf("m4a pinyin = %q, want m4aqumu", got)
	}
	if got := m4a.keys[0].ini; got != "m4aqm" {
		t.Errorf("m4a initials = %q, want m4aqm", got)
	}
}

func TestScanCacheIncremental(t *testing.T) {
	src := "testdata"
	dir := t.TempDir()
	cacheDir := filepath.Join(t.TempDir(), "cache")
	copyFile(t, filepath.Join(src, "sample.mp3"), filepath.Join(dir, "sample.mp3"))
	copyFile(t, filepath.Join(src, "sample.flac"), filepath.Join(dir, "sample.flac"))

	// First run: everything parsed, progress reaches the total.
	var calls []int
	tracks, st, err := ScanCached(dir, cacheDir, false, func(done, total int) {
		if done > len(calls) {
			calls = append(calls, done)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(tracks) != 2 || st.Total != 2 || st.Parsed != 2 || st.Cached != 0 {
		t.Fatalf("first scan: tracks=%d stats=%+v", len(tracks), st)
	}
	if len(calls) == 0 || calls[len(calls)-1] != 2 {
		t.Errorf("progress calls = %v, want to reach 2", calls)
	}
	if st.CacheErr != nil {
		t.Errorf("cache write error: %v", st.CacheErr)
	}
	if _, err := os.Stat(st.CachePath); err != nil {
		t.Fatalf("cache file not written: %v", err)
	}

	// Second run: fully cached, no parsing, no progress callbacks.
	calls = nil
	tracks, st, err = ScanCached(dir, cacheDir, false, func(done, total int) { calls = append(calls, done) })
	if err != nil {
		t.Fatal(err)
	}
	if len(tracks) != 2 || st.Cached != 2 || st.Parsed != 0 {
		t.Fatalf("second scan: tracks=%d stats=%+v", len(tracks), st)
	}
	if len(calls) != 0 {
		t.Errorf("unexpected progress calls on cached scan: %v", calls)
	}
	// Cached data must be just as complete as freshly parsed data.
	for i, tr := range tracks {
		if tr.Title == "" || tr.Dur <= 0 {
			t.Errorf("cached track %d incomplete: %+v", i, tr)
		}
		if len(tr.keys[0].py) == 0 || len(tr.keys[1].py) == 0 || len(tr.keys[2].py) == 0 {
			t.Errorf("cached track %d lost pinyin keys: %+v", i, tr.keys)
		}
	}

	// Add one file: only that file is parsed.
	copyFile(t, filepath.Join(src, "sample.wav"), filepath.Join(dir, "sample.wav"))
	_, st, err = ScanCached(dir, cacheDir, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if st.Total != 3 || st.Cached != 2 || st.Parsed != 1 {
		t.Fatalf("after add: %+v", st)
	}

	// Touch one file: only the touched one is reparsed.
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(filepath.Join(dir, "sample.mp3"), future, future); err != nil {
		t.Fatal(err)
	}
	_, st, err = ScanCached(dir, cacheDir, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if st.Total != 3 || st.Cached != 2 || st.Parsed != 1 {
		t.Fatalf("after touch: %+v", st)
	}

	// Remove one file: cache shrinks without reparsing anything.
	if err := os.Remove(filepath.Join(dir, "sample.wav")); err != nil {
		t.Fatal(err)
	}
	_, st, err = ScanCached(dir, cacheDir, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if st.Total != 2 || st.Cached != 2 || st.Parsed != 0 {
		t.Fatalf("after remove: %+v", st)
	}

	// force reparses everything.
	_, st, err = ScanCached(dir, cacheDir, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if st.Total != 2 || st.Parsed != 2 || st.Cached != 0 {
		t.Fatalf("after force: %+v", st)
	}
}

func TestCorruptAudioFallsBack(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "01 - 坏文件.mp3"), []byte("this is definitely not an mp3 file"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "garbage.flac"), []byte{0xff, 0x00, 0x13, 0x37, 0x42}, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "empty.ogg"), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	tracks, _, err := ScanCached(dir, t.TempDir(), false, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]*Track{}
	for _, tr := range tracks {
		got[tr.Rel] = tr
	}
	if len(got) != 3 {
		t.Fatalf("scanned %d files, want 3: %v", len(got), got)
	}
	if tr := got["01 - 坏文件.mp3"]; tr == nil || tr.Title != "坏文件" || tr.Dur != 0 || tr.Format != "MP3" {
		t.Errorf("corrupt mp3 fallback = %+v", tr)
	}
	if tr := got["garbage.flac"]; tr == nil || tr.Title != "garbage" || tr.Dur != 0 || tr.Format != "FLAC" {
		t.Errorf("corrupt flac fallback = %+v", tr)
	}
	if tr := got["empty.ogg"]; tr == nil || tr.Title != "empty" || tr.Dur != 0 {
		t.Errorf("empty ogg fallback = %+v", tr)
	}
}

func TestParseSortMode(t *testing.T) {
	want := map[string]SortMode{
		"path": SortPath, "": SortPath, "title": SortTitle, "artist": SortArtist,
		"album": SortAlbum, "year": SortYear, "duration": SortDur, "dur": SortDur,
	}
	for in, w := range want {
		got, ok := ParseSortMode(in)
		if !ok || got != w {
			t.Errorf("ParseSortMode(%q) = (%v, %v), want (%v, true)", in, got, ok, w)
		}
	}
	if _, ok := ParseSortMode("bogus"); ok {
		t.Error("ParseSortMode(bogus) should fail")
	}
}

func TestScanCacheCorruptFallsBack(t *testing.T) {
	dir := t.TempDir()
	copyFile(t, filepath.Join("testdata", "sample.mp3"), filepath.Join(dir, "sample.mp3"))
	cacheDir := filepath.Join(t.TempDir(), "cache")
	_, st, err := ScanCached(dir, cacheDir, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(st.CachePath, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	tracks, st, err := ScanCached(dir, cacheDir, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(tracks) != 1 || st.Parsed != 1 || st.Cached != 0 {
		t.Fatalf("corrupt cache should force a reparse: %+v", st)
	}
	// The rewritten file must be valid again.
	_, st, err = ScanCached(dir, cacheDir, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if st.Parsed != 0 || st.Cached != 1 {
		t.Fatalf("cache was not repaired: %+v", st)
	}
}

func TestLoadCover(t *testing.T) {
	cacheDir := filepath.Join(t.TempDir(), "cache")

	mp3, err := LoadCover(filepath.Join("testdata", "sample.mp3"), cacheDir)
	if err != nil {
		t.Fatalf("mp3 cover: %v", err)
	}
	if mp3.W != ArtSize || mp3.H != ArtSize || len(mp3.Pix) != ArtSize*ArtSize {
		t.Fatalf("unexpected art geometry: %dx%d len=%d", mp3.W, mp3.H, len(mp3.Pix))
	}
	if uniformArt(mp3) {
		t.Errorf("mp3 cover thumbnail is a single flat colour")
	}

	// Second call should be served from the PNG cache and give identical pixels.
	again, err := LoadCover(filepath.Join("testdata", "sample.mp3"), cacheDir)
	if err != nil {
		t.Fatalf("cached cover: %v", err)
	}
	if !artEqual(again, mp3) {
		t.Fatalf("cached art differs from freshly decoded art")
	}
	files, _ := os.ReadDir(filepath.Join(cacheDir, "covers"))
	if len(files) != 1 {
		t.Errorf("covers cache has %d files after two loads, want 1", len(files))
	}

	// FLAC and M4A carry covers too; their thumbnails differ from the MP3 one.
	flac, err := LoadCover(filepath.Join("testdata", "sample.flac"), cacheDir)
	if err != nil {
		t.Fatalf("flac cover: %v", err)
	}
	if artEqual(flac, mp3) {
		t.Errorf("flac and mp3 covers produced identical art")
	}
	if _, err := LoadCover(filepath.Join("testdata", "sample.m4a"), cacheDir); err != nil {
		t.Fatalf("m4a cover: %v", err)
	}

	// Files without embedded art report ErrNoArt.
	if _, err := LoadCover(filepath.Join("testdata", "sample.wav"), cacheDir); !errors.Is(err, ErrNoArt) {
		t.Errorf("wav cover err = %v, want ErrNoArt", err)
	}
	if _, err := LoadCover(filepath.Join("testdata", "sample.ogg"), cacheDir); !errors.Is(err, ErrNoArt) {
		t.Errorf("ogg cover err = %v, want ErrNoArt", err)
	}
}

func artEqual(a, b *Art) bool {
	if a.W != b.W || a.H != b.H || len(a.Pix) != len(b.Pix) {
		return false
	}
	for i := range a.Pix {
		if a.Pix[i] != b.Pix[i] {
			return false
		}
	}
	return true
}

func uniformArt(a *Art) bool {
	first := a.Pix[0]
	for _, p := range a.Pix[1:] {
		if p != first {
			return false
		}
	}
	return true
}

func copyFile(t *testing.T, src, dst string) {
	t.Helper()
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// ---- search & sort ----

func searchTracks() []*Track {
	return []*Track{
		{Rel: "a", Path: "/a", Title: "夜曲", Artist: "周杰伦", Album: "十一月的萧邦", Year: 2005, Dur: 226},
		{Rel: "b", Path: "/b", Title: "晴天", Artist: "周杰伦", Album: "叶惠美", Year: 2003, Dur: 269},
		{Rel: "c", Path: "/c", Title: "晨光", Artist: "李志", Album: "清晨", Year: 2023, Dur: 240},
		{Rel: "d", Path: "/d", Title: "山阴路的夏天", Artist: "李志", Album: "工体东路没有人", Year: 2009, Dur: 282},
		{Rel: "e", Path: "/e", Title: "The Less I Know the Better", Artist: "Tame Impala", Album: "Currents", Year: 2015, Dur: 216},
	}
}

func titles(ts []*Track) []string {
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = t.Title
	}
	return out
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestSearchPinyinAndInitials(t *testing.T) {
	tr := searchTracks()
	cases := []struct {
		q    string
		want []string
	}{
		{"夜曲", []string{"夜曲"}},
		{"yequ", []string{"夜曲"}},
		{"yq", []string{"夜曲"}},
		{"YEQU", []string{"夜曲"}},
		{"zhoujielun", []string{"夜曲", "晴天"}},
		{"zjl", []string{"夜曲", "晴天"}},
		{"周杰伦", []string{"夜曲", "晴天"}},
		{"lizhi", []string{"晨光", "山阴路的夏天"}},
		{"lz", []string{"晨光", "山阴路的夏天"}},
		{"qingtian", []string{"晴天"}},
		{"qt", []string{"晴天"}},
		{"shanyin", []string{"山阴路的夏天"}},
		{"gtdlmyr", []string{"山阴路的夏天"}}, // album initials
		{"xiatian", []string{"山阴路的夏天"}},
		{"tame", []string{"The Less I Know the Better"}},
		{"impala", []string{"The Less I Know the Better"}},
		{"currents", []string{"The Less I Know the Better"}},
		{"lizhi xiatian", []string{"山阴路的夏天"}}, // tokens may hit different fields
		{"lizhi qingtian", []string{}},        // every token must match
		{"zzz", []string{}},
	}
	for _, c := range cases {
		got := titles(Search(tr, c.q))
		if !equalStrings(got, c.want) {
			t.Errorf("Search(%q) = %v, want %v", c.q, got, c.want)
		}
	}
	if got := Search(tr, "  "); len(got) != len(tr) {
		t.Errorf("blank query returned %d tracks, want all %d", len(got), len(tr))
	}
}

func TestSearchRanking(t *testing.T) {
	tr := []*Track{
		{Rel: "1", Title: "月光", Artist: "甲"},
		{Rel: "2", Title: "晨光", Artist: "乙"},
		{Rel: "3", Title: "光", Artist: "丙"},
		{Rel: "4", Title: "某一首", Artist: "丁", Album: "光年"},
	}
	got := titles(Search(tr, "光"))
	// 光 = title exact (100*10 + 1000); 月光/晨光 = title contains (60*10);
	// 某一首 only matches through its album 光年 (60*5).
	want := []string{"光", "月光", "晨光", "某一首"}
	if !equalStrings(got, want) {
		t.Fatalf("ranking for 光 = %v, want %v", got, want)
	}

	// Latin: exact title beats title that merely contains the token.
	en := []*Track{
		{Rel: "1", Title: "Better Days", Artist: "X"},
		{Rel: "2", Title: "Better", Artist: "Y"},
	}
	if got := titles(Search(en, "better")); !equalStrings(got, []string{"Better", "Better Days"}) {
		t.Fatalf("ranking for better = %v", got)
	}
}

func TestSortModes(t *testing.T) {
	fresh := func() []*Track { return searchTracks() }

	cases := []struct {
		mode SortMode
		want []string
	}{
		{SortPath, []string{"夜曲", "晴天", "晨光", "山阴路的夏天", "The Less I Know the Better"}},
		{SortTitle, []string{"晨光", "晴天", "山阴路的夏天", "The Less I Know the Better", "夜曲"}},
		{SortArtist, []string{"山阴路的夏天", "晨光", "The Less I Know the Better", "夜曲", "晴天"}},
		{SortAlbum, []string{"The Less I Know the Better", "山阴路的夏天", "晨光", "夜曲", "晴天"}},
		{SortYear, []string{"晨光", "The Less I Know the Better", "山阴路的夏天", "夜曲", "晴天"}},
		{SortDur, []string{"The Less I Know the Better", "夜曲", "晨光", "晴天", "山阴路的夏天"}},
	}
	for _, c := range cases {
		tr := fresh()
		SortTracks(tr, c.mode)
		if got := titles(tr); !equalStrings(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.mode, got, c.want)
		}
	}

	// Missing years and durations sort last.
	tr := []*Track{
		{Rel: "1", Title: "无年份", Year: 0, Dur: 0},
		{Rel: "2", Title: "旧歌", Year: 1999, Dur: 100},
		{Rel: "3", Title: "新歌", Year: 2024, Dur: 200},
	}
	SortTracks(tr, SortYear)
	if got := titles(tr); !equalStrings(got, []string{"新歌", "旧歌", "无年份"}) {
		t.Errorf("year with missing: %v", got)
	}
	SortTracks(tr, SortDur)
	if got := titles(tr); !equalStrings(got, []string{"旧歌", "新歌", "无年份"}) {
		t.Errorf("duration with missing: %v", got)
	}

	// Mode cycling covers every mode and returns to the start.
	m := SortPath
	for i := 0; i < int(SortModeCount); i++ {
		m = m.Next()
	}
	if m != SortPath {
		t.Errorf("Next() cycle ended on %v, want SortPath", m)
	}
}
