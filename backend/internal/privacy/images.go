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
	imgFlight  sync.Map // path -> *sync.Mutex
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

// TMDBImage returns a cached copy of a TMDB picture, fetching it through the
// guard (proxy, DNS-over-HTTPS) the first time. p is "/w500/abc.jpg".
func TMDBImage(ctx context.Context, p string) (string, string, error) {
	if !ValidTMDBImagePath(p) {
		return "", "", errNotImage
	}
	file := cacheName(p)
	ctype := contentType(p)
	if _, err := os.Stat(file); err == nil {
		now := time.Now()
		_ = os.Chtimes(file, now, now) // keep recently used pictures when pruning
		return file, ctype, nil
	}
	mu, _ := imgFlight.LoadOrStore(p, &sync.Mutex{})
	m := mu.(*sync.Mutex)
	m.Lock()
	defer m.Unlock()
	if _, err := os.Stat(file); err == nil {
		return file, ctype, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, tmdbImageOrigin+p, nil)
	if err != nil {
		return "", "", err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", "", errors.New("TMDB returned " + res.Status)
	}
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "image/") {
		return "", "", errNotImage
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return "", "", err
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), ".part-*")
	if err != nil {
		return "", "", err
	}
	n, err := io.Copy(tmp, io.LimitReader(res.Body, imageMaxBytes+1))
	cerr := tmp.Close()
	if err == nil {
		err = cerr
	}
	if err == nil && (n == 0 || n > imageMaxBytes) {
		err = errNotImage
	}
	if err != nil {
		os.Remove(tmp.Name())
		return "", "", err
	}
	if err := os.Rename(tmp.Name(), file); err != nil {
		os.Remove(tmp.Name())
		return "", "", err
	}
	if imgWrites.Add(1)%500 == 0 {
		go pruneImageCache()
	}
	return file, ctype, nil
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
