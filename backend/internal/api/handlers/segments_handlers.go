package handlers

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"homeflix-backend/internal/models"
	"homeflix-backend/internal/segments"
	"homeflix-backend/internal/services"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Intro and credits times for the players' Skip Intro button and Next
// Episode countdown (docs/SKIP_INTRO.md).

// SegmentDuration reads ?duration= (seconds, the player's own running time).
func SegmentDuration(c *gin.Context) float64 {
	d, err := strconv.ParseFloat(strings.TrimSpace(c.Query("duration")), 64)
	if err != nil || d < 0 || d > 24*3600 {
		return 0
	}
	return d
}

// WriteSegments sends a lookup's answer. No times is an ordinary answer
// (200 with nulls) so the players don't log errors for every episode.
func WriteSegments(c *gin.Context, r segments.Result, ok bool) {
	c.Header("Cache-Control", "private, max-age=300")
	if !ok {
		c.JSON(http.StatusOK, gin.H{"intro": nil, "recap": nil, "credits": nil, "after_credits": false})
		return
	}
	c.JSON(http.StatusOK, r)
}

// GetMediaSegments — GET /api/media/:id/segments?duration=<seconds>
func GetMediaSegments(mediaService *services.MediaService, db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseUint(c.Param("id"), 10, 32)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
			return
		}
		m, err := mediaService.GetMediaByID(uint(id))
		if err != nil || m == nil || m.ID == 0 {
			c.JSON(http.StatusNotFound, gin.H{"error": "media not found"})
			return
		}
		if m.Type != "episode" || m.SeriesID == nil || m.SeasonNumber == nil || m.EpisodeNumber == nil {
			WriteSegments(c, segments.Result{}, false)
			return
		}
		var show models.Series
		if db.Select("id", "tmdb_id").Where("id = ?", *m.SeriesID).Limit(1).Find(&show).Error != nil || show.TMDBID <= 0 {
			WriteSegments(c, segments.Result{}, false)
			return
		}
		dur := SegmentDuration(c)
		if dur == 0 {
			dur = float64(m.Duration)
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
		defer cancel()
		r, ok := segments.Lookup(ctx, segments.Query{
			Key:      "media:" + strconv.FormatUint(uint64(m.ID), 10),
			TMDB:     show.TMDBID,
			Season:   *m.SeasonNumber,
			Episode:  *m.EpisodeNumber,
			Duration: dur,
			Trusted:  true,
		})
		WriteSegments(c, r, ok)
	}
}

// GetSegmentSettings — GET /api/admin/segments: the switch and whether a
// TheIntroDB key is saved (never the key).
func GetSegmentSettings() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, gin.H{"ok": true, "settings": segments.Public()})
	}
}

// PutSegmentSettings — PUT /api/admin/segments
// {"enabled": bool, "api_key": "...", "remove_key": bool}; fields left out
// keep their value. The key is stored, never echoed.
func PutSegmentSettings() gin.HandlerFunc {
	return func(c *gin.Context) {
		var body struct {
			Enabled   *bool   `json:"enabled"`
			APIKey    *string `json:"api_key"`
			RemoveKey bool    `json:"remove_key"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"ok": false, "error": "invalid settings"})
			return
		}
		s := segments.Current()
		if body.Enabled != nil {
			s.Enabled = *body.Enabled
		}
		if body.RemoveKey {
			s.APIKey = ""
		} else if body.APIKey != nil && strings.TrimSpace(*body.APIKey) != "" {
			s.APIKey = *body.APIKey
		}
		if err := segments.Save(s); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"ok": false, "error": err.Error()})
			return
		}
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, gin.H{"ok": true, "settings": segments.Public()})
	}
}
