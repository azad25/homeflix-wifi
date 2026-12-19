package handlers

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"homeflix-backend/internal/external"
	"homeflix-backend/internal/services"
	"homeflix-backend/internal/services/screensaver"
)

// GET /api/pause/feed?isp=1 — what the web player's pause screen shows
// (docs/PAUSE_SCREEN.md): a slider of the newest titles and rows of cards,
// each title with a badge that says what is new about it.
//
//   - ISP (with isp=1, when the ISP catalog is set up): the newest films by
//     when they were added, and the series with the newest episodes.
//   - HomeFlix: films that really arrived in the last pauseFilmDays and
//     series that got an episode in the last pauseSeriesDays (by when the
//     file really arrived, services.AddedAt).
//   - TMDB: films in theaters and series that started this month, series
//     with new episodes this week, and new titles trending now (no
//     animation or anime), when the library and the ISP don't have them.
//
// A title appears once (ISP, then library, then TMDB). Slides need a
// backdrop and get the title's logo where one is known; the page shows the
// title text otherwise.
const (
	pauseFilmDays   = 45
	pauseSeriesDays = 21
	pauseSlides     = 8
	pauseRowMax     = 20
	pauseTTL        = 5 * time.Minute
	pauseLogoBudget = 2500 * time.Millisecond
)

// PauseItem is one title on the pause screen.
type PauseItem struct {
	Key      string   `json:"key"`
	Type     string   `json:"type"` // movie | series
	ID       uint     `json:"id,omitempty"`
	TMDBID   int      `json:"tmdb_id,omitempty"`
	Title    string   `json:"title"`
	Year     int      `json:"year,omitempty"`
	Rating   float64  `json:"rating,omitempty"`
	Genres   []string `json:"genres"`
	Overview string   `json:"overview,omitempty"`
	Poster   string   `json:"poster,omitempty"`
	Backdrop string   `json:"backdrop,omitempty"`
	Logo     string   `json:"logo,omitempty"`
	Href     string   `json:"href"`
	// library | isp | tmdb, and the words for where it plays.
	Source      string `json:"source"`
	SourceLabel string `json:"source_label,omitempty"`
	// What is new about it ("JUST ADDED", "NEW EPISODES", "IN THEATERS"...),
	// its colour (red, amber, blue, green, neutral) and a line on when.
	Badge     string `json:"badge"`
	BadgeTone string `json:"badge_tone"`
	Note      string `json:"note,omitempty"`
	AddedAt   string `json:"added_at,omitempty"`
	Released  string `json:"released,omitempty"`
}

// PauseRow is one row of cards.
type PauseRow struct {
	ID    string      `json:"id"`
	Title string      `json:"title"`
	Items []PauseItem `json:"items"`
}

type pauseFeed struct {
	Slides []PauseItem `json:"slides"`
	Rows   []PauseRow  `json:"rows"`
}

var pauseCache struct {
	mu    sync.Mutex
	until map[bool]time.Time
	feed  map[bool]pauseFeed
}

// GetPauseFeed serves the pause screen's titles. isp may be nil.
func GetPauseFeed(media *services.MediaService, tmdb *services.TMDBService, isp external.Suggestions) gin.HandlerFunc {
	return func(c *gin.Context) {
		withISP := isp != nil && c.Query("isp") == "1"
		pauseCache.mu.Lock()
		defer pauseCache.mu.Unlock()
		if pauseCache.until == nil {
			pauseCache.until, pauseCache.feed = map[bool]time.Time{}, map[bool]pauseFeed{}
		}
		if time.Now().After(pauseCache.until[withISP]) {
			var titles []external.Suggestion
			if withISP {
				titles = isp(c)
			}
			pauseCache.feed[withISP] = buildPauseFeed(media, tmdb, titles, time.Now())
			pauseCache.until[withISP] = time.Now().Add(pauseTTL)
		}
		c.Header("Cache-Control", "private, no-store")
		c.JSON(http.StatusOK, pauseCache.feed[withISP])
	}
}

