package handlers

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"homeflix-backend/internal/external"
	"homeflix-backend/internal/models"
	"homeflix-backend/internal/services"
	"homeflix-backend/internal/services/screensaver"
)

// The screen saver can run for hours, so it draws from every list the server
// has. These are the library's lists; the ISP catalog and Coming Soon add
// theirs in GetScreensaver. Each list is built once every few minutes.
const (
	saverPoolTTL    = 10 * time.Minute
	saverRecent     = 80 // newest additions
	saverRated      = 60 // best rated
	saverWatched    = 60 // played lately, then most played
	saverPerGenre   = 6  // best rated of each genre
	saverDiscover   = 80 // a fresh random sample of the rest
	saverSeries     = 40 // newest series, and as many best rated
	saverTMDBBudget = 2 * time.Second
)

// TMDB lists used to find what is trending in the library, and the one used
// for upcoming films the library doesn't have yet.
var saverTrendingShelves = []string{"trending-movies", "popular-movies", "trending-tv", "popular-tv"}

const saverUpcomingShelf = "upcoming"

// saverLists are the library's slides, by list, highest priority first.
type saverLists struct {
	Watched, Trending, Recent, Rated, Genres, Discover, Series, Upcoming []screensaver.Item
}

func (l saverLists) all() [][]screensaver.Item {
	return [][]screensaver.Item{l.Watched, l.Trending, l.Recent, l.Rated, l.Genres, l.Discover, l.Series}
}

var saverPool struct {
	mu    sync.Mutex
	until time.Time
	lists saverLists
}

// librarySaverLists returns the library's lists, built at most every
// saverPoolTTL.
func librarySaverLists(media *services.MediaService, tmdb *services.TMDBService) saverLists {
	saverPool.mu.Lock()
	defer saverPool.mu.Unlock()
	if time.Now().Before(saverPool.until) {
		return saverPool.lists
	}
	saverPool.lists = buildSaverLists(media, tmdb)
	saverPool.until = time.Now().Add(saverPoolTTL)
	return saverPool.lists
}

func buildSaverLists(media *services.MediaService, tmdb *services.TMDBService) saverLists {
	var out saverLists
	var trendingIDs []tmdbRef
	trendingIDs, out.Upcoming = tmdbSaverShelves(tmdb)
	if media == nil || media.DBManager == nil {
		return out
	}
	_ = media.DBManager.WithReadOnly(func(db *gorm.DB) error {
		movies := func(q *gorm.DB) []screensaver.Item {
			var rows []models.Media
			if q.Preload("Genres").Find(&rows).Error != nil {
				return nil
			}
			var items []screensaver.Item
			for _, m := range rows {
				if it, ok := movieSaverSlide(m); ok {
					items = append(items, it)
				}
			}
			return items
		}
		series := func(q *gorm.DB) []screensaver.Item {
			var rows []models.Series
			if q.Preload("Genres").Find(&rows).Error != nil {
				return nil
			}
			var items []screensaver.Item
			for _, s := range rows {
				if it, ok := seriesSaverSlide(s); ok {
					items = append(items, it)
				}
			}
			return items
		}
		film := func() *gorm.DB { return db.Model(&models.Media{}).Where("type = ? AND adult = ?", "movie", false) }
		byIDs := func(ids []uint) []screensaver.Item {
			if len(ids) == 0 {
				return nil
			}
			found := movies(film().Where("id IN ?", ids))
			return inOrder(found, ids, "new:")
		}

		// Played lately (continue watching and recently watched), then most played.
		var played []uint
		var progress []struct {
			MediaID  uint
			SeriesID *uint
		}
		db.Model(&models.PlaybackProgress{}).
			Joins("JOIN media ON media.id = playback_progresses.media_id").
			Select("playback_progresses.media_id AS media_id, media.series_id AS series_id").
			Group("playback_progresses.media_id, media.series_id").
			Order("MAX(playback_progresses.last_watched) DESC").Limit(saverWatched * 2).Scan(&progress)
		var watchedSeries []uint
		seenSeries := map[uint]bool{}
		for _, p := range progress {
			if p.SeriesID != nil && *p.SeriesID > 0 {
				if !seenSeries[*p.SeriesID] {
					seenSeries[*p.SeriesID] = true
					watchedSeries = append(watchedSeries, *p.SeriesID)
				}
				continue
			}
			played = append(played, p.MediaID)
		}
		var recent []uint
		db.Model(&models.RecentlyWatched{}).Group("media_id").Order("MAX(watched_at) DESC").Limit(saverWatched).Pluck("media_id", &recent)
		played = append(played, recent...)
		var most []uint
		film().Where("view_count > 0").Order("view_count DESC, id DESC").Limit(saverWatched).Pluck("id", &most)
		played = append(played, most...)
		out.Watched = byIDs(uniqueIDs(played, saverWatched))
		if len(watchedSeries) > 0 {
			found := series(db.Model(&models.Series{}).Where("id IN ?", watchedSeries))
			out.Watched = append(out.Watched, inOrder(found, watchedSeries, "series:")...)
		}

		// TMDB's trending and popular titles the library has.
		if len(trendingIDs) > 0 {
			var movieIDs, tvIDs []int
			for _, t := range trendingIDs {
				if t.tv {
					tvIDs = append(tvIDs, t.id)
				} else {
					movieIDs = append(movieIDs, t.id)
				}
			}
			if len(movieIDs) > 0 {
				out.Trending = movies(film().Where("tmdb_id IN ?", movieIDs).Order("popularity DESC, id DESC"))
			}
			if len(tvIDs) > 0 {
				out.Trending = append(out.Trending, series(db.Model(&models.Series{}).Where("tmdb_id IN ?", tvIDs).Order("id DESC"))...)
			}
		}

		out.Recent = movies(film().Order("created_at DESC, id DESC").Limit(saverRecent))
		out.Rated = movies(film().Where("rating > 0").Order("rating DESC, view_count DESC, id DESC").Limit(saverRated))

		// The best rated films of every genre, so no genre is left out.
		var genreIDs []uint
		db.Raw(`SELECT media_id FROM (
			SELECT mg.media_id AS media_id, ROW_NUMBER() OVER (PARTITION BY mg.genre_id ORDER BY m.rating DESC, m.id DESC) AS rn
			FROM media_genres mg JOIN media m ON m.id = mg.media_id
			WHERE m.type = 'movie' AND NOT m.adult AND m.deleted_at IS NULL
		) WHERE rn <= ?`, saverPerGenre).Scan(&genreIDs)
		out.Genres = byIDs(uniqueIDs(genreIDs, 0))

		// A new random sample every time the lists are rebuilt.
		out.Discover = movies(film().Order("RANDOM()").Limit(saverDiscover))

		out.Series = series(db.Model(&models.Series{}).Order("created_at DESC, id DESC").Limit(saverSeries))
		out.Series = append(out.Series, series(db.Model(&models.Series{}).Where("rating > 0").Order("rating DESC, id DESC").Limit(saverSeries))...)
		return nil
	})
	return out
}

