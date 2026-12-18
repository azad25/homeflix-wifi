package external

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// These settings live only in external.sqlite. An upgrade must never publish
// a source that previously required the Settings PIN.
type Visibility struct {
	Enrich          bool `json:"enrich"`
	Published       bool `json:"published"`
	Home            bool `json:"home"`
	Search          bool `json:"search"`
	Recommendations bool `json:"recommendations"`
	TV              bool `json:"tv"`
	PreferLocal     bool `json:"prefer_local"`
	Daily           bool `json:"daily"`
}

type LocalVersion struct {
	ID      uint `json:"id"`
	Season  int  `json:"season"`
	Episode int  `json:"episode"`
}
type LocalLookup func(Entry) []LocalVersion

// HomeFlix currently has a shared household list. Keep ISP activity in a
// separate namespace, never passing provider IDs to local history handlers.
type activity struct {
	SourceID uint `gorm:"primaryKey;autoIncrement:false"`
	ItemID   uint `gorm:"primaryKey;autoIncrement:false"`
	Saved    bool
	SavedAt  int64
	Position int
	Duration int
	Played   int64
}

func (activity) TableName() string { return "external_activity" }

func (s *service) libraryRoutes(api *gin.RouterGroup) {
	g := api.Group("/isp", func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		if c.GetHeader("Sec-Fetch-Site") == "cross-site" {
			c.AbortWithStatus(403)
			return
		}
		c.Next()
	})
	g.GET("/titles", s.titles)
	g.GET("/genres", s.genres)
	g.GET("/related/:item", s.related)
	g.GET("/sources", func(c *gin.Context) {
		type sourceName struct {
			ID   uint   `json:"id"`
			Name string `json:"name"`
		}
		names := []sourceName{}
		if err := s.db.Model(&Source{}).Where("enabled AND published AND coalesce(offline,0)=0").Order("id").Find(&names).Error; err != nil {
			failed(c)
			return
		}
		c.JSON(200, names)
	})
	// Validate both IDs against a published source on every request. No
	// administration, arbitrary upstream URLs or provider paths in viewer APIs.
	v := g.Group("/:id/items/:item", func(c *gin.Context) {
		src, ok := s.source(c, true)
		if !ok {
			return
		}
		if !src.Visibility.Published {
			c.AbortWithStatus(404)
			return
		}
		c.Next()
	})
	v.GET("", s.title)
	v.GET("/stream", s.stream)
	v.GET("/art/:asset", s.art)
	v.GET("/subtitles", s.subtitles)
	v.PUT("/activity", s.updateActivity)
}

type viewerItem struct {
	Actors       string  `json:"actors,omitempty"`
	Directors    string  `json:"directors,omitempty"`
	Date         string  `json:"release_date,omitempty"`
	Added        int64   `json:"added,omitempty"`
	TMDB         int     `json:"-"`
	TrailerMatch int     `json:"trailer_match,omitempty"`
	ID           uint    `json:"id"`
	SourceID     uint    `json:"source_id"`
	Provider     string  `json:"provider"`
	Title        string  `json:"title"`
	Year         int     `json:"year"`
	Season       *int    `json:"season,omitempty"`
	Episode      *int    `json:"episode,omitempty"`
	Quality      string  `json:"quality,omitempty"`
	Format       string  `json:"format,omitempty"`
	Rating       float64 `json:"rating,omitempty"`
	Genres       string  `json:"genres,omitempty"`
	Runtime      int     `json:"runtime,omitempty"`
	Language     string  `json:"language,omitempty"`
	Description  string  `json:"description,omitempty"`
	Poster       string  `json:"poster,omitempty"`
	Banner       string  `json:"banner,omitempty"`
	Logo         string  `json:"logo,omitempty"`
	// YouTube key of the TMDB trailer.
	Trailer string `json:"trailer,omitempty"`
	// TMDB episode still and name, for episodes of a matched series.
	Still       string `json:"still,omitempty"`
	EpisodeName string `json:"episode_name,omitempty"`
	People      string `json:"-"`
	// The HomeFlix page that opens this title: /movie/<id> or /tv-series/<id>
	// through virtual IDs, or the standalone ISP page when those are unavailable.
	Href     string   `json:"href,omitempty"`
	Captions []string `json:"captions,omitempty"`
	Exact    []string `json:"exact_subtitles,omitempty"`
	// True when OpenSubtitles can also match by title, not only by file hash.
	AutoSubs bool  `json:"auto_subtitles,omitempty"`
	Saved    bool  `json:"saved"`
	SavedAt  int64 `json:"-"`
	Position int   `json:"position"`
	Duration int   `json:"duration"`
	Played   int64 `json:"played"`
}

