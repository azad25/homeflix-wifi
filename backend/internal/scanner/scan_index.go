package scanner

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"homeflix-backend/internal/mediafiles"
	"homeflix-backend/internal/models"
)

// A library scan used to spend most of its time on files it had nothing
// to do with: it walked into app, code and extras folders, looked up every
// file it could not find by path by loading the whole library (twice, with
// genres and subtitles), re-added every subtitle file on every run, walked
// the drives again to "validate", and searched the whole tree once per
// missing entry during Scan & Sync. The pieces here let each scan read the
// library once and skip what it already knows.

// scanLookup is what the media service offers the scanner for this (the
// real service and its adapter have it; test fakes may not, and the
// scanner then falls back to the old lookups).
type scanLookup interface {
	MediaFileIndex() ([]models.MediaFileRow, error)
	ExternalSubtitleRows(mediaID uint, path string) (tracks, legacy int64, err error)
	UpsertExternalSubtitleTrack(track *models.SubtitleTrack) error
	DedupeExternalSubtitles() (int64, error)
}

func (s *MediaScanner) lookup() scanLookup {
	l, _ := s.mediaService.(scanLookup)
	return l
}

// knownFile is one media entry as the index holds it.
type knownFile struct {
	id      uint
	size    int64
	updated time.Time
	deleted bool
}

// fileIndex: every media entry by file path, live entries also by file name.
type fileIndex struct {
	built  time.Time
	byPath map[string]knownFile
	byName map[string][]string // file name -> live paths
	names  map[string]string   // live path -> normalized file name (fuzzy moves)
}

// treeIndex: the video files on the drives, walked once per Scan & Sync.
type treeIndex struct {
	paths  []string
	byName map[string][]string
	titles map[string]string // path -> normalized title (filled on first use)
}

type scanState struct {
	mu        sync.Mutex
	idx       *fileIndex
	tree      *treeIndex
	attempted map[string]bool // video files a running scan already handled
	worked    atomic.Int64    // files that needed real work (probe, lookups, save)
}

// indexMaxAge: outside a scan (file watcher) the index is rebuilt when older.
const indexMaxAge = 2 * time.Minute

func (s *MediaScanner) buildIndex() *fileIndex {
	l := s.lookup()
	if l == nil {
		return nil
	}
	rows, err := l.MediaFileIndex()
	if err != nil {
		log.Printf("⚠️ Scan index unavailable: %v", err)
		return nil
	}
	idx := &fileIndex{
		built:  time.Now(),
		byPath: make(map[string]knownFile, len(rows)),
		byName: make(map[string][]string, len(rows)),
		names:  make(map[string]string, len(rows)),
	}
	for _, r := range rows {
		if r.FilePath == "" {
			continue
		}
		k := knownFile{id: r.ID, size: r.FileSize, updated: r.UpdatedAt, deleted: r.Deleted}
		// A live entry wins over a deleted one with the same path.
		if old, ok := idx.byPath[r.FilePath]; ok && !old.deleted {
			continue
		}
		idx.byPath[r.FilePath] = k
		if !r.Deleted {
			name := filepath.Base(r.FilePath)
			idx.byName[name] = append(idx.byName[name], r.FilePath)
			idx.names[r.FilePath] = s.normalizeTitleForComparison(strings.TrimSuffix(name, filepath.Ext(name)))
		}
	}
	return idx
}

// index returns the current index, rebuilding it when it is missing or
// (outside a scan) old. nil when the media service can't provide one.
func (s *MediaScanner) index() *fileIndex {
	s.known.mu.Lock()
	defer s.known.mu.Unlock()
	if s.known.idx != nil && (s.known.attempted != nil || time.Since(s.known.idx.built) < indexMaxAge) {
		return s.known.idx
	}
	s.known.idx = s.buildIndex()
	return s.known.idx
}

// beginScan reads the library once for the scan that is starting and
// removes repeated subtitle rows left by earlier scans.
func (s *MediaScanner) beginScan() {
	if l := s.lookup(); l != nil {
		if n, err := l.DedupeExternalSubtitles(); err != nil {
			log.Printf("⚠️ Subtitle tidy-up failed: %v", err)
		} else if n > 0 {
			log.Printf("🧹 Removed %d repeated subtitle entries", n)
		}
	}
	idx := s.buildIndex()
	s.known.mu.Lock()
	s.known.idx = idx
	s.known.attempted = map[string]bool{}
	s.known.mu.Unlock()
}

// endScan drops what the scan collected.
func (s *MediaScanner) endScan() {
	s.known.mu.Lock()
	s.known.attempted = nil
	s.known.tree = nil
	s.known.mu.Unlock()
}

func (s *MediaScanner) knownFileAt(path string) (knownFile, bool) {
	idx := s.index()
	if idx == nil {
		return knownFile{}, false
	}
	s.known.mu.Lock()
	defer s.known.mu.Unlock()
	k, ok := idx.byPath[path]
	return k, ok
}

// rememberFile records a media entry the scan just stored.
func (s *MediaScanner) rememberFile(path string, id uint, size int64) {
	s.known.mu.Lock()
	defer s.known.mu.Unlock()
	idx := s.known.idx
	if idx == nil || path == "" {
		return
	}
	if old, ok := idx.byPath[path]; !ok || old.deleted {
		name := filepath.Base(path)
		idx.byName[name] = append(idx.byName[name], path)
		idx.names[path] = s.normalizeTitleForComparison(strings.TrimSuffix(name, filepath.Ext(name)))
	}
	idx.byPath[path] = knownFile{id: id, size: size, updated: time.Now()}
}

func (s *MediaScanner) markAttempted(path string) {
	s.known.mu.Lock()
	if s.known.attempted != nil {
		s.known.attempted[path] = true
	}
	s.known.mu.Unlock()
}

