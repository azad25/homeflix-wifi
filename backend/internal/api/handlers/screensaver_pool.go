package handlers

import (
	"fmt"
	"sort"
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
// has. These are the library's lists; the ISP catalog, Coming Soon and fresh
// TMDB titles add theirs in GetScreensaver. Each list is built once every few
// minutes.
//
// The TV app shows every library slide as "NEW ON HOMEFLIX" with when it was
// added ("Added 3 days ago", else "Recently added"), so only titles that
// really arrived in the last saverAddedDays are library slides: films whose
// file arrived then, and series that got a new episode then. When a file
// really arrived is services.AddedAt (a rescan or a rebuilt database doesn't
// make an old film new). New TMDB titles fill the rest of the rotation.
const (
	saverPoolTTL    = 10 * time.Minute
	saverAddedDays  = 30 // "recently added"
	saverRecent     = 30 // newest films
	saverSeries     = 20 // series with new episodes
	saverTMDBBudget = 2 * time.Second
)

const saverUpcomingShelf = "upcoming"

// saverLists are the library's slides, by list, highest priority first.
type saverLists struct {
	Recent, Series, Upcoming []screensaver.Item
	// What the household has played or started (see playedLibrary).
	Played saverPlayed
}

func (l saverLists) all() [][]screensaver.Item {
	return [][]screensaver.Item{l.Recent, l.Series}
}

// saverPlayed identifies played titles the way dedupeSaverLists identifies a
// title: slide key, media type + TMDB id, media type + title + year.
type saverPlayed map[string]bool

func (p saverPlayed) add(key, mediaType string, tmdb int, title string, year int) {
	if key != "" {
		p["key:"+key] = true
	}
	if tmdb > 0 {
		p[mediaType+":tmdb:"+strconv.Itoa(tmdb)] = true
	}
	if t := external.NormalTitle(title); t != "" && year > 0 {
		p[mediaType+":"+t+":"+strconv.Itoa(year)] = true
	}
}

// has reports whether a slide is a played title.
func (p saverPlayed) has(it screensaver.Item) bool {
	if len(p) == 0 {
		return false
	}
	if p["key:"+it.Key] || it.TMDBID > 0 && p[it.MediaType+":tmdb:"+strconv.Itoa(it.TMDBID)] {
		return true
	}
	t := external.NormalTitle(it.Title)
	return t != "" && it.Year > 0 && p[it.MediaType+":"+t+":"+strconv.Itoa(it.Year)]
}

// playedLibrary is the library's watch history: films and series with
// playback progress (continue watching) or in recently watched. A series
// counts when any of its episodes does.
func playedLibrary(db *gorm.DB) saverPlayed {
	played := saverPlayed{}
	var ids []uint
	db.Model(&models.PlaybackProgress{}).Distinct("media_id").Pluck("media_id", &ids)
	var recent []uint
	db.Model(&models.RecentlyWatched{}).Distinct("media_id").Pluck("media_id", &recent)
	ids = uniqueIDs(append(ids, recent...), 0)
	seriesIDs := map[uint]bool{}
	for start := 0; start < len(ids); start += 400 {
		var rows []models.Media
		if db.Select("id, type, title, year, tmdb_id, series_id").Where("id IN ?", ids[start:min(start+400, len(ids))]).Find(&rows).Error != nil {
			continue
		}
		for _, m := range rows {
			if m.SeriesID != nil && *m.SeriesID > 0 {
				seriesIDs[*m.SeriesID] = true
				continue
			}
			if m.Type == "movie" {
				played.add("new:"+strconv.FormatUint(uint64(m.ID), 10), "movie", m.TMDBID, m.Title, m.Year)
			}
		}
	}
	if len(seriesIDs) > 0 {
		var list []uint
		for id := range seriesIDs {
			list = append(list, id)
		}
		var rows []models.Series
		db.Select("id, title, year, tmdb_id").Where("id IN ?", list).Find(&rows)
		for _, s := range rows {
			played.add("series:"+strconv.FormatUint(uint64(s.ID), 10), "tv", s.TMDBID, s.Title, s.Year)
		}
	}
	return played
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
	out.Upcoming = tmdbSaverUpcoming(tmdb)
	if media == nil || media.DBManager == nil {
		return out
	}
	since := time.Now().AddDate(0, 0, -saverAddedDays)
	_ = media.DBManager.WithReadOnly(func(db *gorm.DB) error {
		// Recently played and continue watching stay off the screen saver:
		// collect them so every list (ISP and TMDB too) can leave them out.
		out.Played = playedLibrary(db)
		out.Recent = recentSaverFilms(db, since)
		out.Series = newEpisodeSaverSeries(db, since)
		return nil
	})
	return out
}

// recentSaverFilms are the films that really arrived since then, newest
// first, with their real arrival time as added_at.
func recentSaverFilms(db *gorm.DB, since time.Time) []screensaver.Item {
	var rows []models.Media
	// created_at is never earlier than the real arrival, so the window can
	// be read from it and checked against the file.
	if db.Model(&models.Media{}).Preload("Genres").Where("type = ? AND adult = ? AND created_at >= ?", "movie", false, since).
		Order("created_at DESC, id DESC").Limit(saverRecent*3).Find(&rows).Error != nil {
		return nil
	}
	type film struct {
		m     models.Media
		added time.Time
	}
	var films []film
	for _, m := range rows {
		if added := services.AddedAt(m.FilePath, m.CreatedAt); !added.Before(since) {
			films = append(films, film{m, added})
		}
	}
	sort.SliceStable(films, func(i, j int) bool { return films[i].added.After(films[j].added) })
	var items []screensaver.Item
	for _, f := range films {
		if len(items) == saverRecent {
			break
		}
		if it, ok := movieSaverSlide(f.m); ok {
			it.AddedAt = f.added.UTC().Format(time.RFC3339)
			items = append(items, it)
		}
	}
	return items
}

// newEpisodeSaverSeries are the series with an episode that really arrived
// since then, by their newest episode; added_at is that episode's arrival.
func newEpisodeSaverSeries(db *gorm.DB, since time.Time) []screensaver.Item {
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
		if checked[id] >= 3 { // the newest few episodes of a series are enough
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
		if len(items) == saverSeries {
			break
		}
		if it, ok := seriesSaverSlide(s); ok {
			it.AddedAt = newest[s.ID].UTC().Format(time.RFC3339)
			items = append(items, it)
		}
	}
	return items
}

// tmdbSaverUpcoming reads TMDB's upcoming films (release date still ahead,
// no animation). TMDB answers are cached for hours; a list that doesn't
// answer within the budget is skipped this time.
func tmdbSaverUpcoming(tmdb *services.TMDBService) []screensaver.Item {
	if tmdb == nil {
		return nil
	}
	done := make(chan []services.ShelfItem, 1)
	go func() {
		items, _, _ := tmdb.Shelf(saverUpcomingShelf, 1)
		done <- items
	}()
	var shelf []services.ShelfItem
	select {
	case shelf = <-done:
	case <-time.After(saverTMDBBudget):
		return nil
	}
	today := time.Now().Format("2006-01-02")
	var upcoming []screensaver.Item
	for _, it := range shelf {
		if it.MediaType != "movie" || it.Date <= today || len(it.Date) < 10 || it.IsAnimation() {
			continue
		}
		if slide, ok := upcomingSaverSlide(it); ok {
			upcoming = append(upcoming, slide)
		}
	}
	return upcoming
}

// movieSaverSlide is a library film as a slide, when its art passes the
// screen saver's artwork rule (see external.ArtFileOK).
func movieSaverSlide(m models.Media) (screensaver.Item, bool) {
	if m.Adult || strings.TrimSpace(m.Title) == "" {
		return screensaver.Item{}, false
	}
	it := screensaverArrival(m)
	// A TMDB poster and backdrop come from the movie's own TMDB entry, so
	// they always belong together. Downloaded files can come from a search
	// by title (another film of the same name), so they are the fallback.
	if external.IsTMDBImage(m.PosterPath) && external.IsTMDBImage(m.TMDBBackdropURL) {
		it.PosterURL, it.BackdropURL = m.PosterPath, m.TMDBBackdropURL
		return it, true
	}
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
	if external.IsTMDBImage(s.TMDBPosterURL) && external.IsTMDBImage(s.TMDBBackdropURL) {
		it.PosterURL, it.BackdropURL = s.TMDBPosterURL, s.TMDBBackdropURL
		if strings.TrimSpace(s.LogoPath) != "" {
			it.LogoURL = "/api/series/" + id + "/logo"
		}
		return it, true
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
