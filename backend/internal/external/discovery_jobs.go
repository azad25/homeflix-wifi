package external

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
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

// Three workers share the queue. Each pause stays well inside TMDB's
// request limits (a match takes two or three requests).
const enrichWorkers = 3
const enrichPause = 250 * time.Millisecond

// artReady keeps titles without a real poster and banner, from the provider
// or from their TMDB match, out of browse feeds. They stay in external.sqlite
// and appear once a match brings artwork.
const artReady = "(coalesce(t.poster_path,'')!='' OR coalesce(d.poster,'')!='') AND (coalesce(t.banner_path,'')!='' OR coalesce(d.backdrop,'')!='')"

// anyArt is enough for poster grids (the web library and search): a title
// with a poster and no banner, or the other way round, still gets a tile.
// Requiring both there hid every ISP title that TMDB had not matched yet.
const anyArt = "(coalesce(t.poster_path,'')!='' OR coalesce(d.poster,'')!='' OR coalesce(t.banner_path,'')!='' OR coalesce(d.backdrop,'')!='')"

func (s *service) enrichOne(resolve Enrich, now time.Time) time.Duration {
	var row Item
	q := s.db.Table("external_titles t").Select("t.*").Joins("JOIN external_sources s ON s.id=t.source_id").
		Where("s.enabled AND s.enrich AND s.preference!='isp_only' AND coalesce(t.auto_after,0)<=?", now.Unix()).
		Order("coalesce(t.auto_after,0), t.year DESC, t.id DESC").Limit(1).Find(&row)
	if q.Error != nil || row.ID == 0 {
		return time.Minute
	}
	// Claim every version so parallel workers never look up one title twice.
	// An unfinished claim expires and the title is retried.
	s.mu.Lock()
	claim := s.versionQuery(row).Where("coalesce(auto_after,0)<=?", now.Unix()).Update("auto_after", now.Add(15*time.Minute).Unix())
	s.mu.Unlock()
	if claim.Error != nil {
		return time.Minute
	}
	if claim.RowsAffected == 0 {
		return 0
	}
	if id, ok := autoMatch(row.AutoKey); ok {
		row.Entry.Known = id
	}
	if row.Season != nil {
		var seasons []int
		if s.versionQuery(row).Distinct("season").Order("season").Limit(100).Pluck("season", &seasons).Error == nil {
			row.Entry.Seasons = seasons
		}
	}
	meta, err := resolve(row.Entry)
	delay, after := enrichPause, 30*24*time.Hour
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
			if !trailerKey.MatchString(meta.Trailer) {
				meta.Trailer = ""
			}
			// A refreshed match keeps the logo it already found.
			var old Metadata
			if tx.Where("source_id=? AND identity=?", meta.SourceID, meta.Identity).Limit(1).Find(&old).Error == nil && old.Logo != "" {
				meta.Logo = old.Logo
			}
			if save := tx.Save(&meta); save.Error != nil {
				return save.Error
			}
			for _, ep := range meta.Episodes {
				if ep.Season < 0 || ep.Episode <= 0 {
					continue
				}
				row := Metadata{SourceID: src.ID, Identity: episodeKey(meta.MatchID, ep.Season, ep.Episode), Name: ep.Name, Overview: ep.Overview, Still: artwork(ep.Still), Date: ep.Date, Runtime: ep.Runtime, Rating: ep.Rating, Logo: noLogo}
				if save := tx.Save(&row); save.Error != nil {
					return save.Error
				}
			}
			fields["auto_key"] = meta.Identity
		}
		return (&service{db: tx}).versionQuery(row).Updates(fields).Error
	}); e != nil {
		return time.Minute
	}
	return delay
}

// autoMatch reads the TMDB id from an automatic match key (auto:movie:603).
func autoMatch(key string) (int, bool) {
	parts := strings.Split(key, ":")
	if len(parts) != 3 || parts[0] != "auto" || parts[1] != "movie" && parts[1] != "series" {
		return 0, false
	}
	id, err := strconv.Atoi(parts[2])
	return id, err == nil && id > 0
}

var trailerKey = regexp.MustCompile(`^[A-Za-z0-9_-]{6,20}$`)

func (s *service) runEnrichment(resolve Enrich) {
	if resolve == nil {
		return
	}
	for w := 1; w < enrichWorkers; w++ {
		go func() {
			for {
				time.Sleep(s.enrichOne(resolve, time.Now()))
			}
		}()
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
