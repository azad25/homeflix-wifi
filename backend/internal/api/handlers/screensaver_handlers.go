package handlers

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"homeflix-backend/internal/models"
	"homeflix-backend/internal/services"
	"homeflix-backend/internal/services/comingsoon"
	"homeflix-backend/internal/services/screensaver"
)

// GetScreensaver — GET /api/screensaver?limit=24
//
// The TV app's idle screen saver: trailers of upcoming movies and series
// (Coming Soon) mixed with preview clips of movies recently added to the
// library, each with its backdrop, poster and title logo. Slides with a video
// come first; the rest show their art. cs may be nil (no TMDB key).
func GetScreensaver(cs *comingsoon.Service, mediaService *services.MediaService) gin.HandlerFunc {
	return func(c *gin.Context) {
		limit := 24
		if l, err := strconv.Atoi(c.Query("limit")); err == nil && l > 0 && l <= 60 {
			limit = l
		}

		var upcoming []screensaver.Item
		if cs != nil {
			snap := cs.Snapshot(false)
			for _, e := range append(append([]comingsoon.Entry{}, snap.Movies...), snap.Series...) {
				upcoming = append(upcoming, screensaverUpcoming(comingSoonView(e, nil)))
			}
		}

		var arrivals []screensaver.Item
		if mediaService != nil {
			if recent, err := mediaService.GetRecentlyAdded(limit * 2); err == nil {
				for _, m := range recent {
					if m.Adult {
						continue
					}
					arrivals = append(arrivals, screensaverArrival(m))
				}
			}
		}

		c.Header("Cache-Control", "no-cache")
		c.JSON(http.StatusOK, gin.H{"items": screensaver.Mix(arrivals, upcoming, limit)})
	}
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
