package privacy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// TMDB pictures are fetched by the server once and then served from a disk
// cache, so a browser asks HomeFlix for /api/img/tmdb/w500/abc.jpg instead of
// asking image.tmdb.org: TMDB's image servers then never see the viewers'
// addresses or which titles they open.

var tmdbImagePath = regexp.MustCompile(`^/(w[0-9]{2,4}|h[0-9]{2,4}|original)/[A-Za-z0-9_-]{4,64}\.(jpg|jpeg|png|webp|svg)$`)

// ValidTMDBImagePath reports whether p is a TMDB size + file path.
func ValidTMDBImagePath(p string) bool { return tmdbImagePath.MatchString(p) }

const (
	imageCacheMax   = int64(2 << 30) // 2 GB, then the oldest pictures go
	imageMaxBytes   = 15 << 20
	tmdbImageOrigin = "https://image.tmdb.org/t/p"
)

var (
	imgDirOnce sync.Once
	imgDir     string
	imgWrites  atomic.Int64
	pruneMu    sync.Mutex
)

func imageCacheDir() string {
	imgDirOnce.Do(func() {
		if d := strings.TrimSpace(os.Getenv("HOMEFLIX_IMAGE_CACHE_DIR")); d != "" {
			imgDir = d
		} else if d, err := os.UserCacheDir(); err == nil {
			imgDir = filepath.Join(d, "homeflix", "tmdb-images")
		} else {
			imgDir = filepath.Join(os.TempDir(), "homeflix-tmdb-images")
		}
		_ = os.MkdirAll(imgDir, 0o755)
	})
	return imgDir
}

func cacheName(p string) string {
	sum := sha256.Sum256([]byte(p))
	h := hex.EncodeToString(sum[:])
	return filepath.Join(imageCacheDir(), h[:2], h+filepath.Ext(p))
}

var errNotImage = errors.New("not an image")

// Test hooks: where pictures come from and which client fetches them.
var (
	tmdbImageBase = tmdbImageOrigin
	imageClient   = http.DefaultClient // goes through the guard (proxy, DNS-over-HTTPS)
)

var (
	imageHeaderTimeout = 8 * time.Second  // TMDB must start answering by then, or the browser is sent to TMDB
	imageTotalTimeout  = 60 * time.Second // a whole picture, even a large backdrop
	imageWaitTimeout   = 10 * time.Second // a second request for a picture already being fetched
)

type flight struct{ done chan struct{} }

var flights sync.Map // path -> *flight

// ServeTMDBImage writes a TMDB picture to w. A cached copy is served straight
// from disk. Otherwise the picture is fetched once and streamed to the browser
// while it is saved, so the first view is about as fast as loading it from
// TMDB directly. It returns false, having written nothing, when the picture
// can't be had quickly; the caller then sends the browser to TMDB instead.
func ServeTMDBImage(w http.ResponseWriter, r *http.Request, p string, headers func(ctype string)) bool {
	if !ValidTMDBImagePath(p) {
		return false
	}
	file := cacheName(p)
	ctype := contentType(p)
	if serveCached(w, r, file, ctype, headers) {
		return true
	}
	f := &flight{done: make(chan struct{})}
	if other, busy := flights.LoadOrStore(p, f); busy {
		// Someone else is fetching it: wait for them, then serve the copy.
		select {
		case <-other.(*flight).done:
		case <-time.After(imageWaitTimeout):
			return false
		case <-r.Context().Done():
			return false
		}
		return serveCached(w, r, file, ctype, headers)
	}
	defer func() {
		flights.Delete(p)
		close(f.done)
	}()
	if serveCached(w, r, file, ctype, headers) { // finished just before we started
		return true
	}

	// The download keeps going if the browser leaves, so the cache still fills.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	headerTimer := time.AfterFunc(imageHeaderTimeout, cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, tmdbImageBase+p, nil)
	if err != nil {
		return false
	}
	res, err := imageClient.Do(req)
	headerTimer.Stop()
	if err != nil {
		return false
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || !strings.HasPrefix(res.Header.Get("Content-Type"), "image/") {
		return false
	}
	if res.ContentLength > imageMaxBytes {
		return false
	}
	time.AfterFunc(imageTotalTimeout, cancel)

	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return false
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), ".part-*")
	if err != nil {
		return false
	}
	headers(ctype)
	if res.ContentLength > 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(res.ContentLength, 10))
	}
	w.WriteHeader(http.StatusOK)
	bw := &bestEffort{w: w}
	n, err := io.Copy(io.MultiWriter(tmp, bw), io.LimitReader(res.Body, imageMaxBytes+1))
	cerr := tmp.Close()
	if err == nil {
		err = cerr
	}
	if err == nil && (n == 0 || n > imageMaxBytes || (res.ContentLength > 0 && n != res.ContentLength)) {
		err = errNotImage
	}
	if err != nil || os.Rename(tmp.Name(), file) != nil {
		os.Remove(tmp.Name())
		return true // the response has started; nothing else can be sent
	}
	if imgWrites.Add(1)%500 == 0 {
		go pruneImageCache()
	}
	return true
}

func serveCached(w http.ResponseWriter, r *http.Request, file, ctype string, headers func(string)) bool {
	fh, err := os.Open(file)
	if err != nil {
		return false
	}
	defer fh.Close()
	info, err := fh.Stat()
	if err != nil || info.Size() == 0 {
		return false
	}
	now := time.Now()
	_ = os.Chtimes(file, now, now) // keep recently used pictures when pruning
	headers(ctype)
	http.ServeContent(w, r, "", info.ModTime(), fh)
	return true
}

// bestEffort passes writes to the browser until it goes away, then drops
// them, so the copy on disk still completes.
type bestEffort struct {
	w      io.Writer
	failed bool
}

func (b *bestEffort) Write(p []byte) (int, error) {
	if !b.failed {
		if _, err := b.w.Write(p); err != nil {
			b.failed = true
		}
	}
	return len(p), nil
}

func contentType(p string) string {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".svg":
		return "image/svg+xml"
	}
	return "image/jpeg"
}

// pruneImageCache removes the least recently used pictures once the cache
// passes 2 GB, down to 80% of that.
func pruneImageCache() {
	if !pruneMu.TryLock() {
		return
	}
	defer pruneMu.Unlock()
	type item struct {
		path string
		size int64
		at   time.Time
	}
	var items []item
	var total int64
	_ = filepath.WalkDir(imageCacheDir(), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			items = append(items, item{path, info.Size(), info.ModTime()})
			total += info.Size()
		}
		return nil
	})
	if total <= imageCacheMax {
		return
	}
	sort.Slice(items, func(i, j int) bool { return items[i].at.Before(items[j].at) })
	for _, it := range items {
		if total <= imageCacheMax*8/10 {
			break
		}
		if os.Remove(it.path) == nil {
			total -= it.size
		}
	}
}

// ImageCacheSize is the cache's size on disk, for Settings.
func ImageCacheSize() (files int, bytes int64) {
	_ = filepath.WalkDir(imageCacheDir(), func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, err := d.Info(); err == nil {
				files++
				bytes += info.Size()
			}
		}
		return nil
	})
	return
}
