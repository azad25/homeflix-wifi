package external

import (
	"context"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/sync/singleflight"
	"gorm.io/gorm"
)

type MovieLookup func([]int) ([]int, error)

type service struct {
	pages, images, captions, misses memoryCache
	captionSlots                    chan struct{}
	hashes                          singleflight.Group
	local                           LocalLookup
	lookup                          MovieLookup
	enrich                          Enrich
	slots                           chan struct{}
	db                              *gorm.DB
	get                             fetchFunc
	mu                              sync.Mutex
	workers                         map[uint]context.CancelFunc
	// Set by RegisterTV. Virtual IDs need it to rule out local ID collisions.
	catalog *TVCatalog
	// Screensaver artwork verdicts by asset (see screensaver_art.go).
	artChecks sync.Map
	// The TV screen saver's ISP titles, kept for a while.
	saver screensaverCache
}

func Register(api *gin.RouterGroup, lookup MovieLookup, enrich Enrich, local ...LocalLookup) {
	register(api, lookup, fetch, enrich, local...)
}

func register(api *gin.RouterGroup, lookup MovieLookup, get fetchFunc, enrich Enrich, local ...LocalLookup) *service {
	dir, key, problem := settingsConfig()
	if problem != "" {
		log.Printf("ISP settings: %s", problem)
		unavailable(api, problem)
		return nil
	}
	if dir == "" {
		return nil
	}
	db, err := openCatalog(dir)
	if err != nil {
		log.Printf("External catalog disabled: %v", err)
		unavailable(api, "Cannot open the separate ISP catalog. Check storage space, directory permissions and backend.log.")
		return nil
	}
	if err := installPreset(db); err != nil {
		if pool, e := db.DB(); e == nil {
			pool.Close()
		}
		log.Printf("External catalog disabled: %v", err)
		unavailable(api, "Cannot open the separate ISP catalog. Check storage space, directory permissions and backend.log.")
		return nil
	}
	s := &service{captionSlots: make(chan struct{}, 3), db: db, get: get, lookup: lookup, enrich: enrich, slots: make(chan struct{}, 2)}
	if len(local) > 0 {
		s.local = local[0]
	}
	s.libraryRoutes(api)
	g := api.Group("/admin/external", guard(key))
	g.POST("/test", s.connect(false))
	g.POST("", s.connect(true))
	g.GET("", func(c *gin.Context) {
		sources := []Source{}
		if s.db.Order("id").Find(&sources).Error != nil {
			failed(c)
			return
		}
		c.JSON(200, sources)
	})
	g.PATCH("/:id", s.change)
	g.PUT("/:id", s.change)
	g.GET("/:id/browse", s.browse)
	g.POST("/:id/discover", s.discover)
	g.GET("/:id/index", s.indexRoute)
	g.POST("/:id/index", s.indexRoute)
	g.DELETE("/:id/index", s.indexRoute)
	var enabled Source
	if db.Where("address=? AND enabled=?", dhakaOrigin, true).First(&enabled).Error == nil {
		s.mu.Lock()
		if err := s.startIndex(enabled, false); err != nil {
			log.Printf("External scan startup failed: %v", err)
		}
		s.mu.Unlock()
	}
	if get != nil && len(local) > 0 {
		go s.scheduledScans()
	}
	g.POST("/:id/items/:item/probe", s.probe)
	g.GET("/:id/items/:item/art/:asset", s.art)
	g.POST("/:id/items/:item/metadata", s.refresh)
	g.DELETE("/:id", s.change)
	g.POST("/:id/review", s.batch)
	g.POST("/:id/import", s.batch)
	g.GET("/:id/items", s.items)
	g.GET("/:id/items/:item/stream", s.stream)
	g.POST("/:id/items/:item/stream", s.session(key))
	g.DELETE("/:id/items/:item/stream", s.session(key))
	g.GET("/:id/items/:item/subtitles", s.subtitles)
	return s
}

