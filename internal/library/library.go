// Package library scans a music directory into a flat track list.
//
// M1: metadata comes from embedded tags (with a file-name fallback), durations
// are probed per format, and the whole index is cached on disk so that later
// starts only re-read files whose path, size or mtime changed. Search and
// sorting understand Chinese through pinyin and pinyin initials.
package library

import (
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
)

// Track is one audio file. Tracks are shared by pointer between the library
// view and the queue so that a duration discovered during playback shows up
// everywhere.
type Track struct {
	Path        string
	Rel         string // slash-separated path relative to the library root (cache key)
	Title       string
	Artist      string
	Album       string
	AlbumArtist string
	Genre       string
	Year        int
	TrackNo     int
	Disc        int
	Dur         float64
	Format      string

	// keys holds search/sort keys for title, artist and album (pinyin + initials).
	keys [3]keySet
}

var audioExt = map[string]bool{
	".mp3": true, ".flac": true, ".m4a": true, ".m4b": true, ".aac": true,
	".wav": true, ".ogg": true, ".oga": true, ".opus": true,
	".aiff": true, ".aif": true,
}

// Scan walks dir recursively and returns every audio file found, sorted by
// path so files from the same album stay together. Hidden files and folders
// are skipped. It does not use or write any cache; prefer ScanCached in the app.
func Scan(dir string) ([]*Track, error) {
	tracks, _, err := ScanCached(dir, "", false, nil)
	return tracks, err
}

// walkAudio returns audio files below root in lexical walk order. Per-entry
// errors are ignored; only an unreadable root fails.
func walkAudio(root string) ([]fileRef, error) {
	var out []fileRef
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == root {
				return err
			}
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if p != root && strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(name, ".") {
			return nil
		}
		if !audioExt[strings.ToLower(filepath.Ext(name))] {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		out = append(out, fileRef{
			rel:   filepath.ToSlash(rel),
			path:  p,
			size:  info.Size(),
			mtime: info.ModTime().UnixNano(),
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// sortByPath orders tracks by relative path, case-insensitively, matching the
// directory-order mode. Case ties fall back to the exact path for determinism.
func sortByPath(tracks []*Track) {
	sort.SliceStable(tracks, func(i, j int) bool {
		a, b := strings.ToLower(tracks[i].Rel), strings.ToLower(tracks[j].Rel)
		if a != b {
			return a < b
		}
		return tracks[i].Rel < tracks[j].Rel
	})
}
