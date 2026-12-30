package library

import (
	"bufio"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// cacheVersion must be bumped whenever Track derivation (pinyin keys, file
// name fallback, duration probing) changes in a way cached entries would miss.
const cacheVersion = 1

type fileRef struct {
	rel   string
	path  string
	size  int64
	mtime int64 // UnixNano
}

// cacheEntry is the on-disk form of one Track. Paths are relative to the
// library root so the cache survives a mounted volume changing its prefix.
type cacheEntry struct {
	Rel   string `json:"rel"`
	Size  int64  `json:"size"`
	MTime int64  `json:"mtime"`

	Title       string  `json:"title,omitempty"`
	Artist      string  `json:"artist,omitempty"`
	Album       string  `json:"album,omitempty"`
	AlbumArtist string  `json:"album_artist,omitempty"`
	Genre       string  `json:"genre,omitempty"`
	Year        int     `json:"year,omitempty"`
	TrackNo     int     `json:"track,omitempty"`
	Disc        int     `json:"disc,omitempty"`
	Dur         float64 `json:"dur,omitempty"`
	Format      string  `json:"format,omitempty"`

	PyTitle   string `json:"py_title,omitempty"`
	PyArtist  string `json:"py_artist,omitempty"`
	PyAlbum   string `json:"py_album,omitempty"`
	IniTitle  string `json:"ini_title,omitempty"`
	IniArtist string `json:"ini_artist,omitempty"`
	IniAlbum  string `json:"ini_album,omitempty"`
}

type cacheFile struct {
	Version int          `json:"version"`
	Root    string       `json:"root"`
	Entries []cacheEntry `json:"entries"`
}

// Stats describes one ScanCached run (used by main for progress and tests).
type Stats struct {
	Total     int
	Cached    int
	Parsed    int
	Duration  time.Duration
	CachePath string
	CacheErr  error
}

// DefaultCacheDir is where the index and cover thumbnails live. On macOS this
// is ~/Library/Caches/music-tui.
func DefaultCacheDir() string {
	if d, err := os.UserCacheDir(); err == nil && d != "" {
		return filepath.Join(d, "music-tui")
	}
	return filepath.Join(os.TempDir(), "music-tui")
}

func indexFilePath(cacheDir, absRoot string) string {
	h := sha1.Sum([]byte(absRoot))
	return filepath.Join(cacheDir, "index-"+hex.EncodeToString(h[:])[:12]+".json")
}

// ScanCached scans dir using an incremental on-disk index in cacheDir.
// Files whose relative path, size and mtime match the cached entry are not
// opened at all; everything else has its tags and duration (re)read, in
// parallel. An empty cacheDir disables the cache. force ignores any existing
// index and reparses every file. progress, when non-nil, is called serially
// with (done, total) over the files being parsed.
func ScanCached(dir, cacheDir string, force bool, progress func(done, total int)) ([]*Track, Stats, error) {
	start := time.Now()
	var stats Stats

	absRoot, err := filepath.Abs(dir)
	if err != nil {
		return nil, stats, err
	}
	absRoot = filepath.Clean(absRoot)

	files, err := walkAudio(absRoot)
	if err != nil {
		return nil, stats, err
	}
	stats.Total = len(files)

	var prev map[string]cacheEntry
	cacheOK := false
	cachePath := ""
	if cacheDir != "" {
		cachePath = indexFilePath(cacheDir, absRoot)
		stats.CachePath = cachePath
		if !force {
			prev, cacheOK = loadCache(cachePath, absRoot)
		}
	}

	entries := make([]cacheEntry, len(files))
	var todo []int
	for i, ref := range files {
		if old, ok := prev[ref.rel]; ok && old.Size == ref.size && old.MTime == ref.mtime {
			entries[i] = old
			stats.Cached++
			continue
		}
		todo = append(todo, i)
	}

	stats.Parsed = len(todo)
	if len(todo) > 0 {
		workers := runtime.GOMAXPROCS(0)
		if workers > 8 {
			workers = 8
		}
		if workers > len(todo) {
			workers = len(todo)
		}
		if workers < 1 {
			workers = 1
		}

		jobs := make(chan int)
		var wg sync.WaitGroup
		var done atomic.Int64
		var progMu sync.Mutex

		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for idx := range jobs {
					ref := files[idx]
					meta := readFileMeta(ref.path, ref.size)
					entries[idx] = entryFromMeta(ref, meta)
					n := int(done.Add(1))
					if progress != nil {
						progMu.Lock()
						progress(n, len(todo))
						progMu.Unlock()
					}
				}
			}()
		}
		for _, idx := range todo {
			jobs <- idx
		}
		close(jobs)
		wg.Wait()
	}

	tracks := make([]*Track, 0, len(entries))
	for _, e := range entries {
		if e.Rel == "" {
			continue
		}
		tracks = append(tracks, trackFromEntry(absRoot, e))
	}
	sortByPath(tracks)

	if cacheDir != "" && (force || !cacheOK || stats.Parsed > 0 || len(prev) != len(entries)) {
		cf := cacheFile{Version: cacheVersion, Root: absRoot, Entries: entries}
		if err := saveCache(cachePath, cf); err != nil {
			stats.CacheErr = err
		}
	}
	stats.Duration = time.Since(start)
	return tracks, stats, nil
}

