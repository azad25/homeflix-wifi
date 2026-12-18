package handlers

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"

	"homeflix-backend/internal/services"
)

// The Home feed is scored again when the library changes (a scan or an
// import adds titles), when someone plays something, and at least every
// homeFeedTTL so release and arrival ages stay current.
const (
	homeFeedTTL      = 10 * time.Minute
	homeRefreshEvery = 15 * time.Minute
	homeTrendBudget  = 3 * time.Second
)

// HomeFeed serves GET /api/home/feed and keeps it current.
type HomeFeed struct {
	taste   *services.TasteService
	tmdb    *services.TMDBService
	version func() string // the library fingerprint; "" when unknown
	// Adds another catalog; may be nil.
	extend func(*gin.Context, *services.HomeOptions)

	plays atomic.Uint64

	mu      sync.Mutex
	library string
	cache   map[string]homeFeedEntry
}

type homeFeedEntry struct {
	key string
	at  time.Time
	res *services.HomeFeedResult
}

// NewHomeFeed wires the feed. extend may be nil.
func NewHomeFeed(taste *services.TasteService, tmdb *services.TMDBService, version func() string, extend func(*gin.Context, *services.HomeOptions)) *HomeFeed {
	h := &HomeFeed{taste: taste, tmdb: tmdb, version: version, extend: extend, cache: map[string]homeFeedEntry{}}
	// A play changes what is finished or started.
	services.Playback.OnPublish(func(services.PlaybackEvent) { h.plays.Add(1) })
	return h
}

// trending returns TMDB's trending titles this week ("movie:<id>", "series:<id>").
func (h *HomeFeed) trending() map[string]bool {
	out := map[string]bool{}
	if h.tmdb == nil {
		return out
	}
	done := make(chan []services.ShelfItem, 1)
	go func() {
		var all []services.ShelfItem
		for page := 1; page <= 2; page++ {
			items, _, err := h.tmdb.Shelf("trending", page)
			if err != nil {
				break
			}
			all = append(all, items...)
		}
		done <- all
	}()
	select {
	case items := <-done:
		for _, it := range items {
			kind := "movie"
			if it.MediaType == "tv" {
				kind = "series"
			}
			out[fmt.Sprintf("%s:%d", kind, it.ID)] = true
		}
	case <-time.After(homeTrendBudget):
	}
	return out
}

// key is what the cached feed depends on besides time.
func (h *HomeFeed) key(c *gin.Context) string {
	v := ""
	if h.version != nil {
		v = h.version()
	}
	h.mu.Lock()
	if v != "" && v != h.library {
		if h.library != "" {
			h.taste.Invalidate() // new or changed titles: index them again
		}
		h.library = v
	}
	h.mu.Unlock()
	query := ""
	if c != nil {
		query = c.Request.URL.RawQuery
	}
	return fmt.Sprintf("%s|%d|%s", v, h.plays.Load(), query)
}

func (h *HomeFeed) build(c *gin.Context, user string, perRow int) (*services.HomeFeedResult, error) {
	opts := services.HomeOptions{PerRow: perRow, Trending: h.trending()}
	if h.extend != nil && c != nil {
		h.extend(c, &opts)
	}
	return h.taste.HomeFeed(user, opts)
}

func (h *HomeFeed) get(c *gin.Context, user string, perRow int) (*services.HomeFeedResult, error) {
	key := h.key(c)
	slot := fmt.Sprintf("%s:%d", user, perRow)
	h.mu.Lock()
	e, ok := h.cache[slot]
	h.mu.Unlock()
	if ok && e.key == key && time.Since(e.at) < homeFeedTTL {
		return e.res, nil
	}
	res, err := h.build(c, user, perRow)
	if err != nil {
		return nil, err
	}
	h.mu.Lock()
	h.cache[slot] = homeFeedEntry{key: key, at: time.Now(), res: res}
	h.mu.Unlock()
	return res, nil
}

// Get answers GET /api/home/feed?limit=20: the hero (about two
// films for every series) and the rows, from one score per title.
func (h *HomeFeed) Get() gin.HandlerFunc {
	return func(c *gin.Context) {
		perRow, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
		if perRow <= 0 || perRow > 40 {
			perRow = 20
		}
		res, err := h.get(c, tasteUserID(c), perRow)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		c.Header("Cache-Control", "private, no-store")
		c.JSON(http.StatusOK, res)
	}
}

// Run notices new titles between visits: when the library changes it drops
// the old scores, and on a timer it drops scores older than homeFeedTTL, so
// the next visit is scored fresh.
func (h *HomeFeed) Run(ctx context.Context) {
	t := time.NewTicker(homeRefreshEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		h.mu.Lock()
		before := h.library
		h.mu.Unlock()
		h.key(nil)
		h.mu.Lock()
		changed := h.library != before
		for slot, e := range h.cache {
			if changed || time.Since(e.at) >= homeFeedTTL {
				delete(h.cache, slot)
			}
		}
		h.mu.Unlock()
		if changed {
			log.Printf("🏠 Library changed; Home will be scored again")
		}
	}
}