func present(i Item, src Source, m Metadata, a activity) viewerItem {
	v := viewerItem{ID: i.ID, SourceID: src.ID, Provider: src.Name, Title: i.Title, Year: i.Year, Season: i.Season, Episode: i.Episode, Quality: i.Quality, Rating: i.Rating, Genres: i.Genres, Runtime: i.Runtime, Language: i.Language, Description: i.Description, Saved: a.Saved, SavedAt: a.SavedAt, Position: a.Position, Duration: a.Duration, Played: a.Played}
	v.Added = i.AddedAt
	v.TMDB = i.TMDB
	if isVideoPath(i.Path) {
		v.Format = strings.ToLower(i.Path[strings.LastIndex(i.Path, ".")+1:])
	}
	for _, track := range i.Captions {
		v.Captions = append(v.Captions, track.Language)
	}
	base := fmt.Sprintf("/api/isp/%d/items/%d/art/", src.ID, i.ID)
	if i.PosterPath != "" {
		v.Poster = base + "poster"
	}
	if i.BannerPath != "" {
		v.Banner = base + "banner"
	}
	if src.Preference != "isp_only" {
		prefer := src.Preference == "tmdb"
		v.Actors, v.Directors, v.Date = m.Actors, m.Directors, m.Date
		if m.MatchID > 0 {
			v.TMDB = m.MatchID
		}
		if i.Season != nil && !strings.HasPrefix(m.Identity, "auto:") {
			m.Name = ""
		}
		for dst, val := range map[*string]string{&v.Title: m.Name, &v.Description: m.Overview, &v.Genres: m.Genres, &v.Language: m.Language} {
			if val != "" && (prefer || *dst == "") {
				*dst = val
			}
		}
		if m.Rating > 0 && (prefer || v.Rating == 0) {
			v.Rating = m.Rating
		}
		if m.Runtime > 0 && (prefer || v.Runtime == 0) {
			v.Runtime = m.Runtime
		}
		if artwork(m.Poster) != "" && (prefer || v.Poster == "") {
			v.Poster = "https://image.tmdb.org/t/p/w342" + m.Poster
		}
		if artwork(m.Backdrop) != "" {
			v.Banner = "https://image.tmdb.org/t/p/w780" + m.Backdrop
		}
		if artwork(m.Logo) != "" {
			v.Logo = "https://image.tmdb.org/t/p/w500" + m.Logo
		}
		v.Trailer, v.People = m.Trailer, m.People
		if src.Visibility.Enrich && v.TMDB > 0 {
			v.TrailerMatch = v.TMDB
		}
		// Manually loaded episode details carry the episode's own still and name.
		if i.Season != nil && strings.HasPrefix(m.Identity, "tv:") {
			v.EpisodeName = m.Name
			if artwork(m.Still) != "" {
				v.Still = "https://image.tmdb.org/t/p/w300" + m.Still
			}
		}
	}
	return v
}

// withEpisode adds a matched series' TMDB episode details to one episode.
func withEpisode(v viewerItem, ep Metadata, src Source) viewerItem {
	if src.Preference == "isp_only" || ep.Identity == "" {
		return v
	}
	if ep.Name != "" {
		v.EpisodeName = ep.Name
	}
	if ep.Overview != "" {
		v.Description = ep.Overview
	}
	if artwork(ep.Still) != "" {
		v.Still = "https://image.tmdb.org/t/p/w300" + ep.Still
	}
	if ep.Runtime > 0 && v.Runtime == 0 {
		v.Runtime = ep.Runtime
	}
	return v
}

func episodeOf(i Item) string {
	if i.Season == nil || i.Episode == nil || !strings.HasPrefix(i.AutoKey, "auto:series:") {
		return ""
	}
	id, ok := autoMatch(i.AutoKey)
	if !ok {
		return ""
	}
	return episodeKey(id, *i.Season, *i.Episode)
}

// Collapse seasons and encodes into title cards. An unknown-year movie with
// no reliable identity stays independent. Episode selection happens on detail.
const titleGroup = `CASE WHEN t.tmdb>0 THEN 'id:'||t.tmdb
 WHEN t.year>0 OR t.season IS NOT NULL THEN 'name:'||lower(trim(t.title))||':'||coalesce(t.year,0)
 ELSE 'item:'||t.id END`

