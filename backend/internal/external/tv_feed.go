package external

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// visibleTo is the source condition for virtual IDs: Android TV needs the
// "Include in TV feed" switch, the web app only "Show in HomeFlix".
func visibleTo(tv bool) string {
	if tv {
		return "enabled AND published AND tv"
	}
	return "enabled AND published"
}

// The web app shows these local lists as they are. ISP saved titles and
// unfinished ISP titles join them instead of separate ISP rows.
func webFeed(path string) bool {
	switch path {
	case "mylist", "playback/recently-watched", "playback/recent", "playback/continue":
		return true
	}
	return false
}

func tvFeed(path string) bool {
	switch path {
	case "media", "media/movies", "media/tv-shows", "media/search", "media/genre/:genre", "series", "mylist", "playback/recently-watched", "playback/recent", "playback/continue",
		"recommendations/trending", "recommendations/mixed", "recommendations/personalized", "recommendations/top-rated", "recommendations/popular", "recommendations/recent":
		return true
	}
	return false
}

// These endpoints render a single JSON array. Keep local records byte-for-byte,
// including fields unknown to the adapter. Never buffer stream or image routes.
type tvArray struct {
	gin.ResponseWriter
	extra []gin.H
	limit int
	// byTime: one list newest first (Continue Watching), local and streamed
	// titles mixed by when they were last watched.
	byTime bool
}

// watchedAt reads a Continue Watching row's last-watched time.
func watchedAt(row json.RawMessage) time.Time {
	var r struct {
		At   string `json:"last_watched_at"`
		Last string `json:"last_watched"`
	}
	if json.Unmarshal(row, &r) != nil {
		return time.Time{}
	}
	for _, v := range []string{r.At, r.Last} {
		if t, err := time.Parse(time.RFC3339Nano, v); err == nil {
			return t
		}
	}
	return time.Time{}
}

func (w *tvArray) Write(data []byte) (int, error) {
	var local []json.RawMessage
	if w.Status() != 200 || json.Unmarshal(data, &local) != nil {
		return w.ResponseWriter.Write(data)
	}
	seen := map[uint]bool{}
	for _, row := range local {
		var key struct{ ID uint }
		if json.Unmarshal(row, &key) == nil {
			seen[key.ID] = true
		}
	}
	combined := make([]json.RawMessage, 0, len(local)+len(w.extra))
	for i, j := 0, 0; i < len(local) || j < len(w.extra); {
		if i < len(local) {
			combined = append(combined, local[i])
			i++
		}
		if j < len(w.extra) {
			row := w.extra[j]
			j++
			id := row["id"].(uint)
			if seen[id] {
				continue
			}
			seen[id] = true
			raw, err := json.Marshal(row)
			if err != nil {
				return w.ResponseWriter.Write(data)
			}
			combined = append(combined, raw)
		}
	}
	if w.byTime {
		at := make(map[int]time.Time, len(combined))
		order := make([]int, len(combined))
		for i := range combined {
			order[i] = i
			at[i] = watchedAt(combined[i])
		}
		sort.SliceStable(order, func(a, b int) bool { return at[order[a]].After(at[order[b]]) })
		sorted := make([]json.RawMessage, len(combined))
		for i, k := range order {
			sorted[i] = combined[k]
		}
		combined = sorted
	}
	if w.limit > 0 && len(combined) > w.limit {
		combined = combined[:w.limit]
	}
	out, err := json.Marshal(combined)
	if err != nil {
		return w.ResponseWriter.Write(data)
	}
	w.Header().Del("Content-Length")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Add("Vary", "User-Agent")
	_, err = w.ResponseWriter.Write(out)
	return len(data), err
}

// Use the same arrival window in the TV catalog and recommendation pool.
// Clone the filtered query so release ranking stays independent.
func tvArrivalIDs(db *gorm.DB) []uint {
	var ids []uint
	db.Session(&gorm.Session{}).Group("t.source_id,"+titleGroup).
		Order("MAX(t.added_at) DESC, MAX(t.id) DESC").Limit(40).Pluck(tvBestID, &ids)
	return ids
}