func buildPauseFeed(media *services.MediaService, tmdb *services.TMDBService, ispTitles []external.Suggestion, now time.Time) pauseFeed {
	ispFilms, ispSeries := pauseISP(ispTitles, now)

	var libFilms, libSeries []screensaver.Item
	if media != nil && media.DBManager != nil {
		_ = media.DBManager.WithReadOnly(func(db *gorm.DB) error {
			libFilms = recentSaverFilms(db, now.AddDate(0, 0, -pauseFilmDays))
			libSeries = newEpisodeSaverSeries(db, now.AddDate(0, 0, -pauseSeriesDays))
			return nil
		})
	}
	var month, fresh []screensaver.Item
	if tmdb != nil {
		lists := freshSaverLists(tmdb, prefsFromCounts(saverGenreCounts(media)))
		month, fresh = lists.Month, lists.Fresh
	}

	// Each title once: ISP, then library, then TMDB. (The screen saver keeps
	// a TMDB new-season slide next to the library's series; here one card
	// per title is enough.)
	month, fresh = asNew(month), asNew(fresh)
	lists := dedupeSaverLists(ispFilms, ispSeries, libFilms, libSeries, month, fresh)
	ispFilms, ispSeries, libFilms, libSeries, month, fresh = lists[0], lists[1], lists[2], lists[3], lists[4], lists[5]

	view := func(l []screensaver.Item, source string) []PauseItem {
		out := make([]PauseItem, 0, len(l))
		for _, it := range l {
			out = append(out, pauseView(it, source, now))
		}
		return out
	}
	isp := takeTurnsPause(view(ispFilms, "isp"), view(ispSeries, "isp"))
	library := view(append(append([]screensaver.Item{}, libFilms...), libSeries...), "library")
	sort.SliceStable(library, func(i, j int) bool { return library[i].AddedAt > library[j].AddedAt })
	tmdbItems := takeTurnsPause(view(month, "tmdb"), view(fresh, "tmdb"))

	var feed pauseFeed
	// Latest everywhere: the three take turns, newest of each first.
	latest := takeTurnsPause(isp, library, tmdbItems)
	for _, it := range latest {
		if len(feed.Slides) == pauseSlides {
			break
		}
		if it.Backdrop != "" {
			feed.Slides = append(feed.Slides, it)
		}
	}
	addLogos(tmdb, feed.Slides)

	add := func(id, title string, items []PauseItem) {
		if len(items) > pauseRowMax {
			items = items[:pauseRowMax]
		}
		if len(items) > 0 {
			feed.Rows = append(feed.Rows, PauseRow{ID: id, Title: title, Items: items})
		}
	}
	add("latest", "Latest", latest)
	add("isp", "New on ISP", isp)
	add("library", "New on HomeFlix", library)
	add("theaters", "In theaters & new", tmdbItems)
	if feed.Slides == nil {
		feed.Slides = []PauseItem{}
	}
	if feed.Rows == nil {
		feed.Rows = []PauseRow{}
	}
	return feed
}

func asNew(l []screensaver.Item) []screensaver.Item {
	out := make([]screensaver.Item, len(l))
	for i, it := range l {
		it.Kind = screensaver.KindNew
		out[i] = it
	}
	return out
}

// pauseISP turns the ISP catalog's web titles into slides: films that were
// added in the last pauseFilmDays, newest first, and the series with the
// newest episodes (the catalog lists those first).
func pauseISP(titles []external.Suggestion, now time.Time) (films, series []screensaver.Item) {
	since := now.AddDate(0, 0, -pauseFilmDays).Unix()
	var movies []external.Suggestion
	for _, t := range titles {
		if t.HistoryOnly || strings.TrimSpace(t.Title) == "" || t.Poster == "" {
			continue
		}
		switch t.Type {
		case "movie":
			if t.Added >= since {
				movies = append(movies, t)
			}
		case "series":
			if len(series) < pauseRowMax {
				series = append(series, pauseISPItem(t))
			}
		}
	}
	sort.SliceStable(movies, func(i, j int) bool { return movies[i].Added > movies[j].Added })
	for _, t := range movies {
		if len(films) == pauseRowMax {
			break
		}
		films = append(films, pauseISPItem(t))
	}
	return films, series
}