func (s *service) presentItems(items []Item) ([]viewerItem, error) {
	out := make([]viewerItem, 0, len(items))
	if len(items) == 0 {
		return out, nil
	}
	ids := []uint{}
	sources := map[uint]Source{}
	keys := map[uint][]string{}
	for _, i := range items {
		ids = append(ids, i.ID)
		keys[i.SourceID] = append(keys[i.SourceID], identity(i))
		if i.AutoKey != "" {
			keys[i.SourceID] = append(keys[i.SourceID], i.AutoKey)
		}
		if ep := episodeOf(i); ep != "" {
			keys[i.SourceID] = append(keys[i.SourceID], ep)
		}
	}
	acts := map[uint]activity{}
	for start := 0; start < len(ids); start += 400 {
		var rows []activity
		if err := s.db.Where("item_id IN ?", ids[start:min(start+400, len(ids))]).Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, a := range rows {
			acts[a.ItemID] = a
		}
	}
	meta := map[uint]map[string]Metadata{}
	for id, k := range keys {
		var src Source
		if err := s.db.Where("enabled AND published").First(&src, id).Error; err != nil {
			return nil, err
		}
		sources[id] = src
		if src.Preference == "isp_only" {
			continue
		}
		meta[id] = map[string]Metadata{}
		for len(k) > 0 {
			n := min(len(k), 400)
			var rows []Metadata
			if err := s.db.Where("source_id=? AND identity IN ?", id, k[:n]).Find(&rows).Error; err != nil {
				return nil, err
			}
			for _, m := range rows {
				meta[id][m.Identity] = m
			}
			k = k[n:]
		}
	}
	for _, i := range items {
		m, ok := meta[i.SourceID][identity(i)]
		if i.AutoKey != "" {
			automatic := meta[i.SourceID][i.AutoKey]
			if !ok {
				m = automatic
			} else {
				m.Directors, m.Actors = automatic.Directors, automatic.Actors
				if automatic.Trailer != "" {
					m.Trailer = automatic.Trailer
				}
				if automatic.People != "" {
					m.People = automatic.People
				}
				if m.Backdrop == "" {
					m.Backdrop = automatic.Backdrop
				}
				if m.Logo == "" {
					m.Logo = automatic.Logo
				}
			}
		}
		v := present(i, sources[i.SourceID], m, acts[i.ID])
		if ep := episodeOf(i); ep != "" {
			v = withEpisode(v, meta[i.SourceID][ep], sources[i.SourceID])
		}
		out = append(out, v)
	}
	return out, nil
}