func failed(c *gin.Context)          { c.JSON(500, gin.H{"error": "external catalog operation failed"}) }
func bad(c *gin.Context, msg string) { c.JSON(400, gin.H{"error": msg}) }
func (s *service) connect(save bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		var src Source
		if c.ShouldBindJSON(&src) != nil {
			bad(c, "invalid source")
			return
		}
		src.ID = 0
		src.Visibility = Visibility{}
		src.Offline = false
		src.HealthAt = 0
		src.LastImport = nil
		src.LastAdded = 0
		src.LastSkipped = 0
		src.Preference = "tmdb"
		src.Enabled = true
		src.Name = strings.TrimSpace(src.Name)
		src.Address = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(src.Address)), "/")
		if src.Name == "" || len(src.Name) > 100 {
			bad(c, "enter a server name")
			return
		}
		if err := src.Origin.validate(); err != nil {
			bad(c, err.Error())
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 12*time.Second)
		defer cancel()
		res, err := s.get(ctx, src.Origin, "HEAD", "/", "")
		if err != nil {
			c.JSON(502, gin.H{"error": err.Error()})
			return
		}
		res.Body.Close()
		now := time.Now().UTC()
		src.Connected = &now
		if save {
			s.mu.Lock()
			defer s.mu.Unlock()
		}
		if save && s.db.Create(&src).Error != nil {
			c.JSON(409, gin.H{"error": "could not save server. Check for an existing address"})
			return
		}
		if save && s.startIndex(src, true) != nil {
			failed(c)
			return
		}
		c.JSON(200, src)
	}
}
func (s *service) source(c *gin.Context, active bool) (Source, bool) {
	var src Source
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 || s.db.First(&src, id).Error != nil {
		c.AbortWithStatus(404)
		return src, false
	}
	if active && !src.Enabled {
		c.AbortWithStatus(409)
		return src, false
	}
	return src, true
}
func (s *service) change(c *gin.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	src, ok := s.source(c, false)
	if !ok {
		return
	}
	var err error
	if c.Request.Method == "DELETE" {
		if s.stopIndex(src.ID) != nil {
			failed(c)
			return
		}
		err = s.db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Where("source_id=?", src.ID).Delete(&activity{}).Error; err != nil {
				return err
			}
			if err := tx.Where("source_id=?", src.ID).Delete(&providerIndex{}).Error; err != nil {
				return err
			}
			if err := tx.Where("source_id = ?", src.ID).Delete(&Metadata{}).Error; err != nil {
				return err
			}
			if err := tx.Where("source_id = ?", src.ID).Delete(&Item{}).Error; err != nil {
				return err
			}
			return tx.Delete(&src).Error
		})
	} else {
		var body struct {
			Visibility *Visibility `json:"visibility"`
			Enabled    *bool       `json:"enabled"`
			Preference string      `json:"preference"`
		}
		if c.ShouldBindJSON(&body) != nil {
			bad(c, "invalid settings")
			return
		}
		if body.Visibility != nil {
			v := *body.Visibility
			if src.Preference == "isp_only" {
				v.Enrich = false
			}
			if src.Address != dhakaOrigin {
				v.Daily = false
			}
			err = s.db.Model(&src).Updates(map[string]any{"enrich": v.Enrich, "published": v.Published, "home": v.Home, "search": v.Search, "recommendations": v.Recommendations, "tv": v.TV, "prefer_local": v.PreferLocal, "daily": v.Daily}).Error
		} else if body.Preference == "isp" || body.Preference == "tmdb" || body.Preference == "isp_only" {
			fields := map[string]any{"preference": body.Preference}
			if body.Preference == "isp_only" {
				fields["enrich"] = false
			}
			err = s.db.Model(&src).Updates(fields).Error
		} else if body.Enabled == nil {
			bad(c, "expected enabled flag")
			return
		} else {
			if *body.Enabled && !src.Enabled {
				ctx, cancel := context.WithTimeout(c.Request.Context(), 12*time.Second)
				defer cancel()
				res, e := s.get(ctx, src.Origin, "HEAD", "/", "")
				if e != nil {
					c.JSON(502, gin.H{"error": e.Error()})
					return
				}
				res.Body.Close()
				err = s.db.Model(&src).Updates(map[string]any{"enabled": true, "offline": false, "failures": 0, "connected": time.Now().UTC()}).Error
			} else {
				err = s.db.Model(&src).Update("enabled", *body.Enabled).Error
			}
			if err == nil {
				src.Enabled = *body.Enabled
				if src.Enabled {
					err = s.startIndex(src, true)
				} else {
					err = s.stopIndex(src.ID)
				}
			}
		}
	}
	if err != nil {
		failed(c)
		return
	}
	c.Status(204)
}
func (s *service) items(c *gin.Context) {
	src, ok := s.source(c, false)
	if !ok {
		return
	}
	items := []Item{}
	if s.db.Where("source_id = ?", src.ID).Order("id desc").Limit(500).Find(&items).Error != nil {
		failed(c)
		return
	}
	c.JSON(200, items)
}
func (s *service) batch(c *gin.Context) {
	src, ok := s.source(c, true)
	if !ok {
		return
	}
	var b Batch
	if c.ShouldBindJSON(&b) != nil {
		bad(c, "invalid import request")
		return
	}
	entries, err := s.read(c.Request.Context(), src.Origin, b)
	if err != nil {
		bad(c, err.Error())
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	src, ok = s.source(c, true)
	if !ok {
		return
	}
	r, err := s.review(src, entries)
	if err != nil {
		bad(c, "review failed. Check the entry count, titles, paths and episode numbers")
		return
	}
	if strings.HasSuffix(c.FullPath(), "/import") {
		if r.Digest != b.Approval {
			c.JSON(409, gin.H{"error": "catalog changed or approval missing. Review again"})
			return
		}
		items := make([]Item, 0, len(r.New))
		for _, e := range r.New {
			items = append(items, Item{SourceID: src.ID, Entry: e})
		}
		if s.db.Transaction(func(tx *gorm.DB) error {
			if len(items) > 0 {
				if err := tx.CreateInBatches(items, 50).Error; err != nil {
					return err
				}
			}
			return tx.Model(&src).Updates(map[string]any{"last_import": time.Now().UTC(), "last_added": len(items), "last_skipped": r.Skipped}).Error
		}) != nil {
			failed(c)
			return
		}
	}
	c.JSON(200, r)
}
