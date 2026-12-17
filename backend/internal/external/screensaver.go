package external

import (
	"context"
	"sort"
	"sync"
	"time"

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
	// What competes for the TV Top 10: the best rated and newest (titles the
	// household has played are left out of both lists).
	Trending []ScreensaverTitle
	// Titles the household has played on the ISP, so the handler leaves
	// their library and TMDB copies out too.
	Played []PlayedTitle
}

// Per kind (movies, series) and list. The screen saver runs for hours, so the
// lists are long; the handler mixes them with the library and Coming Soon.
const screensaverPerKind = 40

// The feed is kept this long (a minute when artwork checks were cut short,
// so the titles still being checked join soon).
const (
	screensaverFeedTTL  = 10 * time.Minute
	screensaverRetryTTL = time.Minute
)

type screensaverCache struct {
	mu    sync.Mutex
	until time.Time
	feed  ScreensaverFeed
}

// screensaver lists the ISP titles for the TV screen saver from the same
// selection as the TV feed: published, TV-visible, online sources and titles
// with artwork, keeping only titles whose poster and backdrop pass the
// screen saver's artwork rule (screensaver_art.go). Any error leaves that
// part out.
func (b tvBridge) screensaver(c *gin.Context) ScreensaverFeed {
	b.saver.mu.Lock()
	defer b.saver.mu.Unlock()
	if time.Now().Before(b.saver.until) {
		return b.saver.feed
	}
	feed, complete := b.buildScreensaver(c.Request.Context())
	ttl := screensaverFeedTTL
	if !complete {
		ttl = screensaverRetryTTL
	}
	b.saver.until, b.saver.feed = time.Now().Add(ttl), feed
	return feed
}

func (b tvBridge) buildScreensaver(ctx context.Context) (ScreensaverFeed, bool) {
	var feed ScreensaverFeed
	complete := true
	var newMovies, newSeries, hotMovies, hotSeries []ScreensaverTitle
	for _, series := range []bool{false, true} {
		// Recently played and continue-watching titles stay off the screen saver.
		played, titles := b.playedGroups(ctx, series)
		feed.Played = append(feed.Played, titles...)
		fresh, err := b.newestAnchors(ctx, series, screensaverPerKind*screensaverArtPool+len(played))
		fresh = unplayed(fresh, played)
		if err == nil {
			titles, done := b.screensaverTitles(ctx, fresh, series)
			complete = complete && done
			if series {
				newSeries = titles
			} else {
				newMovies = titles
			}
		}
		hot, err := b.chartAnchors(ctx, series)
		hot = unplayed(hot, played)
		if err == nil {
			if len(hot) > screensaverPerKind*screensaverArtPool {
				hot = hot[:screensaverPerKind*screensaverArtPool]
			}
			titles, done := b.screensaverTitles(ctx, hot, series)
			complete = complete && done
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
	return feed, complete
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
// complete is false when artwork checks ran out of time.
func (b tvBridge) screensaverTitles(ctx context.Context, anchors []chartAnchor, series bool) (_ []ScreensaverTitle, complete bool) {
	if len(anchors) == 0 {
		return nil, true
	}
	ids := make([]uint, 0, len(anchors))
	for _, a := range anchors {
		ids = append(ids, a.ID)
	}
	var items []Item
	if b.db.WithContext(ctx).Where("id IN ?", ids).Find(&items).Error != nil {
		return nil, true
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
	// Name, poster, backdrop and logo of a slide must be one title's: drop
	// automatic TMDB matches that disagree with the row (screensaver_match.go).
	rows, tmdbPoster := b.screensaverRows(rows, series)
	views, err := b.presentItems(rows)
	if err != nil || len(views) != len(rows) {
		return nil, true
	}
	for i := range views {
		// The TMDB poster of a trusted match loads more reliably than the
		// ISP's copy, which is fetched from the ISP on every view.
		if tmdbPoster[i] != "" {
			views[i].Poster = "https://image.tmdb.org/t/p/w342" + tmdbPoster[i]
		}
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
	keep, complete := b.properArt(ctx, rows, views)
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
	return out, complete
}
