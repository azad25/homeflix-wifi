package handlers

import (
	"fmt"
	"math/rand"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"homeflix-backend/internal/models"
	"homeflix-backend/internal/services"
	"homeflix-backend/internal/services/comingsoon"
	"homeflix-backend/internal/services/screensaver"
)

// GetScreensaver — GET /api/screensaver?limit=24
//
// The TV app's idle screen saver: trailers of upcoming movies and series
// (Coming Soon) and fresh TMDB titles (released in the last month, new and
// trending, and new titles in the genres the household watches; see
// screensaver_fresh.go), mixed with movies recently added to the library,
// newer releases first. About a third of the slides are library films, a
// third Coming Soon trailers and a third fresh TMDB titles. Slides with a video come first in
// each half; the rest show their art. cs and tmdb may be nil (no TMDB key).
func GetScreensaver(cs *comingsoon.Service, mediaService *services.MediaService, tmdb ...*services.TMDBService) gin.HandlerFunc {
	var tmdbService *services.TMDBService
	if len(tmdb) > 0 {
		tmdbService = tmdb[0]
	}
	return func(c *gin.Context) {
		limit := 24
		if l, err := strconv.Atoi(c.Query("limit")); err == nil && l > 0 && l <= 60 {
			limit = l
		}

		var comingSoon []screensaver.Item
		if cs != nil {
			snap := cs.Snapshot(false)
			for _, e := range append(append([]comingsoon.Entry{}, snap.Movies...), snap.Series...) {
				v := comingSoonView(e, nil)
				if saverAnimated(v.Genres) {
					continue // TMDB titles: no animation or anime
				}
				comingSoon = append(comingSoon, screensaverUpcoming(v))
			}
		}

		var arrivals []screensaver.Item
		owned := map[string]bool{}
		if mediaService != nil {
			arrivals = saverArrivals(mediaService, time.Now().AddDate(0, 0, -saverAddedDays), limit*3)
			owned = libraryTMDBIDs(mediaService)
		}
		if share := (limit + 2) / 3; len(arrivals) > share {
			arrivals = arrivals[:share]
		}

		fresh := freshSaverLists(tmdbService, prefsFromCounts(saverGenreCounts(mediaService)))
		rng := rand.New(rand.NewSource(time.Now().UnixNano()))
		var lists [][]screensaver.Item
		for _, l := range [][]screensaver.Item{fresh.Month, fresh.Fresh, fresh.ForYou} {
			l = notOwned(l, owned)
			rng.Shuffle(len(l), func(i, j int) { l[i], l[j] = l[j], l[i] })
			lists = append(lists, l)
		}
		freshItems := takeTurns(lists...)
		// Coming Soon trailers get a third too (more when TMDB has too few).
		sort.SliceStable(comingSoon, func(i, j int) bool { return comingSoon[i].HasVideo() && !comingSoon[j].HasVideo() })
		if share := max((limit+2)/3, limit-len(arrivals)-len(freshItems)); len(comingSoon) > share {
			comingSoon = comingSoon[:share]
		}
		upcoming := append(comingSoon, freshItems...)

		c.Header("Cache-Control", "no-cache")
		c.JSON(http.StatusOK, gin.H{"items": screensaver.Mix(arrivals, upcoming, limit)})
	}
}

// The TV app shows every library slide as "NEW ON HOMEFLIX" with when it was
// added ("Added 3 days ago", else "Recently added"), so only films that
// really arrived in the last saverAddedDays are library slides. When a file
// really arrived is services.AddedAt: a rescan or a rebuilt database doesn't
// make an old film new.
const saverAddedDays = 30

// saverArrivals are the films that really arrived since then, newest first,
// with their real arrival time as added_at (at most limit).
func saverArrivals(media *services.MediaService, since time.Time, limit int) []screensaver.Item {
	if media == nil || media.DBManager == nil {
		return nil
	}
	var rows []models.Media
	_ = media.DBManager.WithReadOnly(func(db *gorm.DB) error {
		// created_at is never earlier than the real arrival, so the window
		// can be read from it and checked against the file.
		return db.Preload("Genres").Where("type = ? AND adult = ? AND created_at >= ?", "movie", false, since).
			Order("created_at DESC, id DESC").Limit(limit * 2).Find(&rows).Error
	})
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
	var out []screensaver.Item
	for _, f := range films {
		if len(out) == limit {
			break
		}
		it := screensaverArrival(f.m)
		it.AddedAt = f.added.UTC().Format(time.RFC3339)
		out = append(out, it)
	}
	return out
}

