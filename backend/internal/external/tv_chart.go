package external

import (
	"context"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// ChartTitle is an ISP title that may enter the Android TV Top 10. Its ID is
// the one the TV app's movie or series list carries for that title, so the
// app can match the chart entry and open it like any other tile.
type ChartTitle struct {
	ID uint
	// Local: ID is a local HomeFlix movie, because the source prefers local
	// copies and the TV movie list shows the local one instead.
	Local            bool
	Type             string // movie | series
	Title            string
	Year, TMDB       int
	Rating           float64
	Added            int64 // unix seconds
	Poster, Backdrop string
	// One entry per watched version or episode of the title.
	Plays []ChartPlay
}

// ChartPlay is the latest activity on one ISP item.
type ChartPlay struct {
	Played             int64 // unix milliseconds
	Position, Duration int   // seconds
}

// Bounds of the chart pool per kind. Every pooled movie is also put into the
// TV movie list (see feed), so the pool must stay well under half of the
// 300 titles the app asks for: the list interleaves local and ISP titles.
const (
	chartPlayed = 30
	chartRated  = 20
	chartFresh  = 10
)

type chartAnchor struct {
	SourceID uint
	G        string
	ID       uint
	plays    []ChartPlay
}

// chartBase is the TV feed's own selection: published, TV-visible, online
// sources, titles with artwork, and movies or series.
func (b tvBridge) chartBase(ctx context.Context, series bool) *gorm.DB {
	db := b.db.WithContext(ctx).Table("external_titles t").Joins("JOIN external_sources s ON t.source_id=s.id AND "+activeSources+" AND s.tv").Joins(autoJoin).Where("t.id<=?", tvMaxItem)
	if series {
		return db.Where("t.season IS NOT NULL")
	}
	return db.Where("t.season IS NULL")
}

// chartAnchors returns the title groups that may chart, as the TV list shows
// them (best version of a movie, first row of a series): what the household
// played most recently, then the best rated, then the newest additions.
func (b tvBridge) chartAnchors(ctx context.Context, series bool) ([]chartAnchor, error) {
	type playedRow struct {
		SourceID           uint
		G                  string
		Position, Duration int
		Played             int64
	}
	var played []playedRow
	err := b.chartBase(ctx, series).Joins("JOIN external_activity a ON a.item_id=t.id AND a.source_id=t.source_id").
		Where("a.played>0").
		Select("t.source_id AS source_id," + titleGroup + " AS g,a.position AS position,a.duration AS duration,a.played AS played").
		Order("a.played DESC").Limit(500).Scan(&played).Error
	if err != nil {
		return nil, err
	}
	type groupKey struct {
		source uint
		g      string
	}
	plays := map[groupKey][]ChartPlay{}
	var order []groupKey
	var names []string
	for _, p := range played {
		k := groupKey{p.SourceID, p.G}
		if _, ok := plays[k]; !ok {
			if len(order) >= chartPlayed {
				continue
			}
			order = append(order, k)
			names = append(names, p.G)
		}
		plays[k] = append(plays[k], ChartPlay{Played: p.Played, Position: p.Position, Duration: p.Duration})
	}

	pick := tvBestID
	if series {
		pick = "MIN(t.id)"
	}
	grouped := func() *gorm.DB {
		return b.chartBase(ctx, series).Where(artReady).
			Select("t.source_id AS source_id," + titleGroup + " AS g," + pick + " AS id").
			Group("t.source_id," + titleGroup)
	}
	var out []chartAnchor
	seen := map[groupKey]bool{}
	add := func(rows []chartAnchor) {
		for _, a := range rows {
			k := groupKey{a.SourceID, a.G}
			if a.ID == 0 || seen[k] {
				continue
			}
			seen[k] = true
			a.plays = plays[k]
			out = append(out, a)
		}
	}
	if len(names) > 0 {
		var rows []chartAnchor
		if err := grouped().Where(titleGroup+" IN ?", names).Scan(&rows).Error; err != nil {
			return nil, err
		}
		byKey := map[groupKey]chartAnchor{}
		for _, a := range rows {
			byKey[groupKey{a.SourceID, a.G}] = a
		}
		// Most recently played first. A played title without artwork is not
		// in the TV list, so it can't chart either.
		var ordered []chartAnchor
		for _, k := range order {
			if a, ok := byKey[k]; ok {
				ordered = append(ordered, a)
			}
		}
		add(ordered)
	}
	var rated, fresh []chartAnchor
	if err := grouped().Order("MAX(" + ratingField + ") DESC,MIN(t.id)").Limit(chartRated).Scan(&rated).Error; err != nil {
		return nil, err
	}
	add(rated)
	if err := grouped().Order("MAX(t.added_at) DESC,MIN(t.id) DESC").Limit(chartFresh).Scan(&fresh).Error; err != nil {
		return nil, err
	}
	add(fresh)
	return out, nil
}

// chartPool lists the ISP titles that compete for the TV Top 10 of kind
// (movie, series or all). Any error leaves the chart local-only.
func (b tvBridge) chartPool(c *gin.Context, kind string) []ChartTitle {
	var out []ChartTitle
	for _, series := range []bool{false, true} {
		if series && kind == "movie" || !series && kind == "series" {
			continue
		}
		anchors, err := b.chartAnchors(c.Request.Context(), series)
		if err != nil || len(anchors) == 0 {
			continue
		}
		ids := make([]uint, 0, len(anchors))
		for _, a := range anchors {
			ids = append(ids, a.ID)
		}
		var items []Item
		if b.db.Where("id IN ?", ids).Find(&items).Error != nil {
			continue
		}
		byID := map[uint]Item{}
		for _, it := range items {
			byID[it.ID] = it
		}
		var rows []Item
		var plays [][]ChartPlay
		for _, a := range anchors {
			if it, ok := byID[a.ID]; ok {
				rows = append(rows, it)
				plays = append(plays, a.plays)
			}
		}
		views, err := b.presentItems(rows)
		if err != nil || len(views) != len(rows) {
			continue
		}
		// The TV movie list shows the local copy when a source prefers it;
		// chart that copy too, so the app finds it.
		var matches map[uint]uint
		if !series && b.localCatalog.Movies != nil {
			var sources []Source
			b.db.Where("id IN ?", sourceIDs(rows)).Find(&sources)
			prefer := map[uint]bool{}
			for _, s := range sources {
				prefer[s.ID] = s.Visibility.PreferLocal
			}
			var local []Item
			for i, row := range rows {
				if !prefer[row.SourceID] {
					continue
				}
				if row.TMDB == 0 {
					row.TMDB = views[i].TMDB
				}
				local = append(local, row)
			}
			if len(local) > 0 {
				matches = b.localCatalog.Movies(local)
			}
		}
		for i, v := range views {
			t := ChartTitle{ID: tvID(v.ID), Type: "movie", Title: v.Title, Year: v.Year, TMDB: v.TMDB, Rating: v.Rating, Added: v.Added, Poster: v.Poster, Backdrop: v.Banner, Plays: plays[i]}
			if series {
				t.Type = "series"
				t.ID++
			} else if id := matches[v.ID]; id != 0 {
				t.ID, t.Local = id, true
			}
			out = append(out, t)
		}
	}
	return out
}

func sourceIDs(items []Item) []uint {
	seen := map[uint]bool{}
	var out []uint
	for _, it := range items {
		if !seen[it.SourceID] {
			seen[it.SourceID] = true
			out = append(out, it.SourceID)
		}
	}
	return out
}

// chartMovies are the item IDs of the movies that may chart. The TV movie
// list always carries them, so a charted ISP movie never points at a title
// the app didn't load.
func (b tvBridge) chartMovies(ctx context.Context) []uint {
	anchors, err := b.chartAnchors(ctx, false)
	if err != nil {
		return nil
	}
	ids := make([]uint, 0, len(anchors))
	for _, a := range anchors {
		ids = append(ids, a.ID)
	}
	return ids
}
