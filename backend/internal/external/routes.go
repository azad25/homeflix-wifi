package external

import (
	"context"
	"crypto/subtle"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"
	"gorm.io/gorm"
)

type MovieLookup func([]int) ([]int, error)

type service struct {
	lookup  MovieLookup
	enrich  Enrich
	slots   chan struct{}
	db      *gorm.DB
	get     fetchFunc
	mu      sync.Mutex
	workers map[uint]context.CancelFunc
}

func Register(api *gin.RouterGroup, lookup MovieLookup, enrich Enrich) {
	register(api, lookup, fetch, enrich)
}

func register(api *gin.RouterGroup, lookup MovieLookup, get fetchFunc, enrich Enrich) {
	token, haveToken := os.LookupEnv("HOMEFLIX_EXTERNAL_ADMIN_TOKEN")
	dir, haveDir := os.LookupEnv("HOMEFLIX_EXTERNAL_DIR")
	// Never combine credentials from different installations. An explicit
	// environment setting (even empty) overrides the opt-in build file.
	if !haveToken && !haveDir {
		const file = ".env.isp.local"
		st, err := os.Lstat(file)
		if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 {
			return
		}
		cfg, err := godotenv.Read(file)
		if err != nil {
			return
		}
		token, dir = cfg["HOMEFLIX_EXTERNAL_ADMIN_TOKEN"], cfg["HOMEFLIX_EXTERNAL_DIR"]
	}
	token = strings.TrimSpace(token)
	if len(token) < 32 {
		return
	}
	db, err := openCatalog(dir)
	if err != nil {
		log.Printf("External catalog disabled: %v", err)
		return
	}
	if err := installPreset(db); err != nil {
		if pool, e := db.DB(); e == nil {
			pool.Close()
		}
		log.Printf("External catalog disabled: %v", err)
		return
	}
	s := &service{db: db, get: get, lookup: lookup, enrich: enrich, slots: make(chan struct{}, 2)}
	g := api.Group("/admin/external", guard(token))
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
	g.POST("/:id/items/:item/probe", s.probe)
	g.GET("/:id/items/:item/art/:asset", s.art)
	g.POST("/:id/items/:item/metadata", s.refresh)
	g.DELETE("/:id", s.change)
	g.POST("/:id/review", s.batch)
	g.POST("/:id/import", s.batch)
	g.GET("/:id/items", s.items)
	g.GET("/:id/items/:item/stream", s.stream)
	g.POST("/:id/items/:item/stream", s.session(token))
	g.DELETE("/:id/items/:item/stream", s.session(token))
	g.GET("/:id/items/:item/subtitles", s.subtitles)
}

func guard(token string) gin.HandlerFunc {
	return func(c *gin.Context) {
		r := c.Request
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		ip := net.ParseIP(host)
		// Do not trust client-provided forwarded IPs, including from local tunnels.
		for _, h := range []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Real-IP", "CF-Connecting-IP", "CF-Ray"} {
			if r.Header.Get(h) != "" {
				c.AbortWithStatus(403)
				return
			}
		}
		if !ip.IsPrivate() && !ip.IsLoopback() {
			c.AbortWithStatus(403)
			return
		}
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 && !canPlay(r, token) {
			c.AbortWithStatus(401)
			return
		}
		r.Body = http.MaxBytesReader(c.Writer, r.Body, 1<<20)
		c.Header("Cache-Control", "private, no-store")
		c.Next()
	}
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
			Enabled    *bool  `json:"enabled"`
			Preference string `json:"preference"`
		}
		if c.ShouldBindJSON(&body) != nil {
			bad(c, "invalid settings")
			return
		}
		if body.Preference == "isp" || body.Preference == "tmdb" || body.Preference == "isp_only" {
			err = s.db.Model(&src).Update("preference", body.Preference).Error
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
				err = s.db.Model(&src).Updates(map[string]any{"enabled": true, "connected": time.Now().UTC()}).Error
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
