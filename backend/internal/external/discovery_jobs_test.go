package external

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/gin-gonic/gin"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDiscoveryAndOfflineFallback(t *testing.T) {
	db, err := openCatalog(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	src := Source{Name: "ISP", Enabled: true, Preference: "tmdb", Visibility: Visibility{Published: true, Home: true, Search: true, Recommendations: true, TV: true}, Origin: Origin{Address: dhakaOrigin, IP: "172.17.50.240"}}
	if err = db.Create(&src).Error; err != nil {
		t.Fatal(err)
	}
	one, two := 1, 2
	for _, e := range []Entry{
		{Title: "Sample", Year: 2024, Path: "/film.mp4"},
		{Title: "Show", Year: 2022, Path: "/one.mp4", Season: &one, Episode: &one},
		{Title: "Show", Year: 2022, Path: "/two.mp4", Season: &one, Episode: &two},
	} {
		if err = db.Create(&Item{SourceID: src.ID, Entry: e}).Error; err != nil {
			t.Fatal(err)
		}
	}
	offline := true
	s := &service{db: db, slots: make(chan struct{}, 2), get: func(_ context.Context, _ Origin, method, path, r string) (*http.Response, error) {
		if method != "HEAD" || path != "/" {
			t.Fatal("unexpected media fetch")
		}
		if offline {
			return nil, errors.New("offline")
		}
		return &http.Response{Body: io.NopCloser(strings.NewReader(""))}, nil
	}}
	count := 0
	resolve := func(e Entry) (Metadata, error) {
		count++
		return Metadata{MatchID: 42, Name: e.Title, Genres: "Drama, Mystery", Language: "bn", Actors: "Ada", Directors: "Ren", Date: "2024-05-01", Rating: 8.5, Poster: "/p.jpg", Backdrop: "/b.jpg"}, nil
	}
	now := time.Now()
	s.enrichOne(resolve, now)
	if count != 0 {
		t.Fatal("unapproved enrichment")
	}
	db.Model(&src).Update("enrich", true)
	for i := 0; i < 3; i++ {
		s.enrichOne(resolve, now)
	}
	if count != 2 {
		t.Fatalf("expected one lookup per title, got %d", count)
	}
	bridge := tvBridge{service: s}
	r := gin.New()
	g := r.Group("/api")
	s.libraryRoutes(g)
	g.GET("/overview/:id", s.browse)
	g.GET("/suggest", func(c *gin.Context) { c.JSON(200, bridge.suggestions(c)) })
	g.Use(bridge.handle)
	g.GET("/series", func(c *gin.Context) { c.JSON(200, []string{}) })
	get := func(path string) string {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/api/"+path, nil)
		req.Header.Set("User-Agent", "okhttp/4")
		r.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	for _, query := range []string{"genre=Drama", "actor=Ada", "director=Ren", "language=bn", "q=Ren", "rating=8", "surface=latest", "surface=recommended"} {
		body := get("isp/titles?" + query)
		if !strings.Contains(body, "Sample") || !strings.Contains(body, "Show") {
			t.Fatal(query, body)
		}
	}
	if body := get("isp/titles?surface=episodes"); !strings.Contains(body, `"episode":2`) {
		t.Fatal(body)
	}
	if body := get("series"); !strings.Contains(body, `"id":1600000005`) || !strings.Contains(body, "Drama") {
		t.Fatal(body)
	}
	if body := get("overview/1?q=Sample"); !strings.Contains(body, "Ada") {
		t.Fatal(body)
	}
	var suggestions []Suggestion
	if err = json.Unmarshal([]byte(get("suggest")), &suggestions); err != nil || len(suggestions) != 2 {
		t.Fatal(err, suggestions)
	}
	s.checkSources()
	if !strings.Contains(get("suggest"), "Sample") {
		t.Fatal("single failure hid provider")
	}
	s.checkSources()
	if strings.Contains(get("suggest"), "Sample") || strings.Contains(get("series"), "Show") || strings.Contains(get("isp/titles"), "Sample") {
		t.Fatal("offline source in feed")
	}
	offline = false
	s.checkSources()
	if !strings.Contains(get("suggest"), "Sample") {
		t.Fatal("recovery failed")
	}
	db.Model(&src).Update("preference", "isp_only")
	s.enrichOne(resolve, now.Add(31*24*time.Hour))
	if count != 2 || strings.Contains(get("isp/titles?genre=Drama"), "Sample") || strings.Contains(get("suggest"), "Ada") {
		t.Fatal("ISP only exposed TMDB data")
	}
}
