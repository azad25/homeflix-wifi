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

	"homeflix-backend/internal/models"
	"homeflix-backend/internal/services"
	"homeflix-backend/internal/services/screensaver"
)

// GET /api/pause/feed — what the web player's pause screen shows
// (docs/PAUSE_SCREEN.md): a slider of the newest titles and rows of cards,
// each title with a badge that says what is new about it.
//
//   - HomeFlix: films that really arrived in the last pauseFilmDays and
//     series that got an episode in the last pauseSeriesDays (by when the
//     file really arrived, services.AddedAt).
//   - TMDB: films in theaters and series that started this month, series
//     with new episodes this week, and new titles trending now (no
//     animation or anime), when the library doesn't have them.
//
// A title appears once (library first, then TMDB). Slides need a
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
	// library | tmdb, and the words for where it plays.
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
	until time.Time
	feed  pauseFeed
}

// GetPauseFeed serves the pause screen's titles.
func GetPauseFeed(media *services.MediaService, tmdb *services.TMDBService) gin.HandlerFunc {
	return func(c *gin.Context) {
		pauseCache.mu.Lock()
		defer pauseCache.mu.Unlock()
		if time.Now().After(pauseCache.until) {
			pauseCache.feed = buildPauseFeed(media, tmdb, time.Now())
			pauseCache.until = time.Now().Add(pauseTTL)
		}
		c.Header("Cache-Control", "private, no-store")
		c.JSON(http.StatusOK, pauseCache.feed)
	}
}