type tmdbRef struct {
	id int
	tv bool
}

// tmdbSaverShelves reads TMDB's trending and popular lists (for the titles the
// library has) and its upcoming films. TMDB answers are cached for hours; a
// list that doesn't answer within the budget is skipped this time.
func tmdbSaverShelves(tmdb *services.TMDBService) ([]tmdbRef, []screensaver.Item) {
	if tmdb == nil {
		return nil, nil
	}
	type result struct {
		name  string
		items []services.ShelfItem
	}
	names := append(append([]string{}, saverTrendingShelves...), saverUpcomingShelf)
	done := make(chan result, len(names)+1)
	for _, name := range names {
		go func(name string) {
			items, _, _ := tmdb.Shelf(name, 1)
			done <- result{name, items}
		}(name)
	}
	var refs []tmdbRef
	var upcoming []screensaver.Item
	timeout := time.After(saverTMDBBudget)
	today := time.Now().Format("2006-01-02")
	for range names {
		select {
		case r := <-done:
			for _, it := range r.items {
				if r.name != saverUpcomingShelf {
					refs = append(refs, tmdbRef{it.ID, it.MediaType == "tv"})
					continue
				}
				if it.MediaType != "movie" || it.Date <= today || len(it.Date) < 10 {
					continue
				}
				if slide, ok := upcomingSaverSlide(it); ok {
					upcoming = append(upcoming, slide)
				}
			}
		case <-timeout:
			return refs, upcoming
		}
	}
	return refs, upcoming
}

// movieSaverSlide is a library film as a slide, when its art passes the
// screen saver's artwork rule (see external.ArtFileOK).
func movieSaverSlide(m models.Media) (screensaver.Item, bool) {
	if m.Adult || strings.TrimSpace(m.Title) == "" {
		return screensaver.Item{}, false
	}
	it := screensaverArrival(m)
	switch {
	case m.BackdropPath != "" && external.ArtFileOK(m.BackdropPath, false):
		it.BackdropURL = fmt.Sprintf("/api/backdrops/%d", m.ID)
	case external.IsTMDBImage(m.TMDBBackdropURL):
		it.BackdropURL = m.TMDBBackdropURL
	default:
		return it, false
	}
	switch {
	case external.IsTMDBImage(m.PosterPath):
		it.PosterURL = m.PosterPath
	case localArt(m.PosterPath, true):
		it.PosterURL = fmt.Sprintf("/api/posters/%d", m.ID)
	default:
		return it, false
	}
	return it, true
}