func (s *service) titles(c *gin.Context) {
	q := strings.TrimSpace(c.Query("q"))
	page, err := strconv.Atoi(c.DefaultQuery("page", "1"))
	if len(q) > 256 || err != nil || page < 1 || page > 100000 {
		bad(c, "invalid search or page")
		return
	}
	db := s.db.WithContext(c.Request.Context()).Table("external_titles t").Joins("JOIN external_sources s ON s.id=t.source_id AND " + activeSources).Joins(autoJoin)
	// A full import can finish with the oldest films. Browse (sort=recent)
	// and the unfiltered catalog should both lead with recent releases.
	const newestYear = "MAX(t.year) DESC, MIN(t.id) DESC"
	order := newestYear
	switch c.Query("surface") {
	case "latest":
		db = db.Where("s.home")
		order = "MAX(" + releaseField + ") DESC, MIN(t.id) DESC"
	case "episodes":
		db = db.Where("s.home AND t.season IS NOT NULL")
		order = recentBatchOrder
	case "home":
		db = db.Where("s.home")
		if c.Query("kind") != "tv" {
			// Recently added movies retain day priority across daily scans.
			order = recentBatchOrder
		}
	case "search":
		db = db.Where("s.search")
	case "tv":
		db = db.Where("s.tv")
	case "related":
		db = db.Where("s.recommendations")
		order = "MAX(" + ratingField + ") DESC, MAX(t.year) DESC, MIN(t.id) DESC"
	case "recommended":
		db = db.Where("s.recommendations AND " + ratingField + ">0")
		order = "MAX(" + ratingField + ") DESC, MIN(t.id) DESC"
	case "saved", "continue":
		db = db.Joins("JOIN external_activity a ON a.item_id=t.id AND a.source_id=t.source_id")
		if c.Query("surface") == "saved" {
			db = db.Where("a.saved")
			order = "MIN(t.id) DESC"
		} else {
			db = db.Where("s.home AND a.position>0 AND a.duration>a.position")
			order = "MAX(a.played) DESC, MIN(t.id) DESC"
		}
	case "", "library":
	default:
		bad(c, "invalid surface")
		return
	}
	switch surface := c.Query("surface"); {
	case surface == "saved" || surface == "continue":
	case surface == "" || surface == "library" || surface == "search" || q != "":
		// Poster grids: one image is enough.
		db = db.Where(anyArt)
	default:
		db = db.Where(artReady)
	}
	if q != "" {
		where, args := searchMatch(q, "t.title||' '||coalesce(d.name,'')", "coalesce(d.actors,'')||' '||coalesce(d.directors,'')")
		db = db.Where("s.search AND "+where, args...)
		if c.Query("sort") == "" {
			order = "MIN(length(t.title)), MIN(t.id) DESC"
		}
	}
	switch c.Query("kind") {
	case "movie":
		db = db.Where("t.season IS NULL")
	case "tv":
		db = db.Where("t.season IS NOT NULL")
	case "", "all":
	default:
		bad(c, "invalid type")
		return
	}
	for _, key := range []string{"year", "source", "rating"} {
		if v := c.Query(key); v != "" && v != "all" {
			n, e := strconv.Atoi(v)
			if e != nil || n < 0 {
				bad(c, "invalid filter")
				return
			}
			db = db.Where(map[string]string{"year": "t.year=?", "rating": ratingField + ">=?", "source": "s.id=?"}[key], n)
		}
	}
	if genre := c.Query("genre"); genre != "" && genre != "all" && len(genre) < 100 {
		where, args := genreMatch(genre, genreField)
		db = db.Where(where, args...)
	}
	for _, field := range []string{"language", "actor", "director"} {
		if v := strings.TrimSpace(c.Query(field)); v != "" && len(v) <= 128 {
			col := map[string]string{"language": "coalesce(d.language,t.language)", "actor": "d.actors", "director": "d.directors"}[field]
			if field == "language" && strings.EqualFold(v, "en") {
				db = db.Where("lower(trim(coalesce(nullif(d.language,''),t.language))) IN ('en','eng','english','en-us','en-gb')")
			} else {
				db = db.Where("instr(lower("+col+"),lower(?))>0", v)
			}
		}
	}
	// "added" is newest-first by the day a title arrived, like the home rows; the
	// web library merges it with its own recently added titles.
	if sort := map[string]string{"title": "MIN(lower(t.title)), MIN(t.id)", "year": newestYear, "rating": "MAX(" + ratingField + ") DESC, MIN(t.id) DESC", "added": recentBatchOrder}[c.Query("sort")]; sort != "" {
		order = sort
	}
	// Limit before loading large fields. One extra result indicates another page.
	group := "t.source_id, (t.season IS NULL), " + titleGroup
	pick := "MIN(t.id)"
	if c.Query("surface") == "episodes" {
		pick = "MAX(t.id)"
	}
	if c.Query("surface") == "continue" {
		group = "t.id"
		pick = "t.id"
	}
	load := func(ctx context.Context) (catalogPage, error) {
		var ids []uint
		if err := db.WithContext(ctx).Group(group).Order(order).Limit(25).Offset((page-1)*24).Pluck(pick, &ids).Error; err != nil {
			return catalogPage{}, err
		}
		more := len(ids) > 24
		if more {
			ids = ids[:24]
		}
		items := []Item{}
		if len(ids) > 0 {
			var rows []Item
			if s.db.Where("id IN ?", ids).Find(&rows).Error != nil {
				return catalogPage{}, err
			}
			byID := map[uint]Item{}
			for _, i := range rows {
				byID[i.ID] = i
			}
			for _, id := range ids {
				if i, ok := byID[id]; ok {
					items = append(items, i)
				}
			}
		}
		// Home rows show a title's backdrop, logo and trailer together: an
		// automatic TMDB match for another film must not lend them, and a
		// title left without both images is dropped from the row.
		homeRow := map[string]bool{"latest": true, "home": true, "episodes": true, "recommended": true}[c.Query("surface")] && q == ""
		if homeRow {
			items = s.trustMatches(items)
		}
		result, err := s.presentItems(items)
		if err != nil {
			return catalogPage{}, err
		}
		s.link(items, result)
		if homeRow {
			kept := result[:0]
			for _, v := range result {
				if v.Poster != "" && v.Banner != "" {
					kept = append(kept, v)
				}
			}
			result = kept
		}
		return catalogPage{Items: result, More: more}, nil
	}
	surface := c.Query("surface")
	if surface == "continue" || surface == "saved" || q != "" || surface == "search" {
		result, e := load(c.Request.Context())
		if e != nil {
			failed(c)
			return
		}
		c.JSON(200, result)
		return
	}
	key, e := s.pageKey(c.Request.URL.Query().Encode())
	if e != nil {
		failed(c)
		return
	}
	raw, e := s.pages.load(c.Request.Context(), key, 45*time.Second, 12<<20, func() ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		page, err := load(ctx)
		if err != nil {
			return nil, err
		}
		for i := range page.Items {
			v := &page.Items[i]
			v.Saved = false
			v.Position = 0
			v.Duration = 0
			v.Played = 0
		}
		return json.Marshal(page)
	})
	var result catalogPage
	if e != nil || json.Unmarshal(raw, &result) != nil || s.overlayActivity(result.Items) != nil {
		failed(c)
		return
	}
	c.JSON(200, result)
}

