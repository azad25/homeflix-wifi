package external

import (
	"context"
	"strconv"
	"strings"
	"time"

	"homeflix-backend/internal/segments"

	"github.com/gin-gonic/gin"
)

// segments answers GET /api/media/:id/segments for an ISP episode: intro,
// recap and credits times for Skip Intro and the Next Episode countdown
// (docs/SKIP_INTRO.md). A TMDB id the ISP item carries is trusted; one from
// the automatic title match is used only when TheIntroDB confirms the
// running time.
func (b tvBridge) segments(c *gin.Context, item Item, id uint64) {
	empty := gin.H{"intro": nil, "recap": nil, "credits": nil, "after_credits": false}
	c.Header("Cache-Control", "private, max-age=300")
	if c.Request.Method != "GET" || id%2 == 1 || item.Season == nil || item.Episode == nil {
		c.JSON(200, empty)
		return
	}
	tmdb, trusted := item.TMDB, item.TMDB > 0
	if !trusted && strings.HasPrefix(item.AutoKey, "auto:series:") {
		tmdb, _ = autoMatch(item.AutoKey)
	}
	if tmdb <= 0 {
		c.JSON(200, empty)
		return
	}
	dur, err := strconv.ParseFloat(c.Query("duration"), 64)
	if err != nil || dur < 0 || dur > 24*3600 {
		dur = 0
	}
	if dur == 0 {
		dur = float64(item.Runtime * 60)
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()
	r, ok := segments.Lookup(ctx, segments.Query{
		Key:      "isp:" + strconv.FormatUint(uint64(item.ID), 10),
		TMDB:     tmdb,
		Season:   *item.Season,
		Episode:  *item.Episode,
		Duration: dur,
		Trusted:  trusted,
	})
	if !ok {
		c.JSON(200, empty)
		return
	}
	c.JSON(200, r)
}
