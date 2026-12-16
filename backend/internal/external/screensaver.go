package external

import (
	"context"
	"sort"

	"github.com/gin-gonic/gin"
)

// ScreensaverTitle is an ISP movie or series for the Android TV screen saver.
// ID is the one the TV app's lists carry for that title (a virtual ISP ID, or
// the local movie when the source prefers local copies), as for the Top 10.
type ScreensaverTitle struct {
	ID uint
	// Local: ID is a local HomeFlix movie the source prefers over its copy.
	Local                  bool
	Type                   string // movie | series
	Title, Overview        string
	Year, TMDB             int
	Rating                 float64
	Genres                 []string
	Added                  int64 // unix seconds
	Poster, Backdrop, Logo string
}

// ScreensaverFeed is what the ISP catalog adds to GET /api/screensaver.
type ScreensaverFeed struct {
	// The newest additions, in the order of the TV "Recently added" row.
	New []ScreensaverTitle
	// What competes for the TV Top 10: titles the household played most
	// recently, then the best rated.
	Trending []ScreensaverTitle
}

// Per kind (movies, series) and list. The handler keeps at most 60 slides.
const screensaverPerKind = 12

// screensaver lists the ISP titles for the TV screen saver from the same
// selection as the TV feed: published, TV-visible, online sources and titles
// with artwork, keeping only titles whose poster and backdrop pass the
// screen saver's artwork rule (screensaver_art.go). Any error leaves that
// part out.
func (b tvBridge) screensaver(c *gin.Context) ScreensaverFeed {
	ctx := c.Request.Context()
	var feed ScreensaverFeed
	var newMovies, newSeries, hotMovies, hotSeries []ScreensaverTitle
	for _, series := range []bool{false, true} {
		fresh, err := b.newestAnchors(ctx, series, screensaverPerKind*screensaverArtPool)
		if err == nil {
			titles := b.screensaverTitles(ctx, fresh, series)
			if series {
				newSeries = titles
			} else {
				newMovies = titles
			}
		}
		hot, err := b.chartAnchors(ctx, series)
		if err == nil {
			if len(hot) > screensaverPerKind*screensaverArtPool {
				hot = hot[:screensaverPerKind*screensaverArtPool]
			}
			titles := b.screensaverTitles(ctx, hot, series)
			if series {
				hotSeries = titles
			} else {
				hotMovies = titles
			}
		}
	}
	// New: movies and series together, newest addition first.
	feed.New = append(append([]ScreensaverTitle{}, newMovies...), newSeries...)
	sort.SliceStable(feed.New, func(i, j int) bool { return feed.New[i].Added > feed.New[j].Added })
	// Trending: movies and series take turns, each in chart order.
	for i := 0; i < len(hotMovies) || i < len(hotSeries); i++ {
		if i < len(hotMovies) {
			feed.Trending = append(feed.Trending, hotMovies[i])
		}
		if i < len(hotSeries) {
			feed.Trending = append(feed.Trending, hotSeries[i])
		}
	}
	return feed
}

// newestAnchors are the title groups most recently added, in the order of the
// TV "Recently added" row (day of addition, then year, then newest row).
func (b tvBridge) newestAnchors(ctx context.Context, series bool, limit int) ([]chartAnchor, error) {
	pick := tvBestID
	if series {
		pick = "MIN(t.id)"
	}
	var rows []chartAnchor
	err := b.chartBase(ctx, series).Where(artReady).
		Select("t.source_id AS source_id," + titleGroup + " AS g," + pick + " AS id").
		Group("t.source_id," + titleGroup).Order(recentBatchOrder).Limit(limit).Scan(&rows).Error
	return rows, err
}

// screensaverTitles presents anchors (one row per title group) as slides.
func (b tvBridge) screensaverTitles(ctx context.Context, anchors []chartAnchor, series bool) []ScreensaverTitle {
	if len(anchors) == 0 {
		return nil
	}
	ids := make([]uint, 0, len(anchors))
	for _, a := range anchors {
		ids = append(ids, a.ID)
	}
	var items []Item
	if b.db.WithContext(ctx).Where("id IN ?", ids).Find(&items).Error != nil {
		return nil
	}
	byID := map[uint]Item{}
	for _, it := range items {
		byID[it.ID] = it
	}
	// Latest addition of each group: a series is new when an episode is.
	added := map[uint]int64{}
	if series {
		var groups []string
		for _, a := range anchors {
			groups = append(groups, a.G)
		}
		var latest []struct {
			SourceID uint
			G        string
			Added    int64
		}
		if b.chartBase(ctx, true).Where(titleGroup+" IN ?", groups).
			Select("t.source_id AS source_id,"+titleGroup+" AS g,MAX(coalesce(t.added_at,0)) AS added").
			Group("t.source_id,"+titleGroup).Scan(&latest).Error == nil {
			type key struct {
				source uint
				g      string
			}
			byGroup := map[key]int64{}
			for _, l := range latest {
				byGroup[key{l.SourceID, l.G}] = l.Added
			}
			for _, a := range anchors {
				added[a.ID] = byGroup[key{a.SourceID, a.G}]
			}
		}
	}
	var rows []Item
	for _, a := range anchors {
		if it, ok := byID[a.ID]; ok {
			rows = append(rows, it)
		}
	}
	views, err := b.presentItems(rows)
	if err != nil || len(views) != len(rows) {
		return nil
	}
	// The TV movie list shows the local copy when a source prefers it.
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
	keep := b.properArt(ctx, rows, views)
	out := make([]ScreensaverTitle, 0, screensaverPerKind)
	for i, v := range views {
		if !keep[i] {
			continue
		}
		if len(out) == screensaverPerKind {
			break
		}
		overview := v.Description
		if runes := []rune(overview); len(runes) > 420 {
			overview = string(runes[:420]) + "…"
		}
		t := ScreensaverTitle{ID: tvID(v.ID), Type: "movie", Title: v.Title, Overview: overview, Year: v.Year, TMDB: v.TMDB,
			Rating: v.Rating, Added: v.Added, Poster: v.Poster, Backdrop: v.Banner, Logo: v.Logo}
		if v.Genres != "" {
			t.Genres = names(v.Genres)
		}
		if series {
			t.Type = "series"
			t.ID++
			if a := added[v.ID]; a > 0 {
				t.Added = a
			}
		} else if id := matches[v.ID]; id != 0 {
			t.ID, t.Local = id, true
		}
		out = append(out, t)
	}
	return out
}