func (s *service) title(c *gin.Context) {
	src, item, ok := s.item(c)
	if !ok {
		return
	}
	items, err := s.versions(item)
	if err != nil {
		failed(c)
		return
	}
	views, err := s.presentItems(items)
	if err != nil {
		failed(c)
		return
	}
	if s.hasExact() || s.hasRemote() {
		for i := range views {
			views[i].Exact = exactLanguages[:]
			views[i].AutoSubs = s.hasRemote()
		}
	}
	var local []LocalVersion
	if s.local != nil {
		if item.TMDB == 0 && len(views) > 0 {
			item.TMDB = views[0].TMDB
		}
		local = s.local(item.Entry)
	}
	href := ""
	if len(views) > 0 {
		s.link([]Item{item}, views[:1])
		href = views[0].Href
	}
	c.JSON(200, gin.H{"versions": views, "local": local, "prefer_local": src.Visibility.PreferLocal, "href": href})
}

func (s *service) versionQuery(item Item) *gorm.DB {
	db := s.db.Model(&Item{}).Where("source_id=?", item.SourceID)
	if item.Season == nil {
		db = db.Where("season IS NULL")
	} else {
		db = db.Where("season IS NOT NULL")
	}
	if item.TMDB > 0 {
		db = db.Where("tmdb=?", item.TMDB)
	} else if item.Year > 0 || item.Season != nil {
		db = db.Where("coalesce(tmdb,0)=0 AND lower(trim(title))=lower(trim(?)) AND coalesce(year,0)=?", item.Title, item.Year)
	} else {
		db = db.Where("id=?", item.ID)
	}
	return db
}
func (s *service) versions(item Item) ([]Item, error) {
	db := s.versionQuery(item)
	var items []Item
	err := db.Order("season, episode, id").Find(&items).Error
	return items, err
}

func (s *service) updateActivity(c *gin.Context) {
	if c.GetHeader("X-HomeFlix-Viewer") != "1" {
		c.Status(http.StatusForbidden)
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
	var b struct {
		Saved    *bool `json:"saved"`
		Position int   `json:"position"`
		Duration int   `json:"duration"`
	}
	if c.ShouldBindJSON(&b) != nil || b.Position < 0 || b.Duration < 0 || b.Position > b.Duration || b.Duration > 7*86400 {
		bad(c, "invalid activity")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	src, i, ok := s.item(c)
	if !ok {
		return
	}
	if !src.Visibility.Published || (c.GetBool("ispTV") && !src.Visibility.TV) {
		c.Status(404)
		return
	}
	a := activity{SourceID: i.SourceID, ItemID: i.ID}
	cols := []string{"saved", "saved_at"}
	if b.Saved != nil {
		a.Saved = *b.Saved
		if a.Saved {
			a.SavedAt = time.Now().UnixMilli()
		}
	} else {
		if b.Duration == 0 {
			bad(c, "missing duration")
			return
		}
		a.Position = b.Position
		a.Duration = b.Duration
		a.Played = time.Now().UnixMilli()
		if a.Position >= a.Duration-5 || a.Position*100 >= a.Duration*95 {
			a.Position = 0
		}
		cols = []string{"position", "duration", "played"}
	}
	if s.db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "source_id"}, {Name: "item_id"}}, DoUpdates: clause.AssignmentColumns(cols)}).Create(&a).Error != nil {
		failed(c)
		return
	}
	c.Status(204)
	if b.Saved == nil && ProgressChanged != nil {
		// A finished title is stored at position 0 (it leaves Continue Watching).
		ProgressChanged(tvID(i.ID), float64(a.Position), float64(a.Duration))
	}
}