// saverAnimated: a Coming Soon title in TMDB's Animation genre.
func saverAnimated(genres []string) bool {
	for _, g := range genres {
		if strings.EqualFold(strings.TrimSpace(g), "animation") {
			return true
		}
	}
	return false
}

// takeTurns takes one slide from each list in turn.
func takeTurns(lists ...[]screensaver.Item) []screensaver.Item {
	var out []screensaver.Item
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

// libraryTMDBIDs are the library's films and series by "<type>:<tmdb id>",
// so a fresh TMDB title the library has isn't shown as coming soon.
func libraryTMDBIDs(media *services.MediaService) map[string]bool {
	out := map[string]bool{}
	if media == nil || media.DBManager == nil {
		return out
	}
	_ = media.DBManager.WithReadOnly(func(db *gorm.DB) error {
		var movies, series []int
		db.Model(&models.Media{}).Where("type = ? AND tmdb_id > 0", "movie").Pluck("tmdb_id", &movies)
		db.Model(&models.Series{}).Where("tmdb_id > 0").Pluck("tmdb_id", &series)
		for _, id := range movies {
			out["movie:"+strconv.Itoa(id)] = true
		}
		for _, id := range series {
			out["tv:"+strconv.Itoa(id)] = true
		}
		return nil
	})
	return out
}

func notOwned(items []screensaver.Item, owned map[string]bool) []screensaver.Item {
	out := items[:0:0]
	for _, it := range items {
		if !owned[it.MediaType+":"+strconv.Itoa(it.TMDBID)] {
			out = append(out, it)
		}
	}
	return out
}

func screensaverUpcoming(v ComingSoonItem) screensaver.Item {
	it := screensaver.Item{
		Key: "soon:" + v.MediaType + ":" + strconv.Itoa(v.TMDBID), Kind: screensaver.KindComingSoon,
		MediaType: v.MediaType, TMDBID: v.TMDBID, Title: v.Title, Tagline: v.Tagline, Overview: v.Overview,
		Genres: firstN(v.Genres, 3), ReleaseDate: v.ReleaseDate, ReleaseLabel: v.ReleaseLabel, DaysUntil: v.DaysUntil,
		PosterURL: v.PosterURL, BackdropURL: v.BackdropURL, LogoURL: v.LogoURL, VideoURL: v.Trailer.VideoURL,
	}
	if len(v.ReleaseDate) >= 4 {
		it.Year, _ = strconv.Atoi(v.ReleaseDate[:4])
	}
	if it.VideoURL != "" {
		it.VideoStart, it.VideoDuration = screensaver.Highlight(v.Trailer.Duration)
	}
	return it
}

func screensaverArrival(m models.Media) screensaver.Item {
	it := screensaver.Item{
		Key: "new:" + strconv.FormatUint(uint64(m.ID), 10), Kind: screensaver.KindNew, MediaType: "movie",
		MediaID: m.ID, TMDBID: m.TMDBID, Title: strings.TrimSpace(m.Title), Tagline: m.Tagline,
		Overview: firstNonEmpty(m.ShortDesc, m.Description, m.LongDesc), Year: m.Year, Rating: m.Rating,
		Certification: m.Certification, Genres: firstN(m.GenreNames, 3),
		PosterURL:   fmt.Sprintf("/api/posters/%d", m.ID),
		BackdropURL: fmt.Sprintf("/api/backdrops/%d", m.ID),
	}
	if !m.CreatedAt.IsZero() {
		it.AddedAt = m.CreatedAt.UTC().Format(time.RFC3339)
	}
	if lp := strings.TrimSpace(m.LogoPath); lp != "" {
		if strings.HasPrefix(lp, "http") {
			it.LogoURL = lp
		} else {
			it.LogoURL = "/api/" + strings.TrimPrefix(lp, "/")
		}
	}
	// Same rule as the TV app's tiles: a movie with a preview has a clip to play.
	if strings.TrimSpace(m.PreviewClipPath) != "" || strings.TrimSpace(m.PreviewPath) != "" {
		it.VideoURL = fmt.Sprintf("/api/preview-clips/%d", m.ID)
	}
	return it
}

func firstN(l []string, n int) []string {
	if len(l) > n {
		return append([]string{}, l[:n]...)
	}
	return append([]string{}, l...)
}

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}