func pauseISPItem(t external.Suggestion) screensaver.Item {
	mediaType := "movie"
	if t.Type == "series" {
		mediaType = "tv"
	}
	it := screensaver.Item{
		Key: "isp:" + strconv.FormatUint(uint64(t.ID), 10), Kind: screensaver.KindNew, MediaType: mediaType, MediaID: t.ID,
		TMDBID: t.TMDB, Title: strings.TrimSpace(t.Title), Year: t.Year, Rating: t.Rating, Genres: firstN(t.Genres, 3),
		PosterURL: t.Poster, BackdropURL: t.Backdrop, LogoURL: t.Logo, ReleaseDate: t.Date, ISP: true,
		// The page the ISP title opens on (a regular HomeFlix page through its virtual ID).
		VideoURL: t.Href,
	}
	if it.BackdropURL == "" {
		it.BackdropURL = t.Poster
	}
	if t.Added > 0 {
		it.AddedAt = time.Unix(t.Added, 0).UTC().Format(time.RFC3339)
	}
	return it
}

// pauseView is a slide with its link, source and badge.
func pauseView(it screensaver.Item, source string, now time.Time) PauseItem {
	v := PauseItem{
		Key: it.Key, Type: "movie", ID: it.MediaID, TMDBID: it.TMDBID, Title: it.Title, Year: it.Year, Rating: it.Rating,
		Genres: it.Genres, Overview: it.Overview, Poster: it.PosterURL, Backdrop: it.BackdropURL, Logo: it.LogoURL,
		Source: source, AddedAt: it.AddedAt, Released: it.ReleaseDate,
	}
	if it.MediaType == "tv" {
		v.Type = "series"
	}
	if v.Genres == nil {
		v.Genres = []string{}
	}
	added, _ := time.Parse(time.RFC3339, it.AddedAt)
	released, _ := time.Parse("2006-01-02", firstN10(it.ReleaseDate))
	switch source {
	case "isp":
		v.Href, v.SourceLabel = it.VideoURL, "ISP"
		if v.Type == "series" {
			v.Badge, v.BadgeTone = "NEW EPISODES", "blue"
			if !released.IsZero() && now.Sub(released) <= 60*24*time.Hour {
				v.Badge = "NEW SERIES"
			}
		} else {
			v.Badge, v.BadgeTone, v.Note = addedBadge(added, released, now)
		}
	case "library":
		v.SourceLabel = "HomeFlix"
		if v.Type == "series" {
			v.Href = fmt.Sprintf("/tv-series/%d", it.MediaID)
			v.Badge, v.BadgeTone, v.Note = "NEW EPISODES", "blue", addedNote("New episode", added, now)
		} else {
			v.Href = fmt.Sprintf("/movie/%d", it.MediaID)
			v.Badge, v.BadgeTone, v.Note = addedBadge(added, time.Time{}, now)
			if it.Year >= now.Year()-1 && v.Badge == "RECENTLY ADDED" {
				v.Badge, v.BadgeTone = "NEW RELEASE", "red"
			}
		}
	default: // tmdb
		kind := "movie"
		if v.Type == "series" {
			kind = "tv"
		}
		v.Href = fmt.Sprintf("/tmdb-movie/%d?type=%s", it.TMDBID, kind)
		v.ID = 0
		switch {
		case v.Type == "series" && it.ReleaseLabel == "New Episodes":
			v.Badge, v.BadgeTone, v.Note = "NEW EPISODES", "blue", "This week"
		case v.Type == "series" && !released.IsZero() && now.Sub(released) <= saverMonthDays*24*time.Hour:
			v.Badge, v.BadgeTone, v.Note = "NEW SERIES", "blue", "Started "+shortDay(released, now)
		case v.Type == "movie" && !released.IsZero() && now.Sub(released) <= saverMonthDays*24*time.Hour:
			v.Badge, v.BadgeTone, v.Note = "IN THEATERS", "amber", "Out "+shortDay(released, now)
		case !released.IsZero() && now.Sub(released) <= 120*24*time.Hour:
			v.Badge, v.BadgeTone, v.Note = "JUST RELEASED", "amber", shortDay(released, now)
		default:
			v.Badge, v.BadgeTone = "TRENDING", "green"
		}
	}
	return v
}

