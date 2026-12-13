package external

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"homeflix-backend/internal/utils"
)

const exactBase = 1000001

var exactLanguages = [...]string{"en", "bn"}
var exactNames = [...]string{"English", "Bangla"}
var errNoMatch = errors.New("no exact subtitle")
var errCaptionBusy = errors.New("subtitle service busy")

func (s *service) hasExact() bool { return s.catalog != nil && s.catalog.ExactSubtitle != nil }

// Request only the first and last 64 KiB. A server ignoring Range is rejected
// before its body is read. Check both the representation size and validators.
func (s *service) remoteHash(ctx context.Context, src Source, item Item) (string, error) {
	const chunk = 65536
	var size int64
	var validator string
	var parts [2][]byte
	for i := range parts {
		start := int64(0)
		if i == 1 {
			start = size - chunk
		}
		r := fmt.Sprintf("bytes=%d-%d", start, start+chunk-1)
		res, err := s.get(ctx, src.Origin, http.MethodGet, item.Path, r)
		if err != nil {
			return "", err
		}
		cr := res.Header.Get("Content-Range")
		_, video := videoType(res.Header.Get("Content-Type"), item.Path)
		if !video || res.StatusCode != 206 || rangeLength(r, cr) != chunk || (res.ContentLength >= 0 && res.ContentLength != chunk) {
			res.Body.Close()
			return "", errors.New("invalid media range")
		}
		n, _ := strconv.ParseInt(returnedRange.FindStringSubmatch(cr)[3], 10, 64)
		tag := res.Header.Get("ETag") + "|" + res.Header.Get("Last-Modified")
		if n < 2*chunk || i == 1 && (n != size || tag != validator) {
			res.Body.Close()
			return "", errors.New("inconsistent media ranges")
		}
		size, validator = n, tag
		parts[i], err = io.ReadAll(io.LimitReader(res.Body, chunk+1))
		res.Body.Close()
		if err != nil || len(parts[i]) != chunk {
			return "", errors.New("incomplete media range")
		}
	}
	return utils.MovieHashAt(func(buf []byte, offset int64) (int, error) {
		if offset == 0 {
			return copy(buf, parts[0]), nil
		}
		return copy(buf, parts[1]), nil
	}, size)
}

func (s *service) serveExact(c *gin.Context, src Source, item Item, lang string) {
	if !s.hasExact() || !src.Enabled || !src.Visibility.Published || src.Offline || (lang != "en" && lang != "bn") {
		c.Status(404)
		return
	}
	if c.Request.Method != http.MethodGet || c.GetHeader("Sec-Fetch-Site") == "cross-site" {
		c.Status(403)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 35*time.Second)
	defer cancel()
	// Only in-flight requests share a hash calculation. Revalidate the file
	// before serving cached cues, including when an ISP reuses an existing URL.
	key := fmt.Sprintf("%d:%d:%s:%s", src.ID, item.ID, src.Origin.Address, item.Path)
	ch := s.hashes.DoChan(key, func() (any, error) {
		select {
		case s.captionSlots <- struct{}{}:
			defer func() { <-s.captionSlots }()
		default:
			return "", errCaptionBusy
		}
		work, done := context.WithTimeout(context.Background(), 12*time.Second)
		defer done()
		return s.remoteHash(work, src, item)
	})
	var hash string
	select {
	case <-ctx.Done():
		c.Status(504)
		return
	case result := <-ch:
		if result.Err != nil {
			if errors.Is(result.Err, errCaptionBusy) {
				c.Status(429)
			} else {
				c.Status(502)
			}
			return
		}
		hash = result.Val.(string)
	}
	k := hash + "/" + lang
	data, err := s.captions.load(ctx, k, 24*time.Hour, 32<<20, func() ([]byte, error) {
		if s.misses.get(k) != nil {
			return nil, errNoMatch
		}
		select {
		case s.captionSlots <- struct{}{}:
			defer func() { <-s.captionSlots }()
		default:
			return nil, errCaptionBusy
		}
		work, done := context.WithTimeout(context.Background(), 20*time.Second)
		defer done()
		raw, err := s.catalog.ExactSubtitle(work, hash, lang)
		if err != nil {
			return nil, err
		}
		if len(raw) == 0 {
			_, _ = s.misses.load(work, k, 15*time.Minute, 512, func() ([]byte, error) { return []byte{1}, nil })
			return nil, errNoMatch
		}
		if len(raw) > 2<<20 {
			return nil, errors.New("subtitle too large")
		}
		vtt := webVTT(raw)
		if vtt == "" {
			return nil, errors.New("invalid subtitle")
		}
		return []byte(vtt), nil
	})
	switch {
	case errors.Is(err, errNoMatch):
		c.Status(404)
	case errors.Is(err, errCaptionBusy):
		c.Status(429)
	case err != nil:
		c.Status(502)
	default:
		c.Header("Cache-Control", "private, no-store")
		c.Header("X-Content-Type-Options", "nosniff")
		c.Data(200, "text/vtt; charset=utf-8", data)
	}
}
