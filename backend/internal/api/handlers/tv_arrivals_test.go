package handlers

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"homeflix-backend/internal/models"
	"homeflix-backend/internal/services"
)

func TestTVMovieArrivalsRefresh(t *testing.T) {
	db := pauseDB(t)
	if err := db.AutoMigrate(&models.PlaybackProgress{}, &models.TasteRating{}); err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.GET("/media/movies", GetMovies(services.NewMediaService(db)))
	r.GET("/recommendations/for-you", GetForYouRecommendations(services.NewTasteService(db)))
	get := func(url string, out any) {
		t.Helper()
		req := httptest.NewRequest("GET", url, nil)
		req.Header.Set("User-Agent", "okhttp/4.12.0")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), out) != nil {
			t.Fatalf("%s: %d %.160s", url, w.Code, w.Body.String())
		}
		if !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
			t.Errorf("%s is cacheable", url)
		}
	}
	add := func(title string, year int, at time.Time) uint {
		m := models.Media{Type: "movie", Title: title, Year: year, UUID: title, FilePath: "/" + title, CreatedAt: at}
		if err := db.Create(&m).Error; err != nil {
			t.Fatal(err)
		}
		return m.ID
	}
	now := time.Now().UTC()
	for i := 0; i < 85; i++ {
		add(fmt.Sprintf("Recent release %d", i), 2026, now.AddDate(0, -1, 0))
	}
	const recommendations = "/recommendations/for-you?kind=movie&unique=1&limit=20"
	var warm services.TasteResult
	get(recommendations, &warm)
	add("Older classic", 1984, now)
	latest := add("New arrival", 1979, now)
	var page []tvAppMediaResult
	get("/media/movies?limit=1&offset=0", &page)
	if len(page) != 1 || page[0].ID != latest || page[0].Year != 1979 {
		t.Errorf("first page should start with movie %d, got %+v", latest, page)
	}
	get("/media/movies?limit=300", &page)
	seen := map[uint]bool{}
	for _, m := range page {
		if seen[m.ID] {
			t.Fatalf("duplicate %d", m.ID)
		}
		seen[m.ID] = true
	}
	for _, history := range []bool{false, true} {
		if history {
			if err := db.Create(&models.PlaybackProgress{UserID: "1", MediaID: 1, Progress: 100, Completed: true, LastWatched: now}).Error; err != nil {
				t.Fatal(err)
			}
		}
		var res services.TasteResult
		get(recommendations, &res)
		found := false
		used := map[uint]bool{}
		for _, row := range res.Rows {
			for _, it := range row.Items {
				if used[it.ID] {
					t.Fatalf("repeated recommendation %d", it.ID)
				}
				used[it.ID] = true
			}
			if row.Kind != "new-for-you" {
				continue
			}
			if !res.Personalized || row.Title != "Recently Added" || len(row.Items) == 0 || row.Items[0].ID != latest {
				t.Fatal("TV row missing latest movie after warm-cache insert")
			}
			for _, it := range row.Items {
				if !seen[it.ID] {
					t.Fatalf("unresolvable movie %d", it.ID)
				}
			}
			found = true
		}
		if !found {
			t.Fatal("no TV-compatible arrivals row")
		}
	}
}
