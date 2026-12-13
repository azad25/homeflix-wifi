package external

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// The web app reuses the virtual-ID bridge, so ISP titles open in the regular
// movie and series pages and play in the regular HomeFlix player.
func TestWebBridge(t *testing.T) {
	db, err := openCatalog(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	// Show in HomeFlix only: no TV feed, no Home screen.
	src := Source{Name: "ISP", Enabled: true, Preference: "tmdb", Visibility: Visibility{Published: true, Enrich: true}, Origin: Origin{Address: "https://private.example", IP: "192.168.1.12"}}
	if err = db.Create(&src).Error; err != nil {
		t.Fatal(err)
	}
	for j, q := range []string{"720p", "1080p", "720p", "720p"} {
		e := Entry{Title: "Movie", Year: 2025, Quality: q, Path: fmt.Sprintf("/private/%d.mp4", j)}
		item := Item{SourceID: src.ID, Entry: e}
		if j > 1 {
			season, ep := 1, j-1
			item.Season, item.Episode, item.Title, item.TMDB = &season, &ep, "Series", 23
			item.AutoKey = "auto:series:23"
		}
		if err := db.Create(&item).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Create(&Metadata{SourceID: src.ID, Identity: "auto:series:23", MatchID: 23, Name: "Series", Date: "2024-01-01"}).Error; err != nil {
		t.Fatal(err)
	}
	s := &service{db: db, slots: make(chan struct{}, 2), get: func(ctx context.Context, o Origin, method, path, r string) (*http.Response, error) {
		return &http.Response{StatusCode: 206, Body: io.NopCloser(strings.NewReader("ok")), ContentLength: 2, Header: http.Header{"Content-Type": {"video/mp4"}, "Content-Range": {"bytes 0-1/100"}}}, nil
	}}
	occupied := false
	catalog := TVCatalog{Occupied: func() (bool, error) { return occupied, nil }}
	bridge := tvBridge{s, catalog}
	s.catalog = &bridge.localCatalog

	r := gin.New()
	g := r.Group("/api")
	g.Use(bridge.handle)
	local := func(c *gin.Context) { c.JSON(200, []gin.H{{"id": 77, "title": "Local"}}) }
	for _, path := range []string{"media/movies", "media/:id", "series/:id", "series/:id/logo", "series/:id/seasons/:season/episodes", "stream/:id", "mylist", "playback/progress/:id", "playback/recently-watched"} {
		g.GET("/"+path, local)
	}
	g.POST("/mylist/:id", local)
	g.POST("/playback/progress", func(c *gin.Context) { c.Status(201) })

	site := "same-site"
	call := func(method, path, body string, code int) string {
		t.Helper()
		req := httptest.NewRequest(method, "/api/"+path, strings.NewReader(body))
		req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) Chrome/131.0")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Range", "bytes=0-1")
		if site != "" {
			req.Header.Set("Sec-Fetch-Site", site)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != code || strings.Contains(w.Body.String(), "private/") {
			t.Fatalf("%s %s status %d: %s", method, path, w.Code, w.Body.String())
		}
		return w.Body.String() + w.Header().Get("Location")
	}
	has := func(v, want string) {
		t.Helper()
		if !strings.Contains(v, want) {
			t.Fatalf("missing %s in %s", want, v)
		}
	}

	// Large browse lists stay local on the web.
	has(call("GET", "media/movies", "", 200), `"Local"`)
	has(call("GET", "media/1600000004", "", 200), `"quality":"1080p"`)
	has(call("GET", "series/1600000007/seasons/1/episodes", "", 200), "1600000008")
	call("GET", "stream/1600000004", "", 206)

	// Progress and My List from the browser.
	site = ""
	call("POST", "playback/progress", `{"media_id":1600000004,"position":30,"duration":250}`, 403)
	site = "cross-site"
	call("POST", "playback/progress", `{"media_id":1600000004,"position":30,"duration":250}`, 403)
	site = "same-site"
	call("POST", "playback/progress", `{"media_id":1600000004,"position":30,"duration":250}`, 204)
	// Opening a title posts 0/1; it must not erase progress or mark it watched.
	call("POST", "playback/progress", `{"media_id":1600000004,"position":0,"duration":1}`, 204)
	has(call("GET", "playback/progress/1600000004", "", 200), `"position":30`)
	call("POST", "mylist/1600000004", "", 204)
	// Saved titles are keyed by their first version.
	has(call("GET", "mylist", "", 200), `"media_id":1600000002`)
	has(call("GET", "mylist", "", 200), `"Local"`)
	// Continue Watching follows the Home screen switch.
	if v := call("GET", "playback/recently-watched", "", 200); strings.Contains(v, "1600000004") {
		t.Fatal(v)
	}
	db.Model(&src).Update("home", true)
	has(call("GET", "playback/recently-watched", "", 200), `"progress_seconds":30`)

	// Links: the best movie version and the series anchor.
	var items []Item
	db.Order("id").Find(&items)
	views, err := s.presentItems([]Item{items[0], items[3]})
	if err != nil {
		t.Fatal(err)
	}
	s.link([]Item{items[0], items[3]}, views)
	if views[0].Href != "/movie/1600000004" || views[1].Href != "/tv-series/1600000007" {
		t.Fatal(views[0].Href, views[1].Href)
	}
	occupied = true
	s.link([]Item{items[0]}, views[:1])
	if views[0].Href != "/isp/1/1" {
		t.Fatal(views[0].Href)
	}
	occupied = false

	// Logos: filled once in the background, then served to both apps.
	looked := 0
	lookup := func(id int, series bool) (string, error) {
		looked++
		if id != 23 || !series {
			t.Fatal(id, series)
		}
		return "/logo.png", nil
	}
	s.logoOne(lookup)
	s.logoOne(lookup)
	if looked != 1 {
		t.Fatal("logo requested", looked)
	}
	has(call("GET", "media/1600000008", "", 200), `"logo_path":"https://image.tmdb.org/t/p/w500/logo.png"`)
	has(call("GET", "series/1600000007/logo", "", 302), "https://image.tmdb.org/t/p/w500/logo.png")

	// Clearing "Show in HomeFlix" removes web access.
	db.Model(&src).Update("published", false)
	call("GET", "media/1600000004", "", 404)
	call("GET", "stream/1600000004", "", 404)
}
