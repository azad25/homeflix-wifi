package api

import (
	"context"
	"database/sql"
	"fmt"
	"hash/fnv"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"homeflix-backend/internal/services"
)

// libraryVersion is a short fingerprint of what the TV app browses: it
// changes when a title is added, removed or updated (new artwork, a TMDB
// match). TVs ask GET /api/library/version while idle and rebuild their rows
// only when it changed, so an idle TV costs one tiny request, not a feed.
//
// The answer is cached for a few seconds so many TVs asking at once cost one
// pair of COUNT/MAX queries.
type libraryVersion struct {
	db *gorm.DB
	// Optional extra part (e.g. another catalog); "" when it has nothing.
	extra func() string

	mu  sync.Mutex
	at  time.Time
	val string
}

const libraryVersionTTL = 10 * time.Second

func newLibraryVersion(db *gorm.DB, extra func() string) *libraryVersion {
	return &libraryVersion{db: db, extra: extra}
}

// Get returns the current fingerprint, or "" when the library can't be read.
func (l *libraryVersion) Get() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.val != "" && time.Since(l.at) < libraryVersionTTL {
		return l.val
	}
	v, err := l.compute()
	if err != nil {
		log.Printf("library version: %v", err)
		return l.val // last good value, or "" before the first one
	}
	l.val, l.at = v, time.Now()
	return v
}

func (l *libraryVersion) compute() (string, error) {
	h := fnv.New64a()
	for _, table := range []string{"media", "series"} {
		var n int64
		var last sql.NullString
		row := l.db.Raw("SELECT COUNT(*), MAX(updated_at) FROM " + table + " WHERE deleted_at IS NULL").Row()
		if err := row.Scan(&n, &last); err != nil {
			return "", fmt.Errorf("%s: %w", table, err)
		}
		fmt.Fprintf(h, "%s:%d:%s;", table, n, last.String)
	}
	if l.extra != nil {
		fmt.Fprintf(h, "x:%s;", l.extra())
	}
	return fmt.Sprintf("%016x", h.Sum64()), nil
}

// GetLibraryVersion answers {"version": "..."}. Older TV apps never call it.
func GetLibraryVersion(l *libraryVersion) gin.HandlerFunc {
	return func(c *gin.Context) {
		v := l.Get()
		c.Header("Cache-Control", "no-store")
		if v == "" {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "library unavailable"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"version": v})
	}
}

// Library push tuning: how often the server looks, and the longest it holds
// back a change while the library keeps changing (a long scan).
const (
	libraryWatchEvery = 30 * time.Second
	libraryMaxHold    = 3 * time.Minute
)

// libraryPush decides when a changed fingerprint is worth a message: once it
// stops moving (one quiet check), so a scan sends one message, not hundreds,
// but never later than libraryMaxHold after the first change.
type libraryPush struct {
	sent, seen string
	since      time.Time
}

// next takes the latest fingerprint and says whether to tell the TVs now.
func (p *libraryPush) next(v string, now time.Time) bool {
	switch {
	case v == "":
		return false
	case p.sent == "": // first look: TVs refresh on connect anyway
		p.sent, p.seen = v, v
		return false
	case v == p.sent:
		p.seen, p.since = v, time.Time{}
		return false
	}
	if v != p.seen { // still changing
		if p.since.IsZero() {
			p.since = now
		}
		p.seen = v
		if now.Sub(p.since) < libraryMaxHold {
			return false
		}
	}
	p.sent, p.seen, p.since = v, v, time.Time{}
	return true
}

// watchLibrary tells connected TVs over the cast socket when the library
// changed: {"type":"library_changed","version":"..."}. It doesn't touch the
// database while no TV is connected. TV apps that don't know the message
// ignore it.
func watchLibrary(ctx context.Context, l *libraryVersion, hub *services.CastHub) {
	t := time.NewTicker(libraryWatchEvery)
	defer t.Stop()
	var push libraryPush
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if hub.OnlineCount() == 0 {
			continue
		}
		v := l.Get()
		if push.next(v, time.Now()) {
			n := hub.Broadcast(map[string]interface{}{"type": "library_changed", "version": v})
			log.Printf("📚 Library changed; told %d TV(s)", n)
		}
	}
}