func entryFromMeta(ref fileRef, m fileMeta) cacheEntry {
	pyT, iniT := makeKeys(m.Title)
	pyA, iniA := makeKeys(m.Artist)
	pyB, iniB := makeKeys(m.Album)
	return cacheEntry{
		Rel:         ref.rel,
		Size:        ref.size,
		MTime:       ref.mtime,
		Title:       m.Title,
		Artist:      m.Artist,
		Album:       m.Album,
		AlbumArtist: m.AlbumArtist,
		Genre:       m.Genre,
		Year:        m.Year,
		TrackNo:     m.TrackNo,
		Disc:        m.Disc,
		Dur:         m.Dur,
		Format:      m.Format,
		PyTitle:     pyT,
		PyArtist:    pyA,
		PyAlbum:     pyB,
		IniTitle:    iniT,
		IniArtist:   iniA,
		IniAlbum:    iniB,
	}
}

func trackFromEntry(root string, e cacheEntry) *Track {
	t := &Track{
		Path:        filepath.Join(root, filepath.FromSlash(e.Rel)),
		Rel:         e.Rel,
		Title:       e.Title,
		Artist:      e.Artist,
		Album:       e.Album,
		AlbumArtist: e.AlbumArtist,
		Genre:       e.Genre,
		Year:        e.Year,
		TrackNo:     e.TrackNo,
		Disc:        e.Disc,
		Dur:         e.Dur,
		Format:      e.Format,
	}
	t.keys[0] = keySet{raw: normalizeRaw(e.Title), py: e.PyTitle, ini: e.IniTitle}
	t.keys[1] = keySet{raw: normalizeRaw(e.Artist), py: e.PyArtist, ini: e.IniArtist}
	t.keys[2] = keySet{raw: normalizeRaw(e.Album), py: e.PyAlbum, ini: e.IniAlbum}

	// Safety net for hand-edited or partially written cache entries.
	for i, s := range [3]string{t.Title, t.Artist, t.Album} {
		if t.keys[i].py == "" && t.keys[i].ini == "" && strings.TrimSpace(s) != "" {
			t.keys[i] = computeKeySet(s)
		}
	}
	return t
}

func loadCache(path, absRoot string) (map[string]cacheEntry, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var cf cacheFile
	if err := json.Unmarshal(b, &cf); err != nil {
		return nil, false
	}
	if cf.Version != cacheVersion || cf.Root != absRoot {
		return nil, false
	}
	m := make(map[string]cacheEntry, len(cf.Entries))
	for _, e := range cf.Entries {
		if e.Rel != "" {
			m[e.Rel] = e
		}
	}
	return m, true
}

func saveCache(path string, cf cacheFile) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".index-*.json")
	if err != nil {
		return err
	}
	name := tmp.Name()
	cleanup := func() {
		tmp.Close()
		os.Remove(name)
	}

	bw := bufio.NewWriterSize(tmp, 256*1024)
	enc := json.NewEncoder(bw)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(&cf); err != nil {
		cleanup()
		return err
	}
	if err := bw.Flush(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}
