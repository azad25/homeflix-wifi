package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"homeflix-backend/internal/services"
	"homeflix-backend/internal/services/screensaver"
)

func TestScreensaverFreshTitles(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recent := time.Now().AddDate(0, 0, -5).Format("2006-01-02")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/movie/now_playing" || r.URL.Query().Get("page") != "1" {
			fmt.Fprint(w, `{"results":[]}`)
			return
		}
		var rows []string
		for i := 1; i <= 30; i++ {
			rows = append(rows, fmt.Sprintf(`{"id":%d,"title":"Film %d","poster_path":"/p.jpg","backdrop_path":"/b.jpg","release_date":%q}`, i, i, recent))
		}
		fmt.Fprintf(w, `{"results":[%s]}`, strings.Join(rows, ","))
	}))
	defer srv.Close()
	services.ResetShelfCache()
	freshSaverCache.mu.Lock()
	freshSaverCache.until = time.Time{}
	freshSaverCache.mu.Unlock()
	t.Cleanup(func() { freshSaverCache.until = time.Time{} })

	r := gin.New()
	r.GET("/s", GetScreensaver(nil, nil, services.NewTMDBServiceAt(srv.URL, "k", srv.Client())))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/s?limit=24", nil))
	var body struct{ Items []screensaver.Item }
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Items) != 24 || body.Items[0].Kind != screensaver.KindComingSoon || body.Items[0].DaysUntil != 0 {
		t.Fatalf("items %d %+v", len(body.Items), body.Items)
	}

	if got := takeTurns([]screensaver.Item{{Key: "a1"}, {Key: "a2"}}, nil, []screensaver.Item{{Key: "b1"}}); len(got) != 3 || got[1].Key != "b1" {
		t.Fatalf("takeTurns %+v", got)
	}
	if got := notOwned([]screensaver.Item{{MediaType: "movie", TMDBID: 1}, {MediaType: "tv", TMDBID: 1}}, map[string]bool{"movie:1": true}); len(got) != 1 || got[0].MediaType != "tv" {
		t.Fatalf("notOwned %+v", got)
	}
}
