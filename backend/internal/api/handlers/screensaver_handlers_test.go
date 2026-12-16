package handlers

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"homeflix-backend/internal/external"
	"homeflix-backend/internal/services/screensaver"
)

func TestGetScreensaverAddsISPNewAndTrending(t *testing.T) {
	gin.SetMode(gin.TestMode)
	added := time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC).Unix()
	feed := external.ScreensaverFeed{
		New: []external.ScreensaverTitle{
			{ID: 1600000010, Type: "movie", Title: " Fresh Film ", Year: 2025, Rating: 7.1, Genres: []string{"Action", "Drama", "Crime", "War"},
				Added: added, Poster: "/api/isp/1/items/5/art/poster", Backdrop: "https://image.tmdb.org/t/p/w780/b.jpg", Logo: "https://image.tmdb.org/t/p/w500/l.png", TMDB: 99},
			{ID: 1600000021, Type: "series", Title: "New Show", Backdrop: "/api/isp/1/items/10/art/banner"},
			// The source plays this one from the local library.
			{ID: 812, Local: true, Type: "movie", Title: "Local Copy", Backdrop: "/b.jpg"},
		},
		Trending: []external.ScreensaverTitle{
			{ID: 1600000010, Type: "movie", Title: "Fresh Film", Backdrop: "/b.jpg"},
			{ID: 1600000030, Type: "movie", Title: "Hot Film", Poster: "/p.jpg"},
		},
	}
	r := gin.New()
	r.GET("/api/screensaver", func(c *gin.Context) { c.Set("ispScreensaver", feed) }, GetScreensaver(nil, nil))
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
	}
	// Each title once; Fresh Film is shown as new (its first list).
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
	if _, ok := byKey["new:812"]; !ok {
		t.Fatalf("local copy missing: %v", keys)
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