func (s *MediaScanner) wasAttempted(path string) bool {
	s.known.mu.Lock()
	defer s.known.mu.Unlock()
	return s.known.attempted[path]
}

// movedCandidates: live entries that could be this file moved from
// elsewhere. Only entries whose own file is gone count (two shows can both
// have "Episode 1.mkv"; the second one used to take over the first one's
// entry, and the two then swapped paths on every scan). ok is false when
// there is no index (callers use the old lookup).
func (s *MediaScanner) movedCandidates(path string) (paths []string, ok bool) {
	idx := s.index()
	if idx == nil {
		return nil, false
	}
	name := filepath.Base(path)
	s.known.mu.Lock()
	same := append([]string(nil), idx.byName[name]...)
	s.known.mu.Unlock()
	for _, p := range same {
		if p != path && fileGone(p) {
			paths = append(paths, p)
		}
	}
	if len(paths) > 0 {
		return paths, true
	}
	// No entry with the same file name: a renamed file with a very similar name.
	want := s.normalizeTitleForComparison(strings.TrimSuffix(name, filepath.Ext(name)))
	if want == "" {
		return nil, true
	}
	s.known.mu.Lock()
	var similar []string
	for p, n := range idx.names {
		if p != path && n != "" && s.calculateTitleSimilarity(want, n) > 0.8 {
			similar = append(similar, p)
		}
	}
	s.known.mu.Unlock()
	for _, p := range similar {
		if fileGone(p) {
			paths = append(paths, p)
		}
	}
	return paths, true
}

func fileGone(p string) bool {
	_, err := os.Stat(p)
	return os.IsNotExist(err)
}

// libraryWalkRoots: the library folders, each walked once (a folder inside
// another library folder is covered by the outer one).
func (s *MediaScanner) libraryWalkRoots() []string {
	var roots []string
	seen := map[string]bool{}
	for _, r := range s.libraryRoots() {
		r = filepath.Clean(r)
		if r == "" || r == "." || seen[r] {
			continue
		}
		seen[r] = true
		roots = append(roots, r)
	}
	var out []string
	for _, r := range roots {
		inner := false
		for _, o := range roots {
			if o != r && strings.HasPrefix(r, o+string(filepath.Separator)) {
				inner = true
				break
			}
		}
		if !inner {
			out = append(out, r)
		}
	}
	return out
}

// walkLibrary walks every library folder once, leaving out folders that
// hold no titles (hidden, system, app, code and extras folders), and calls
// visit for each video that could be a movie or episode (by name and size;
// the content check runs when the file is processed) and each subtitle.
func (s *MediaScanner) walkLibrary(visit func(path string, info os.FileInfo, isVideo, isSubtitle bool)) error {
	roots := s.libraryRoots()
	skip := s.GetSkipPatterns()
	var lastErr error
	for _, root := range s.libraryWalkRoots() {
		err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				if path == root {
					log.Printf("⚠️ Library folder not available: %s (%v)", root, err)
				}
				return nil
			}
			if info.IsDir() {
				if path != root && mediafiles.SkipFolder(roots, path) {
					return filepath.SkipDir
				}
				return nil
			}
			name := info.Name()
			for _, pattern := range skip {
				if matched, _ := filepath.Match(pattern, name); matched {
					return nil
				}
			}
			ext := strings.ToLower(filepath.Ext(name))
			if s.isVideoFileByExtension(ext) {
				if info.Size() > 100*1024*1024*1024 {
					return nil
				}
				if mediafiles.Reason(roots, path, info.Size(), nil) != "" {
					return nil
				}
				visit(path, info, true, false)
			} else if s.isSubtitleFileByExtension(ext) {
				visit(path, info, false, true)
			}
			return nil
		})
		if err != nil {
			lastErr = err
		}
	}
	return lastErr
}

// treeSnapshot walks the drives once for a Scan & Sync run; the searches
// for moved files then use it instead of walking the drives again for
// every missing entry.
func (s *MediaScanner) treeSnapshot() *treeIndex {
	s.known.mu.Lock()
	t := s.known.tree
	s.known.mu.Unlock()
	if t != nil {
		return t
	}
	t = &treeIndex{byName: map[string][]string{}}
	_ = s.walkLibrary(func(path string, info os.FileInfo, isVideo, _ bool) {
		if isVideo {
			t.paths = append(t.paths, path)
			name := filepath.Base(path)
			t.byName[name] = append(t.byName[name], path)
		}
	})
	s.known.mu.Lock()
	s.known.tree = t
	s.known.mu.Unlock()
	return t
}

func (s *MediaScanner) useTreeSnapshot() bool {
	s.known.mu.Lock()
	defer s.known.mu.Unlock()
	return s.known.tree != nil
}

// beginTreeScan / endScan bracket a run that searches for moved files.
func (s *MediaScanner) beginTreeScan() { _ = s.treeSnapshot() }

func (t *treeIndex) title(s *MediaScanner, path string) string {
	if t.titles == nil {
		t.titles = map[string]string{}
	}
	if v, ok := t.titles[path]; ok {
		return v
	}
	v := ""
	if md := s.extractMetadataWithCache(path); md != nil && md.Title != "" {
		v = s.normalizeTitleForComparison(md.Title)
	}
	t.titles[path] = v
	return v
}

// hasStoredTracks: the entry already has its audio tracks stored (every
// probed video has at least one).
func (s *MediaScanner) hasStoredTracks(mediaID uint) bool {
	if mediaID == 0 {
		return false
	}
	tracks, err := s.GetMediaService().GetAudioTracks(mediaID)
	return err == nil && len(tracks) > 0
}
