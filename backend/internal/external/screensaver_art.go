package external

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"
)

// The screen saver fills a TV with a title's backdrop and shows its poster,
// so an ISP title only gets a slide when both are proper artwork:
//
//   - Both must be present after TMDB matching (a poster and a backdrop or
//     banner), not just "some artwork".
//   - TMDB images (matched or manually loaded details) are accepted as they
//     are: their file names are checked when they are saved and TMDB serves
//     posters at 2:3 and backdrops at 16:9.
//   - A provider's own poster or banner is rejected when its file name looks
//     like a stand-in (no-image, noposter, no-banner and the like,
//     placeholder, default, not-found, coming-soon, spacer, transparent, 1x1,
//     404, as whole words) or is a GIF or SVG.
//   - Otherwise it is loaded through the same cache that serves it to the TV
//     and its size is read from the image header. It must load as a JPEG, PNG
//     or WebP. A poster must be at least 200x300 and portrait (height 1.3 to
//     1.7 times its width). A banner must be at least 960 wide and landscape
//     (width 1.5 to 2.5 times its height).
//
// Verdicts are kept for 12 hours (30 minutes for an image that failed to
// load), so a screen saver request usually reads no image at all.
const (
	tmdbImages         = "https://image.tmdb.org/t/p/"
	artCheckTTL        = 12 * time.Hour
	artFailureTTL      = 30 * time.Minute
	artCheckBudget     = 3 * time.Second
	artCheckWorkers    = 6
	minPosterWidth     = 200
	minPosterHeight    = 300
	minPosterAspect    = 1.3 // height / width
	maxPosterAspect    = 1.7
	minBackdropWidth   = 960
	minBackdropAspect  = 1.5 // width / height
	maxBackdropAspect  = 2.5
	screensaverArtPool = 2 // anchors read per slide kept, to make up for rejects
)

var placeholderArt = regexp.MustCompile(`(?i)(^|[^a-z0-9])(no[-_ ]?(image|img|poster|banner|backdrop|cover|photo|picture|pic|art|artwork|thumb|thumbnail)|place[-_ ]?holder|default|not[-_ ]?found|coming[-_ ]?soon|spacer|transparent|1x1|404)([^a-z0-9]|$)`)

// placeholderPath reports a provider artwork path whose file name looks like
// a stand-in rather than the title's own image.
func placeholderPath(p string) bool {
	p = strings.TrimSpace(p)
	if p == "" || p == "/" {
		return true
	}
	name, query, _ := strings.Cut(p, "?")
	name = path.Base(name)
	switch strings.ToLower(path.Ext(name)) {
	case ".gif", ".svg":
		return true
	}
	return placeholderArt.MatchString(name) || placeholderArt.MatchString(query)
}

// properSize applies the size and shape rule to a decoded image header.
func properSize(w, h int, poster bool) bool {
	if w <= 0 || h <= 0 {
		return false
	}
	if poster {
		r := float64(h) / float64(w)
		return w >= minPosterWidth && h >= minPosterHeight && r >= minPosterAspect && r <= maxPosterAspect
	}
	r := float64(w) / float64(h)
	return w >= minBackdropWidth && r >= minBackdropAspect && r <= maxBackdropAspect
}

// imageSize reads the dimensions from a JPEG, PNG or WebP header.
func imageSize(data []byte) (int, int, bool) {
	if len(data) >= 30 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
		switch string(data[12:16]) {
		case "VP8X":
			w := 1 + (int(data[24]) | int(data[25])<<8 | int(data[26])<<16)
			h := 1 + (int(data[27]) | int(data[28])<<8 | int(data[29])<<16)
			return w, h, true
		case "VP8 ":
			if data[23] != 0x9d || data[24] != 0x01 || data[25] != 0x2a {
				return 0, 0, false
			}
			w := int(binary.LittleEndian.Uint16(data[26:28]) & 0x3fff)
			h := int(binary.LittleEndian.Uint16(data[28:30]) & 0x3fff)
			return w, h, true
		case "VP8L":
			if data[20] != 0x2f {
				return 0, 0, false
			}
			bits := binary.LittleEndian.Uint32(data[21:25])
			return int(bits&0x3fff) + 1, int(bits>>14&0x3fff) + 1, true
		}
		return 0, 0, false
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0, false
	}
	return cfg.Width, cfg.Height, true
}

type artVerdict struct {
	ok    bool
	until time.Time
}

type artAsset struct {
	src    Source
	path   string
	poster bool
}

func (a artAsset) key() string {
	kind := "banner"
	if a.poster {
		kind = "poster"
	}
	return kind + "|" + artCacheKey(a.src, a.path)
}

func artCacheKey(src Source, path string) string {
	return fmt.Sprintf("%d:%s:%s:%s", src.ID, src.Address, src.IP, path)
}

