package handlers

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"homeflix-backend/internal/external"
	"homeflix-backend/internal/models"
	"homeflix-backend/internal/services"
	"homeflix-backend/internal/services/comingsoon"
	"homeflix-backend/internal/services/screensaver"
)

// GetScreensaver — GET /api/screensaver?limit=24
//
// The TV app's idle screen saver. It can run for hours, so it draws from
// every list the server has (see docs/TV_SCREENSAVER.md): the library's
// recently played, TMDB-trending, newest, best rated, best of each genre, a
// random sample and its series; for the Android TV app the ISP catalog's new
// and trending titles; Coming Soon trailers and TMDB's upcoming films. Each
// title appears once (library first, then ISP, then TMDB) and only with
// proper artwork. Every answer is a new shuffle, with the lists spread
// evenly through it.
//
// The Android TV app reads one answer per screen saver run and loops it, so
// it gets the whole rotation (up to saverTVSlides) whatever limit it asks for.
// Other callers get limit slides (24 by default, at most saverMaxSlides).
// cs and tmdb may be nil (no TMDB key).
func GetScreensaver(cs *comingsoon.Service, mediaService *services.MediaService, tmdb ...*services.TMDBService) gin.HandlerFunc {
	var tmdbService *services.TMDBService
	if len(tmdb) > 0 {
		tmdbService = tmdb[0]
	}
	return func(c *gin.Context) {
		limit := 24
		if l, err := strconv.Atoi(c.Query("limit")); err == nil && l > 0 && l <= saverMaxSlides {
			limit = l
		}
		if external.IsTVClient(c) {
			limit = max(limit, saverTVSlides)
		}

		var upcoming []screensaver.Item
		if cs != nil {
			snap := cs.Snapshot(false)
			for _, e := range append(append([]comingsoon.Entry{}, snap.Movies...), snap.Series...) {
				it := screensaverUpcoming(comingSoonView(e, nil))
				if external.IsTMDBImage(it.BackdropURL) && external.IsTMDBImage(it.PosterURL) {
					upcoming = append(upcoming, it)
				}
			}
		}

		var library saverLists
		if mediaService != nil || tmdbService != nil {
			library = librarySaverLists(mediaService, tmdbService)
		}

		// Set by the ISP catalog for the Android TV app.
		var ispNew, ispTrending []screensaver.Item
		if v, ok := c.Get("ispScreensaver"); ok {
			if feed, ok := v.(external.ScreensaverFeed); ok {
				for _, t := range feed.New {
					ispNew = append(ispNew, screensaverISP(t, false))
				}
				for _, t := range feed.Trending {
					ispTrending = append(ispTrending, screensaverISP(t, true))
				}
			}
		}

		lists := append(library.all(), ispNew, ispTrending, upcoming, library.Upcoming)
		lists = dedupeSaverLists(lists...)
		items := screensaver.Spread(limit, rand.New(rand.NewSource(time.Now().UnixNano())), lists...)

		c.Header("Cache-Control", "no-cache")
		c.Writer.Header().Add("Vary", "User-Agent")
		c.Writer.Header().Add("Vary", "Accept-Encoding")
		body, err := json.Marshal(gin.H{"items": items})
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "screensaver"})
			return
		}
		// A long rotation is a few hundred kilobytes of JSON; the TV's HTTP
		// client asks for gzip and unpacks it itself.
		if strings.Contains(c.GetHeader("Accept-Encoding"), "gzip") && len(body) > 4096 {
			var buf bytes.Buffer
			zw := gzip.NewWriter(&buf)
			if _, err := zw.Write(body); err == nil && zw.Close() == nil {
				c.Header("Content-Encoding", "gzip")
				body = buf.Bytes()
			}
		}
		c.Data(http.StatusOK, "application/json; charset=utf-8", body)
	}
}

// Slides in one answer: the Android TV app's whole rotation (about two hours
// of slides before it repeats), and the most anyone can ask for.
const (
	saverTVSlides  = 400
	saverMaxSlides = 400
)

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

// screensaverISP is an ISP title as a "new" slide, so the TV app shows it like
// a library arrival. A movie the source plays from the local copy keeps the
// local key, so it isn't shown twice.
func screensaverISP(t external.ScreensaverTitle, trending bool) screensaver.Item {
	key := "isp:" + strconv.FormatUint(uint64(t.ID), 10)
	if t.Local {
		key = "new:" + strconv.FormatUint(uint64(t.ID), 10)
	}
	mediaType := "movie"
	if t.Type == "series" {
		mediaType = "tv"
	}
	it := screensaver.Item{
		Key: key, Kind: screensaver.KindNew, MediaType: mediaType, MediaID: t.ID, TMDBID: t.TMDB,
		Title: strings.TrimSpace(t.Title), Overview: strings.TrimSpace(t.Overview), Year: t.Year, Rating: t.Rating,
		Genres: firstN(t.Genres, 3), PosterURL: t.Poster, BackdropURL: t.Backdrop, LogoURL: t.Logo,
		ISP: true, Trending: trending,
	}
	if t.Added > 0 {
		it.AddedAt = time.Unix(t.Added, 0).UTC().Format(time.RFC3339)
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