// addedBadge: just added (two days), a new release (out in the last 120
// days) or recently added, with when it was added.
func addedBadge(added, released time.Time, now time.Time) (badge, tone, note string) {
	note = addedNote("Added", added, now)
	switch {
	case !added.IsZero() && now.Sub(added) <= 48*time.Hour:
		return "JUST ADDED", "red", note
	case !released.IsZero() && now.Sub(released) >= 0 && now.Sub(released) <= 120*24*time.Hour:
		return "NEW RELEASE", "red", note
	default:
		return "RECENTLY ADDED", "neutral", note
	}
}

// addedNote: "Added today", "Added yesterday", "Added 4 days ago", "Added Dec 2".
func addedNote(prefix string, added, now time.Time) string {
	if added.IsZero() {
		return ""
	}
	y1, m1, d1 := now.Local().Date()
	y2, m2, d2 := added.Local().Date()
	days := int(time.Date(y1, m1, d1, 0, 0, 0, 0, time.UTC).Sub(time.Date(y2, m2, d2, 0, 0, 0, 0, time.UTC)).Hours() / 24)
	switch {
	case days <= 0:
		return prefix + " today"
	case days == 1:
		return prefix + " yesterday"
	case days < 14:
		return fmt.Sprintf("%s %d days ago", prefix, days)
	default:
		return prefix + " " + shortDay(added, now)
	}
}

// shortDay: "Dec 2", or "Dec 2, 2025" in another year.
func shortDay(t, now time.Time) string {
	if t.Year() == now.Year() {
		return t.Format("Jan 2")
	}
	return t.Format("Jan 2, 2006")
}

func firstN10(s string) string {
	if len(s) > 10 {
		return s[:10]
	}
	return s
}

// takeTurnsPause takes one title from each list in turn.
func takeTurnsPause(lists ...[]PauseItem) []PauseItem {
	var out []PauseItem
	for i := 0; ; i++ {
		added := false
		for _, l := range lists {
			if i < len(l) {
				out = append(out, l[i])
				added = true
			}
		}
		if !added {
			return out
		}
	}
}

// addLogos looks up TMDB logos for slides that have none, all at once and
// within pauseLogoBudget (TMDB answers are cached for a day).
func addLogos(tmdb *services.TMDBService, slides []PauseItem) {
	if tmdb == nil {
		return
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	logos := map[int]string{}
	for i, s := range slides {
		if s.Logo != "" || s.TMDBID <= 0 {
			continue
		}
		kind := "movie"
		if s.Type == "series" {
			kind = "tv"
		}
		wg.Add(1)
		go func(i int, kind string, id int) {
			defer wg.Done()
			if logo, err := tmdb.Logo(kind, id); err == nil && logo != "" {
				mu.Lock()
				logos[i] = logo
				mu.Unlock()
			}
		}(i, kind, s.TMDBID)
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(pauseLogoBudget):
	}
	mu.Lock()
	defer mu.Unlock()
	for i, logo := range logos {
		slides[i].Logo = logo
	}
}