// checkArt returns the verdict for each asset, loading the ones without a
// fresh verdict in parallel within the time budget. An asset still loading
// when the budget runs out is rejected this time and checked again next time
// (its image keeps loading into the cache).
func (s *service) checkArt(ctx context.Context, assets map[string]artAsset) map[string]bool {
	out := make(map[string]bool, len(assets))
	now := time.Now()
	var todo []string
	for key := range assets {
		if v, ok := s.artChecks.Load(key); ok && now.Before(v.(artVerdict).until) {
			out[key] = v.(artVerdict).ok
			continue
		}
		todo = append(todo, key)
	}
	if len(todo) == 0 || s.get == nil {
		return out
	}
	ctx, cancel := context.WithTimeout(ctx, artCheckBudget)
	defer cancel()
	var mu sync.Mutex
	var wg sync.WaitGroup
	jobs := make(chan string)
	for range min(artCheckWorkers, len(todo)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for key := range jobs {
				a := assets[key]
				data, err := s.artBytes(ctx, a.src, a.path)
				if err != nil && ctx.Err() != nil {
					continue
				}
				v := artVerdict{until: time.Now().Add(artFailureTTL)}
				if err == nil {
					if w, h, ok := imageSize(data); ok {
						v = artVerdict{ok: properSize(w, h, a.poster), until: time.Now().Add(artCheckTTL)}
					}
				}
				s.artChecks.Store(key, v)
				mu.Lock()
				out[key] = v.ok
				mu.Unlock()
			}
		}()
	}
	for _, key := range todo {
		jobs <- key
	}
	close(jobs)
	wg.Wait()
	return out
}

// properArt reports, for each presented row, whether its poster and backdrop
// are proper artwork for the screen saver (see the rule above). complete is
// false when some checks ran out of time (those titles are left out).
func (s *service) properArt(ctx context.Context, rows []Item, views []viewerItem) (_ []bool, complete bool) {
	art, complete := s.artFor(ctx, rows, views)
	keep := make([]bool, len(art))
	for i, a := range art {
		keep[i] = a[0] && a[1]
	}
	return keep, complete
}

// artFor reports, for each presented row, whether its poster ([0]) and its
// backdrop ([1]) are proper artwork by the rule above.
func (s *service) artFor(ctx context.Context, rows []Item, views []viewerItem) (_ [][2]bool, complete bool) {
	art := make([][2]bool, len(views))
	if len(rows) != len(views) {
		return art, true
	}
	var list []Source
	s.db.WithContext(ctx).Where("id IN ?", sourceIDs(rows)).Find(&list)
	sources := map[uint]Source{}
	for _, src := range list {
		sources[src.ID] = src
	}
	need := map[string]artAsset{}
	checks := make([][2]string, len(views))
	for i, v := range views {
		row := rows[i]
		for n, a := range []struct {
			url, path, asset string
			poster           bool
		}{{v.Poster, row.PosterPath, "poster", true}, {v.Banner, row.BannerPath, "banner", false}} {
			switch {
			case strings.HasPrefix(a.url, tmdbImages) && len(a.url) > len(tmdbImages):
				// TMDB artwork, checked when its details were saved.
				art[i][n] = true
			case a.url != "" && strings.HasSuffix(a.url, "/art/"+a.asset) && !placeholderPath(a.path):
				src, ok := sources[row.SourceID]
				if !ok {
					continue
				}
				asset := artAsset{src, a.path, a.poster}
				need[asset.key()] = asset
				checks[i][n] = asset.key()
			}
		}
	}
	verdicts := s.checkArt(ctx, need)
	for i := range views {
		for n, key := range checks[i] {
			if key != "" {
				art[i][n] = verdicts[key]
			}
		}
	}
	return art, len(verdicts) == len(need)
}

// IsTMDBImage reports an absolute TMDB image URL (accepted as proper art).
// It needs a size and a file ("w500/abc.jpg"): a URL built from an empty
// TMDB path ("…/t/p/w500") is no image.
func IsTMDBImage(url string) bool {
	if !strings.HasPrefix(url, tmdbImages) {
		return false
	}
	rest := url[len(tmdbImages):]
	slash := strings.Index(rest, "/")
	return slash > 0 && len(rest) > slash+1 && !placeholderPath(rest)
}

type fileVerdict struct {
	size, mod int64
	ok        bool
}

var fileArt sync.Map

// ArtFileOK applies the screen saver's artwork rule to an image file on this
// server: not a stand-in by name, a JPEG, PNG or WebP, and the poster or
// backdrop size and shape. Only the header is read; the verdict is kept until
// the file changes.
func ArtFileOK(name string, poster bool) bool {
	if name == "" || placeholderPath(name) {
		return false
	}
	info, err := os.Stat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return false
	}
	key := name + "|" + map[bool]string{true: "poster", false: "banner"}[poster]
	if v, ok := fileArt.Load(key); ok {
		if f := v.(fileVerdict); f.size == info.Size() && f.mod == info.ModTime().UnixNano() {
			return f.ok
		}
	}
	ok := false
	if f, err := os.Open(name); err == nil {
		r := bufio.NewReaderSize(f, 64<<10)
		head, _ := r.Peek(30)
		if len(head) >= 12 && string(head[:4]) == "RIFF" && string(head[8:12]) == "WEBP" {
			if w, h, decoded := imageSize(head); decoded {
				ok = properSize(w, h, poster)
			}
		} else if cfg, _, err := image.DecodeConfig(r); err == nil {
			ok = properSize(cfg.Width, cfg.Height, poster)
		}
		f.Close()
	}
	fileArt.Store(key, fileVerdict{info.Size(), info.ModTime().UnixNano(), ok})
	return ok
}
