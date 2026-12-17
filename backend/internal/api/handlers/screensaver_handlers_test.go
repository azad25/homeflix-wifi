package handlers

import (
	"encoding/json"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"homeflix-backend/internal/external"
	"homeflix-backend/internal/models"
	"homeflix-backend/internal/services"
	"homeflix-backend/internal/services/screensaver"
)

func TestGetScreensaverAddsISPNewAndTrending(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := matchDB(t)
	local := models.Media{Title: "The Local Film", Type: "movie", Year: 2022, TMDBID: 55, UUID: "local", FilePath: "/local.mp4",
		PosterPath: "https://image.tmdb.org/t/p/w500/local_p.jpg", TMDBBackdropURL: "https://image.tmdb.org/t/p/w1280/local_b.jpg"}
	if err := db.Create(&local).Error; err != nil {
		t.Fatal(err)
	}
	media := services.NewMediaService(db)
	saverPool.mu.Lock()
	saverPool.until = time.Time{}
	saverPool.mu.Unlock()
	t.Cleanup(func() { saverPool.until = time.Time{} })
	added := time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC).Unix()
	feed := external.ScreensaverFeed{
		New: []external.ScreensaverTitle{
			{ID: 1600000010, Type: "movie", Title: " Fresh Film ", Year: 2025, Rating: 7.1, Genres: []string{"Action", "Drama", "Crime", "War"},
				Added: added, Poster: "/api/isp/1/items/5/art/poster", Backdrop: "https://image.tmdb.org/t/p/w780/b.jpg", Logo: "https://image.tmdb.org/t/p/w500/l.png", TMDB: 99},
			{ID: 1600000021, Type: "series", Title: "New Show", Poster: "/api/isp/1/items/10/art/poster", Backdrop: "/api/isp/1/items/10/art/banner"},
			// No poster: the TV would draw an empty card, so it is left out.
			{ID: 1600000041, Type: "series", Title: "Half Art", Backdrop: "/api/isp/1/items/20/art/banner"},
			// The source plays this one from the local library: the slide is the
			// local film's own (its title and art, not the ISP's).
			{ID: local.ID, Local: true, Type: "movie", Title: "ISP Name For It", Poster: "/api/isp/1/items/7/art/poster", Backdrop: "/api/isp/1/items/7/art/banner"},
			// Local, but no such film: left out rather than shown with a wrong ID.
			{ID: 9999, Local: true, Type: "movie", Title: "Gone", Poster: "/p", Backdrop: "/b"},
		},
		Trending: []external.ScreensaverTitle{
			{ID: 1600000010, Type: "movie", Title: "Fresh Film", Poster: "/p", Backdrop: "/b"},
			{ID: 1600000030, Type: "movie", Title: "Hot Film", Poster: "/api/isp/1/items/15/art/poster", Backdrop: "/api/isp/1/items/15/art/banner"},
			{ID: 1600000050, Type: "movie", Title: "No Backdrop", Poster: "/p"},
		},
	}
	r := gin.New()
	r.GET("/api/screensaver", func(c *gin.Context) { c.Set("ispScreensaver", feed) }, GetScreensaver(nil, media))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/api/screensaver?limit=10", nil))
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	var res struct{ Items []screensaver.Item }
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	byKey := map[string]screensaver.Item{}
	var keys []string
	for _, it := range res.Items {
		keys = append(keys, it.Key)
		byKey[it.Key] = it
		if it.Title == "" || it.PosterURL == "" || it.BackdropURL == "" {
			t.Fatalf("incomplete slide %+v", it)
		}
	}
	// Each title once (Fresh Film as new, its first list); the local film
	// (also in the library's lists) once, as itself.
	if len(keys) != 4 {
		t.Fatalf("keys = %v", keys)
	}
	first, ok := byKey["isp:1600000010"]
	if !ok || first.Kind != screensaver.KindNew || first.MediaType != "movie" || first.MediaID != 1600000010 || first.Title != "Fresh Film" ||
		first.AddedAt != "2026-12-14T08:00:00Z" || len(first.Genres) != 3 || first.TMDBID != 99 || !first.ISP || first.Trending ||
		first.LogoURL == "" || first.PosterURL == "" || first.BackdropURL == "" || first.VideoURL != "" {
		t.Fatalf("first = %+v", first)
	}
	if hot := byKey["isp:1600000030"]; !hot.Trending || hot.Kind != screensaver.KindNew {
		t.Fatalf("trending = %+v", hot)
	}
	if show := byKey["isp:1600000021"]; show.MediaType != "tv" || show.MediaID != 1600000021 {
		t.Fatalf("series = %+v", show)
	}
	lc, ok := byKey["new:"+strconv.FormatUint(uint64(local.ID), 10)]
	if !ok || lc.Title != "The Local Film" || lc.PosterURL != local.PosterPath || lc.BackdropURL != local.TMDBBackdropURL || lc.ISP || lc.TMDBID != 55 {
		t.Fatalf("local copy = %+v (keys %v)", lc, keys)
	}
}

func TestGetScreensaverWithoutISP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/api/screensaver", GetScreensaver(nil, nil))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/api/screensaver", nil))
	if w.Code != 200 || w.Body.String() != `{"items":[]}` {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}