func (b tvBridge) feed(c *gin.Context, path string, tv bool) {
	saved := path == "mylist"
	recent := strings.HasPrefix(path, "playback/")
	// Web Continue Watching follows the source's Home screen switch.
	scope := "s.tv"
	if !tv {
		scope = "s.published"
		if recent {
			scope = "s.home"
		}
	}
	var sources []Source
	if b.db.Table("external_sources s").Where("s.enabled AND s.published AND coalesce(s.offline,0)=0 AND "+scope).Find(&sources).Error != nil || len(sources) == 0 {
		return
	}
	src := map[uint]Source{}
	for _, s := range sources {
		src[s.ID] = s
	}
	limit, _ := strconv.Atoi(c.Query("limit"))
	if limit <= 0 {
		limit = 0
	}
	offset, _ := strconv.Atoi(c.Query("offset"))
	if offset < 0 || offset > 1000000 {
		return
	}
	db := b.db.WithContext(c.Request.Context()).Table("external_titles t").Joins("JOIN external_sources s ON t.source_id=s.id AND "+activeSources+" AND "+scope).Joins(autoJoin).Where("t.id<=?", tvMaxItem)
	series := path == "series" || path == "media/tv-shows"
	if path == "media" {
		switch c.Query("type") {
		case "", "movie":
		case "series":
			series = true
		default:
			return
		}
	}
	var arrivals []uint
	if saved || recent {
		db = db.Joins("JOIN external_activity a ON a.item_id=t.id AND a.source_id=t.source_id")
		if saved {
			db = db.Where("a.saved").Order("a.saved_at DESC,t.id DESC")
		} else {
			db = db.Where("a.position>0 AND a.duration>a.position").Order("a.played DESC")
		}
	} else {
		if path == "media/search" {
			db = db.Where(anyArt) // a poster grid: one image is enough
		} else {
			db = db.Where(artReady)
		}
		if series {
			db = db.Where("t.season IS NOT NULL")
		} else {
			db = db.Where("t.season IS NULL")
		}
		if path == "media/search" {
			q := strings.TrimSpace(c.Query("q"))
			if q == "" || len(q) > 256 {
				return
			}
			where, args := searchMatch(q, "t.title||' '||coalesce(d.name,'')", "coalesce(d.actors,'')||' '||coalesce(d.directors,'')")
			db = db.Where("s.search AND "+where, args...).Order("length(t.title)")
		}
		if genre := c.Param("genre") + c.Query("genre"); genre != "" {
			where, args := genreMatch(genre, genreField)
			db = db.Where(where, args...)
		}
		if strings.HasPrefix(path, "recommendations/") {
			db = db.Where("s.recommendations").Order(ratingField + " DESC")
		}
		if tv && path == "media/movies" && offset == 0 && c.Param("genre")+c.Query("genre") == "" {
			arrivals = tvArrivalIDs(db)
		}
		if path == "recommendations/recent" {
			db = db.Order(recentBatchOrder)
		} else if series {
			db = db.Order("MAX(t.year) DESC, MAX(t.id) DESC")
		} else {
			db = db.Order(releaseField + " DESC,t.id DESC")
		}
	}
	// The native app downloads the series index once and filters it locally.
	// Its movie and recommendation requests are bounded; search covers older films.
	take := 300
	if series {
		take = 10000
	}
	if recent {
		take = 40
	}
	if saved {
		take = 1000
	}
	if limit > 0 {
		take = min(take, limit)
	}
	var rows []Item
	latest := map[uint]int64{}
	if saved || recent {
		if db.Select("t.*").Limit(take).Offset(offset).Find(&rows).Error != nil {
			return
		}
	} else {
		var ids []uint
		// MIN is the durable series anchor. For movies choose the highest-quality
		// encode within a group without loading large descriptions for all films.
		grouped := db.Group("t.source_id," + titleGroup).Limit(take).Offset(offset)
		if series {
			var anchors []struct {
				ID    uint
				Added int64
			}
			if grouped.Select("MIN(t.id) AS id,MAX(t.added_at) AS added").Scan(&anchors).Error != nil {
				return
			}
			for _, a := range anchors {
				ids = append(ids, a.ID)
				latest[a.ID] = a.Added
			}
		} else if grouped.Pluck(tvBestID, &ids).Error != nil {
			return
		} else if path == "media/movies" && offset == 0 && c.Param("genre")+c.Query("genre") == "" {
			// Movies that may enter the Top 10 go first, so the list always
			// has them; the app orders its rows itself.
			inPool := map[uint]bool{}
			for _, id := range ids {
				inPool[id] = true
			}
			var first []uint
			for _, id := range b.chartMovies(c.Request.Context()) {
				if !inPool[id] {
					first = append(first, id)
				}
			}
			// Interleaving with local movies can truncate even a title
			// already in the release pool. Promote arrivals before merging.
			var idsOut []uint
			seen := map[uint]bool{}
			for _, id := range append(append(first, arrivals...), ids...) {
				if !seen[id] {
					seen[id] = true
					idsOut = append(idsOut, id)
				}
			}
			ids = idsOut
		}
		if len(ids) == 0 {
			return
		}
		byID := map[uint]Item{}
		for len(ids) > 0 {
			n := min(len(ids), 400)
			var items []Item
			if b.db.Where("id IN ?", ids[:n]).Find(&items).Error != nil {
				return
			}
			for _, v := range items {
				byID[v.ID] = v
			}
			for _, id := range ids[:n] {
				if v, ok := byID[id]; ok {
					rows = append(rows, v)
				}
			}
			ids = ids[n:]
		}
	}
	if len(rows) == 0 {
		return
	}
	views, err := b.presentItems(rows)
	if err != nil {
		return
	}
	if saved && !tv {
		b.link(rows, views)
	}
	var prefer []Item
	for i, row := range rows {
		if row.TMDB == 0 {
			row.TMDB = views[i].TMDB
		}
		if !recent && !saved && row.Season == nil && src[row.SourceID].Visibility.PreferLocal {
			prefer = append(prefer, row)
		}
	}
	var matches map[uint]uint
	if len(prefer) > 0 && b.localCatalog.Movies != nil {
		matches = b.localCatalog.Movies(prefer)
	}
	extra := make([]gin.H, 0, len(rows))
	for i, v := range views {
		if _, ok := src[v.SourceID]; !ok {
			continue
		}
		sid := tvID(v.ID) + 1
		if v.Season != nil && !series {
			sid, err = b.seriesID(rows[i])
			if err != nil {
				continue
			}
		}
		// Bound plot text in browse responses on memory-constrained TVs.
		// Full details are available on demand.
		if len(v.Description) > 420 {
			if runes := []rune(v.Description); len(runes) > 420 {
				v.Description = string(runes[:420]) + "…"
			}
		}
		if latest[v.ID] > 0 {
			v.Added = latest[v.ID]
		}
		m := tvMedia(v, sid, series || saved && v.Season != nil)
		if id := matches[v.ID]; id != 0 {
			m["id"] = id
			m["uuid"] = "local-" + decimal(id)
			m["file_path"] = "/api/stream/" + decimal(id)
		}
		id := m["id"]
		if saved {
			if !tv && strings.HasPrefix(v.Href, "/movie/") {
				m["external_href"] = v.Href
			}
			m = gin.H{"id": id, "media_id": id, "media_type": m["type"], "user_id": 1, "added_at": tvTime(v.SavedAt), "media": m}
		} else if recent {
			// Fields for both the recently-watched shape and the web Continue Watching shape.
			pct := 0.0
			if v.Duration > 0 {
				pct = float64(v.Position) * 100 / float64(v.Duration)
			}
			at := tvTime(v.Played)
			m = gin.H{"id": id, "media_id": id, "user_id": "1", "last_watched_at": at, "progress_seconds": v.Position, "duration_seconds": v.Duration,
				"last_watched": at, "position": v.Position, "duration": v.Duration, "progress": pct, "completed": false, "media": m}
		}
		extra = append(extra, m)
	}
	if len(extra) == 0 {
		return
	}
	prev := c.Writer
	c.Writer = &tvArray{ResponseWriter: prev, extra: extra, limit: limit, byTime: recent}
	defer func() { c.Writer = prev }()
	c.Next()
}

const tvBestID = `CAST(substr(MAX(printf('%d%d%010d',CASE
 WHEN lower(t.quality) LIKE '%4k%' OR t.quality LIKE '%2160%' THEN 6
 WHEN t.quality LIKE '%1440%' THEN 5 WHEN t.quality LIKE '%1080%' THEN 4
 WHEN t.quality LIKE '%720%' THEN 3 WHEN t.quality LIKE '%576%' THEN 2
 WHEN t.quality LIKE '%480%' THEN 1 ELSE 0 END,
 lower(t.path) LIKE '%.mp4',t.id)),3) AS INTEGER)`
