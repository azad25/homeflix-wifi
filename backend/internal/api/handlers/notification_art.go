package handlers

import (
	"fmt"
	"regexp"
	"strings"

	"gorm.io/gorm"

	"homeflix-backend/internal/external"
	"homeflix-backend/internal/models"
	"homeflix-backend/internal/services"
)

// Notification artwork follows the screen saver's rule (external.ArtFileOK,
// external.IsTMDBImage): a tile shows a title's own poster or backdrop, never
// a stand-in, a missing file or a guessed asset path.
//
// The notifications are built by many generators that each pick artwork
// their own way (some point at /api/admin/assets/banner_<id>.jpg files that
// rarely exist, some leave the backdrop empty, some reuse the poster as the
// backdrop). So the artwork is settled once, when the notifications are
// served, from the title itself:
//
//   - A library film: its backdrop file (/api/backdrops/<id>) or its TMDB
//     backdrop; its poster (TMDB poster URL, else the poster file through
//     /api/posters/<id>).
//   - A library episode or series: the series' backdrop and poster
//     (/api/series/<id>/backdrop and /poster, else the series' TMDB images).
//   - A TMDB title: only absolute TMDB image URLs are kept; a backdrop that
//     is the poster again is dropped, so wide tiles don't stretch a poster.
//   - New ISP titles (ids "isp-…") were already checked when they were read.
//
// A title tile left with neither a poster nor a backdrop is not served.
// Server events (updates, downloads, storage) have no artwork and are kept.

type notificationArt struct {
	poster, backdrop, trailer string
}

// fixNotificationArt returns the notifications with settled artwork, without
// the title tiles that have none. A failed lookup leaves the list as it was.
func fixNotificationArt(db *gorm.DB, list []services.Notification) []services.Notification {
	if db == nil || len(list) == 0 {
		return list
	}
	movieIDs, seriesIDs := map[uint]bool{}, map[uint]bool{}
	for _, n := range list {
		if skipNotificationArt(n) {
			continue
		}
		if n.SeriesID > 0 && n.SeriesID < external.TVBase {
			seriesIDs[n.SeriesID] = true
		}
		for _, id := range n.MovieIDs {
			if id > 0 && id < external.TVBase {
				movieIDs[id] = true
			}
		}
		for _, id := range n.EpisodeIDs {
			if id > 0 && id < external.TVBase {
				movieIDs[id] = true
			}
		}
		for _, m := range n.MediaDetails {
			if m.SourceType == "local" && m.ID > 0 && m.ID < external.TVBase {
				movieIDs[uint(m.ID)] = true
			}
		}
	}

	media := map[uint]models.Media{}
	if len(movieIDs) > 0 {
		var rows []models.Media
		if err := db.Where("id IN ?", keys(movieIDs)).Find(&rows).Error; err != nil {
			return list
		}
		for _, m := range rows {
			media[m.ID] = m
			if m.SeriesID != nil && *m.SeriesID > 0 {
				seriesIDs[*m.SeriesID] = true
			}
		}
	}
	// TMDB poster URLs the scanner saved for films (not on the model).
	tmdbPosters := map[uint]string{}
	if len(movieIDs) > 0 {
		var rows []struct {
			ID            uint
			TMDBPosterURL string `gorm:"column:tmdb_poster_url"`
		}
		if db.Table("media").Select("id, tmdb_poster_url").Where("id IN ?", keys(movieIDs)).Scan(&rows).Error == nil {
			for _, r := range rows {
				tmdbPosters[r.ID] = r.TMDBPosterURL
			}
		}
	}
	series := map[uint]models.Series{}
	if len(seriesIDs) > 0 {
		var rows []models.Series
		if err := db.Where("id IN ?", keys(seriesIDs)).Find(&rows).Error; err != nil {
			return list
		}
		for _, s := range rows {
			series[s.ID] = s
		}
	}

	cache := map[string]notificationArt{}
	seriesArt := func(id uint) (notificationArt, bool) {
		key := fmt.Sprintf("s%d", id)
		if a, ok := cache[key]; ok {
			return a, true
		}
		s, ok := series[id]
		if !ok {
			return notificationArt{}, false
		}
		a := librarySeriesArt(s)
		cache[key] = a
		return a, true
	}
	movieArt := func(id uint) (notificationArt, bool) {
		m, ok := media[id]
		if !ok {
			return notificationArt{}, false
		}
		if m.SeriesID != nil && *m.SeriesID > 0 {
			if a, ok := seriesArt(*m.SeriesID); ok {
				return a, true
			}
		}
		key := fmt.Sprintf("m%d", id)
		if a, ok := cache[key]; ok {
			return a, true
		}
		a := libraryMovieArt(m, tmdbPosters[id])
		cache[key] = a
		return a, true
	}

	out := make([]services.Notification, 0, len(list))
	for _, n := range list {
		if skipNotificationArt(n) {
			out = append(out, n)
			continue
		}
		// Each media detail first: the strip under a large tile uses them,
		// and a notification without top-level art falls back to the first.
		details := make([]services.NotificationMedia, 0, len(n.MediaDetails))
		for _, m := range n.MediaDetails {
			var a notificationArt
			found := false
			if m.SourceType == "local" && m.ID > 0 && m.ID < external.TVBase {
				a, found = movieArt(uint(m.ID))
			}
			if !found {
				a = tmdbArt(m.PosterURL, m.BackdropURL)
			}
			m.PosterURL, m.BackdropURL = a.poster, a.backdrop
			if a.poster == "" && a.backdrop == "" {
				continue
			}
			details = append(details, m)
		}
		n.MediaDetails = details

		var a notificationArt
		found := false
		switch {
		case n.SeriesID > 0 && n.SeriesID < external.TVBase:
			a, found = seriesArt(n.SeriesID)
		case len(n.MovieIDs) > 0 && n.MovieIDs[0] > 0 && n.MovieIDs[0] < external.TVBase:
			a, found = movieArt(n.MovieIDs[0])
		case len(n.EpisodeIDs) > 0 && n.EpisodeIDs[0] > 0 && n.EpisodeIDs[0] < external.TVBase:
			a, found = movieArt(n.EpisodeIDs[0])
		}
		if !found {
			a = tmdbArt(n.PosterURL, n.BackdropURL)
		}
		if a.poster == "" && a.backdrop == "" && len(details) > 0 {
			a.poster, a.backdrop = details[0].PosterURL, details[0].BackdropURL
		}
		if a.poster == "" && a.backdrop == "" {
			continue // no proper artwork: leave the tile out
		}
		n.PosterURL, n.BackdropURL = a.poster, a.backdrop
		// Every tile with a trailer plays it, not only TMDB ones: a library
		// title uses its saved TMDB trailer when the generator left none.
		if key := youTubeKey(n.TrailerKey); key != "" {
			n.TrailerKey = key
		} else {
			n.TrailerKey = a.trailer
		}
		out = append(out, n)
	}
	return out
}

