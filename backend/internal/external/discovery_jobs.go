package external

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Automatic matches are kept separate from provider fields and manual episode
// metadata. A series has one match regardless of episode count.
var ErrNoMatch = errors.New("no unique title and year match")

const autoJoin = "LEFT JOIN external_metadata d ON d.source_id=t.source_id AND d.identity=t.auto_key AND s.preference!='isp_only'"
const activeSources = "s.enabled AND s.published AND coalesce(s.offline,0)=0"
const genreField = "coalesce(t.genres,'')||','||coalesce(d.genres,'')"
const ratingField = "CASE WHEN s.preference='tmdb' AND d.rating>0 THEN d.rating ELSE coalesce(nullif(t.rating,0),d.rating,0) END"
const releaseField = "coalesce(nullif(d.date,''),printf('%04d-00-00',t.year))"

// Keep daily imports together and show newer releases first within a day.
const recentBatchOrder = "MAX(coalesce(t.added_at,0))/86400 DESC, MAX(t.year) DESC, MAX(t.id) DESC"

func (s *service) enrichOne(resolve Enrich, now time.Time) time.Duration {
	var row Item
	q := s.db.Table("external_titles t").Select("t.*").Joins("JOIN external_sources s ON s.id=t.source_id").
		Where("s.enabled AND s.enrich AND s.preference!='isp_only' AND coalesce(t.auto_after,0)<=?", now.Unix()).
		Order("coalesce(t.auto_after,0), t.year DESC, t.id DESC").Limit(1).Find(&row)
	if q.Error != nil || row.ID == 0 {
		return time.Minute
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		return 5 * time.Second
	}
	meta, err := resolve(row.Entry)
	delay, after := 2*time.Second, 30*24*time.Hour
	if err != nil && !errors.Is(err, ErrNoMatch) {
		// Defer a broken ID without leaving the rest of the catalog blocked.
		after, delay = 6*time.Hour, 30*time.Second
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var src Source
	if s.db.Where("enabled AND enrich AND preference!='isp_only'").First(&src, row.SourceID).Error != nil {
		return time.Minute
	}
	if e := s.db.Transaction(func(tx *gorm.DB) error {
		fields := map[string]any{"auto_after": now.Add(after).Unix()}
		if err == nil && meta.Name != "" && meta.MatchID > 0 {
			kind := "movie"
			if row.Season != nil {
				kind = "series"
			}
			meta.Identity = fmt.Sprintf("auto:%s:%d", kind, meta.MatchID)
			meta.SourceID = src.ID
			meta.Poster, meta.Backdrop = artwork(meta.Poster), artwork(meta.Backdrop)
			if save := tx.Save(&meta); save.Error != nil {
				return save.Error
			}
			fields["auto_key"] = meta.Identity
		}
		return (&service{db: tx}).versionQuery(row).Updates(fields).Error
	}); e != nil {
		return time.Minute
	}
	return delay
}
func (s *service) runEnrichment(resolve Enrich) {
	if resolve == nil {
		return
	}
	for {
		time.Sleep(s.enrichOne(resolve, time.Now()))
	}
}

func (s *service) checkSources() {
	var sources []Source
	if s.db.Where("enabled AND published").Find(&sources).Error != nil {
		return
	}
	for _, src := range sources {
		if src.Address != dhakaOrigin {
			continue
		}
		path := "/"
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		res, err := s.get(ctx, src.Origin, "HEAD", path, "")
		cancel()
		if err == nil {
			res.Body.Close()
			src.Failures = 0
		} else {
			src.Failures++
		}
		s.db.Model(&Source{}).Where("id=? AND enabled AND published", src.ID).Updates(map[string]any{"failures": src.Failures, "offline": src.Failures >= 2, "health_at": time.Now().Unix()})
	}
}
func (s *service) monitor() {
	for {
		s.checkSources()
		time.Sleep(5 * time.Minute)
	}
}
func (s *service) discoveryStatus(c *gin.Context, configured bool) {
	src, ok := s.source(c, false)
	if !ok {
		return
	}
	var counts struct {
		Matched int64 `json:"matched"`
		Checked int64 `json:"checked"`
	}
	if src.Visibility.Enrich {
		if s.db.Model(&Item{}).Select("count(nullif(auto_key,'')) as matched,count(nullif(auto_after,0)) as checked").Where("source_id=?", src.ID).Scan(&counts).Error != nil {
			failed(c)
			return
		}
	}
	c.JSON(200, gin.H{"configured": configured, "health_at": src.HealthAt, "offline": src.Offline, "failures": src.Failures, "metadata": counts})
}