// seriesSaverSlide is a library series as a slide (same artwork rule).
func seriesSaverSlide(s models.Series) (screensaver.Item, bool) {
	title := strings.TrimSpace(s.Title)
	if title == "" {
		return screensaver.Item{}, false
	}
	id := strconv.FormatUint(uint64(s.ID), 10)
	it := screensaver.Item{
		Key: "series:" + id, Kind: screensaver.KindNew, MediaType: "tv", MediaID: s.ID, TMDBID: s.TMDBID,
		Title: title, Overview: strings.TrimSpace(s.Description), Year: s.Year, Rating: float64(s.Rating),
		Genres: firstN(s.GenreNames, 3),
	}
	if !s.CreatedAt.IsZero() {
		it.AddedAt = s.CreatedAt.UTC().Format(time.RFC3339)
	}
	sanitized := sanitizeSeriesFilename(s.Title)
	fallback := []string{fmt.Sprintf("tv_%d_%s.jpg", s.ID, sanitized), fmt.Sprintf("tv_%d.jpg", s.ID)}
	if path, ok := resolveSeriesAssetPath(s.BackdropPath, "backdrops", fallback); ok && external.ArtFileOK(path, false) {
		it.BackdropURL = "/api/series/" + id + "/backdrop"
	} else if external.IsTMDBImage(s.TMDBBackdropURL) {
		it.BackdropURL = s.TMDBBackdropURL
	} else {
		return it, false
	}
	if localArt(s.PosterPath, true) {
		it.PosterURL = "/api/series/" + id + "/poster"
	} else if external.IsTMDBImage(s.TMDBPosterURL) {
		it.PosterURL = s.TMDBPosterURL
	} else {
		return it, false
	}
	if strings.TrimSpace(s.LogoPath) != "" {
		it.LogoURL = "/api/series/" + id + "/logo"
	}
	return it, true
}

// upcomingSaverSlide is a film TMDB lists as upcoming, as a Coming Soon slide.
func upcomingSaverSlide(s services.ShelfItem) (screensaver.Item, bool) {
	poster, backdrop := tmdbImg(s.PosterPath, "w500"), tmdbImg(s.BackdropPath, "w1280")
	if strings.TrimSpace(s.Title) == "" || !external.IsTMDBImage(poster) || !external.IsTMDBImage(backdrop) {
		return screensaver.Item{}, false
	}
	it := screensaver.Item{
		Key: "soon:movie:" + strconv.Itoa(s.ID), Kind: screensaver.KindComingSoon, MediaType: "movie", TMDBID: s.ID,
		Title: strings.TrimSpace(s.Title), Overview: strings.TrimSpace(s.Overview), Rating: s.Rating,
		ReleaseDate: s.Date, PosterURL: poster, BackdropURL: backdrop,
	}
	it.Year, _ = strconv.Atoi(s.Date[:4])
	if t, err := time.Parse("2006-01-02", s.Date); err == nil {
		it.DaysUntil = int(time.Until(t).Hours()/24) + 1
	}
	return it, true
}

// localArt is a poster file on this server (as stored, or under ./ or
// ./backend, as the poster handlers look) that passes the artwork rule.
func localArt(stored string, poster bool) bool {
	if strings.TrimSpace(stored) == "" || strings.HasPrefix(stored, "http") {
		return false
	}
	path, ok := resolveSeriesAssetPath(stored, "", nil)
	return ok && external.ArtFileOK(path, poster)
}

func uniqueIDs(ids []uint, limit int) []uint {
	seen := map[uint]bool{}
	var out []uint
	for _, id := range ids {
		if id == 0 || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
		if limit > 0 && len(out) == limit {
			break
		}
	}
	return out
}

// inOrder puts slides found by ID back in the order of ids.
func inOrder(items []screensaver.Item, ids []uint, prefix string) []screensaver.Item {
	byKey := map[string]screensaver.Item{}
	for _, it := range items {
		byKey[it.Key] = it
	}
	out := make([]screensaver.Item, 0, len(items))
	for _, id := range ids {
		if it, ok := byKey[prefix+strconv.FormatUint(uint64(id), 10)]; ok {
			out = append(out, it)
		}
	}
	return out
}

// dedupeSaverLists keeps each title once, in the first list (highest
// priority) that has it: the same key, the same TMDB title, or the same
// title, year and type. Coming Soon series are only checked against other
// Coming Soon slides, so a library series still gets its new-season trailer.
func dedupeSaverLists(lists ...[]screensaver.Item) [][]screensaver.Item {
	seen, soon := map[string]bool{}, map[string]bool{}
	out := make([][]screensaver.Item, len(lists))
	for i, l := range lists {
		for _, it := range l {
			ids := []string{"key:" + it.Key}
			if it.TMDBID > 0 {
				ids = append(ids, it.MediaType+":tmdb:"+strconv.Itoa(it.TMDBID))
			}
			if t := external.NormalTitle(it.Title); t != "" && it.Year > 0 {
				ids = append(ids, it.MediaType+":"+t+":"+strconv.Itoa(it.Year))
			}
			check := seen
			if it.Kind == screensaver.KindComingSoon && it.MediaType == "tv" {
				check = soon
			}
			dup := false
			for _, id := range ids {
				if check[id] {
					dup = true
					break
				}
			}
			if dup {
				continue
			}
			for _, id := range ids {
				seen[id] = true
				if it.Kind == screensaver.KindComingSoon {
					soon[id] = true
				}
			}
			out[i] = append(out[i], it)
		}
	}
	return out
}