// skipNotificationArt: server events and new ISP titles keep their artwork.
func skipNotificationArt(n services.Notification) bool {
	return n.Event != "" || strings.HasPrefix(n.ID, "isp-")
}

func libraryMovieArt(m models.Media, tmdbPoster string) notificationArt {
	a := notificationArt{trailer: youTubeKey(m.TMDBTrailerURL)}
	switch {
	case m.BackdropPath != "" && !strings.HasPrefix(m.BackdropPath, "http") && external.ArtFileOK(m.BackdropPath, false):
		a.backdrop = fmt.Sprintf("/api/backdrops/%d", m.ID)
	case external.IsTMDBImage(m.TMDBBackdropURL):
		a.backdrop = m.TMDBBackdropURL
	case external.IsTMDBImage(m.BackdropPath):
		a.backdrop = m.BackdropPath
	}
	switch {
	case external.IsTMDBImage(tmdbPoster):
		a.poster = tmdbPoster
	case external.IsTMDBImage(m.PosterPath):
		a.poster = m.PosterPath
	case localArt(m.PosterPath, true):
		a.poster = fmt.Sprintf("/api/posters/%d", m.ID)
	}
	return a
}

func librarySeriesArt(s models.Series) notificationArt {
	a := notificationArt{trailer: youTubeKey(s.TMDBTrailerURL)}
	id := fmt.Sprintf("%d", s.ID)
	sanitized := sanitizeSeriesFilename(s.Title)
	fallback := []string{fmt.Sprintf("tv_%d_%s.jpg", s.ID, sanitized), fmt.Sprintf("tv_%d.jpg", s.ID)}
	if path, ok := resolveSeriesAssetPath(s.BackdropPath, "backdrops", fallback); ok && external.ArtFileOK(path, false) {
		a.backdrop = "/api/series/" + id + "/backdrop"
	} else if external.IsTMDBImage(s.TMDBBackdropURL) {
		a.backdrop = s.TMDBBackdropURL
	}
	if localArt(s.PosterPath, true) {
		a.poster = "/api/series/" + id + "/poster"
	} else if external.IsTMDBImage(s.TMDBPosterURL) {
		a.poster = s.TMDBPosterURL
	}
	return a
}

var youTubeURL = regexp.MustCompile(`(?:youtube\.com/(?:watch\?(?:.*&)?v=|embed/|shorts/)|youtu\.be/)([A-Za-z0-9_-]{11})`)
var youTubeBare = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

// youTubeKey is the video id in a YouTube link, or the id itself.
func youTubeKey(s string) string {
	s = strings.TrimSpace(s)
	if youTubeBare.MatchString(s) {
		return s
	}
	if m := youTubeURL.FindStringSubmatch(s); len(m) > 1 {
		return m[1]
	}
	return ""
}

// tmdbArt keeps only TMDB images, and drops a backdrop that is the poster.
func tmdbArt(poster, backdrop string) notificationArt {
	var a notificationArt
	if external.IsTMDBImage(poster) {
		a.poster = poster
	}
	if external.IsTMDBImage(backdrop) && tmdbPath(backdrop) != tmdbPath(poster) {
		a.backdrop = backdrop
	}
	return a
}

// tmdbPath is a TMDB image URL without its size ("/abc.jpg").
func tmdbPath(url string) string {
	rest := strings.TrimPrefix(url, "https://image.tmdb.org/t/p/")
	if i := strings.Index(rest, "/"); i >= 0 {
		return rest[i:]
	}
	return rest
}

func keys(set map[uint]bool) []uint {
	out := make([]uint, 0, len(set))
	for id := range set {
		out = append(out, id)
	}
	return out
}