func buildPauseFeed(media *services.MediaService, tmdb *services.TMDBService, now time.Time) pauseFeed {
	var libFilms, libSeries []screensaver.Item
	if media != nil && media.DBManager != nil {
		_ = media.DBManager.WithReadOnly(func(db *gorm.DB) error {
			libFilms = recentPauseFilms(db, now.AddDate(0, 0, -pauseFilmDays))
			libSeries = newEpisodePauseSeries(db, now.AddDate(0, 0, -pauseSeriesDays))
			return nil
		})
	}
	var month, fresh []screensaver.Item
	if tmdb != nil {
		lists := freshSaverLists(tmdb, prefsFromCounts(saverGenreCounts(media)))
		month, fresh = lists.Month, lists.Fresh
	}

	// Each title once: library, then TMDB.
	lists := dedupePause(libFilms, libSeries, month, fresh)
	libFilms, libSeries, month, fresh = lists[0], lists[1], lists[2], lists[3]

	view := func(l []screensaver.Item, source string) []PauseItem {
		out := make([]PauseItem, 0, len(l))
		for _, it := range l {
			out = append(out, pauseView(it, source, now))
		}
		return out
	}
	library := view(append(append([]screensaver.Item{}, libFilms...), libSeries...), "library")
	sort.SliceStable(library, func(i, j int) bool { return library[i].AddedAt > library[j].AddedAt })
	tmdbItems := takeTurnsPause(view(month, "tmdb"), view(fresh, "tmdb"))

	var feed pauseFeed
	// Latest everywhere: the two take turns, newest of each first.
	latest := takeTurnsPause(library, tmdbItems)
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

// recentPauseFilms are the films that really arrived since then, newest
// first, with art to show and their real arrival time as added_at.
func recentPauseFilms(db *gorm.DB, since time.Time) []screensaver.Item {
	var rows []models.Media
	if db.Preload("Genres").Where("type = ? AND adult = ? AND created_at >= ?", "movie", false, since).
		Order("created_at DESC, id DESC").Limit(pauseRowMax*3).Find(&rows).Error != nil {
		return nil
	}
	type film struct {
		m     models.Media
		added time.Time
	}
	var films []film
	for _, m := range rows {
		if strings.TrimSpace(m.Title) == "" {
			continue
		}
		if added := services.AddedAt(m.FilePath, m.CreatedAt); !added.Before(since) {
			films = append(films, film{m, added})
		}
	}
	sort.SliceStable(films, func(i, j int) bool { return films[i].added.After(films[j].added) })
	var items []screensaver.Item
	for _, f := range films {
		if len(items) == pauseRowMax {
			break
		}
		it := screensaverArrival(f.m)
		it.AddedAt = f.added.UTC().Format(time.RFC3339)
		// TMDB art belongs to the film's own TMDB entry; files are the fallback.
		if strings.HasPrefix(f.m.PosterPath, "https://image.tmdb.org/") {
			it.PosterURL = f.m.PosterPath
		}
		switch {
		case strings.HasPrefix(f.m.TMDBBackdropURL, "https://image.tmdb.org/"):
			it.BackdropURL = f.m.TMDBBackdropURL
		case strings.TrimSpace(f.m.BackdropPath) == "":
			it.BackdropURL = ""
		}
		items = append(items, it)
	}
	return items
}

// newEpisodePauseSeries are the series with an episode that really arrived
// since then, by their newest episode; added_at is that episode's arrival.
func newEpisodePauseSeries(db *gorm.DB, since time.Time) []screensaver.Item {
	var eps []models.Media
	if db.Model(&models.Media{}).Select("id, series_id, file_path, created_at").
		Where("series_id IS NOT NULL AND series_id > 0 AND created_at >= ?", since).
		Order("created_at DESC").Limit(2000).Find(&eps).Error != nil {
		return nil
	}
	newest := map[uint]time.Time{}
	checked := map[uint]int{}
	for _, e := range eps {
		id := *e.SeriesID
		if checked[id] >= 3 {
			continue
		}
		checked[id]++
		if added := services.AddedAt(e.FilePath, e.CreatedAt); !added.Before(since) && added.After(newest[id]) {
			newest[id] = added
		}
	}
	if len(newest) == 0 {
		return nil
	}
	ids := make([]uint, 0, len(newest))
	for id := range newest {
		ids = append(ids, id)
	}
	var rows []models.Series
	if db.Preload("Genres").Where("id IN ?", ids).Find(&rows).Error != nil {
		return nil
	}
	sort.SliceStable(rows, func(i, j int) bool { return newest[rows[i].ID].After(newest[rows[j].ID]) })
	var items []screensaver.Item
	for _, s := range rows {
		if len(items) == pauseRowMax {
			break
		}
		title := strings.TrimSpace(s.Title)
		if title == "" {
			continue
		}
		id := strconv.FormatUint(uint64(s.ID), 10)
		it := screensaver.Item{
			Key: "series:" + id, Kind: screensaver.KindNew, MediaType: "tv", MediaID: s.ID, TMDBID: s.TMDBID,
			Title: title, Overview: strings.TrimSpace(s.Description), Year: s.Year, Rating: float64(s.Rating),
			Genres: firstN(s.GenreNames, 3), AddedAt: newest[s.ID].UTC().Format(time.RFC3339),
			PosterURL: "/api/series/" + id + "/poster", BackdropURL: "/api/series/" + id + "/backdrop",
		}
		if strings.HasPrefix(s.TMDBPosterURL, "https://image.tmdb.org/") && strings.HasPrefix(s.TMDBBackdropURL, "https://image.tmdb.org/") {
			it.PosterURL, it.BackdropURL = s.TMDBPosterURL, s.TMDBBackdropURL
		}
		if strings.TrimSpace(s.LogoPath) != "" {
			it.LogoURL = "/api/series/" + id + "/logo"
		}
		items = append(items, it)
	}
	return items
}

// dedupePause keeps each title once, in the first list that has it: the
// same key, the same TMDB title, or the same title, year and type.
func dedupePause(lists ...[]screensaver.Item) [][]screensaver.Item {
	seen := map[string]bool{}
	out := make([][]screensaver.Item, len(lists))
	for i, l := range lists {
		for _, it := range l {
			ids := []string{"key:" + it.Key}
			if it.TMDBID > 0 {
				ids = append(ids, it.MediaType+":tmdb:"+strconv.Itoa(it.TMDBID))
			}
			if t := strings.ToLower(strings.Join(strings.Fields(it.Title), " ")); t != "" && it.Year > 0 {
				ids = append(ids, it.MediaType+":"+t+":"+strconv.Itoa(it.Year))
			}
			dup := false
			for _, id := range ids {
				dup = dup || seen[id]
			}
			if dup {
				continue
			}
			for _, id := range ids {
				seen[id] = true
			}
			out[i] = append(out[i], it)
		}
	}
	return out
}
