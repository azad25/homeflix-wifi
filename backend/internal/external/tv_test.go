package external

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestTVBridge(t *testing.T) {
	db, err := openCatalog(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	src := Source{Name: "ISP", Enabled: true, Visibility: Visibility{Published: true, Search: true, Recommendations: true}, Origin: Origin{Address: "https://private.example", IP: "192.168.1.12"}}
	if err = db.Create(&src).Error; err != nil {
		t.Fatal(err)
	}
	for j, q := range []string{"1080p", "720p", "720p", "1080p", "720p", "720p"} {
		e := Entry{Title: "Movie", Year: 2025, Quality: q, Path: fmt.Sprintf("/private/%d.mp4", j), PosterPath: "/private/poster.jpg", BannerPath: "/private/banner.jpg", Captions: []Caption{{Path: "/private/sub.vtt", Language: "en"}}}
		if j > 1 {
			season, ep := 1, max(1, j-2)
			if j == 5 {
				season, ep = 2, 1
			}
			e.Season = &season
			e.Episode = &ep
			e.Title = "Series"
			e.TMDB = 23
		}
		if err := db.Create(&Item{SourceID: src.ID, Entry: e}).Error; err != nil {
			t.Fatal(err)
		}
	}
	var last string
	s := &service{db: db, get: func(ctx context.Context, o Origin, method, path, r string) (*http.Response, error) {
		last = path
		data := "ok"
		status := 206
		if strings.HasSuffix(path, ".vtt") {
			data = "WEBVTT\n\n00:00:01.000 --> 00:00:02.000\nHello\n"
			status = 200
		}
		if strings.HasSuffix(path, ".jpg") {
			data = "\xff\xd8\xffpic"
			status = 200
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(data)), ContentLength: int64(len(data)), Header: http.Header{"Content-Type": {"video/mp4"}, "Content-Range": {"bytes 0-1/100"}}}, nil
	}}
	occupied := false
	bridge := tvBridge{s, TVCatalog{Occupied: func() (bool, error) { return occupied, nil }, Movies: func(rows []Item) map[uint]uint { return map[uint]uint{1: 77} }}}
	r := gin.New()
	g := r.Group("/api")
	g.Use(bridge.handle)
	fallback := func(c *gin.Context) { c.JSON(200, []gin.H{{"id": 77, "title": "Local"}}) }
	for _, path := range []string{"media/movies", "media/search", "media/:id", "media/:id/subtitles", "media/:id/subtitles/:trackId/file", "series", "series/:id", "series/:id/seasons", "series/:id/seasons/:season/episodes", "stream/:id/info", "stream/:id", "posters/:id", "thumbnails/:id", "preview-clips/:id", "mylist", "mylist/check/:id", "playback/progress/:id", "playback/recently-watched"} {
		g.GET("/"+path, fallback)
	}
	g.POST("/mylist/:id", fallback)
	g.DELETE("/mylist/:id", fallback)
	g.POST("/playback/progress", func(c *gin.Context) {
		var p map[string]any
		if c.ShouldBindJSON(&p) != nil || p["media_id"] != float64(77) {
			t.Error("incorrect progress reached local handler")
		}
		c.Status(201)
	})
	ua := "okhttp/4.12.0"
	call := func(method, path, body string, code int) string {
		t.Helper()
		req := httptest.NewRequest(method, "/api/"+path, strings.NewReader(body))
		req.Header.Set("User-Agent", ua)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Range", "bytes=0-1")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		v := w.Body.String()
		if w.Code != code || strings.Contains(v, "private/") || strings.Contains(v, "preview_clip_path") {
			t.Fatalf("%s status %d: %s", path, w.Code, v)
		}
		return v
	}
	get := func(path, contains string) {
		t.Helper()
		v := call("GET", path, "", 200)
		if !strings.Contains(v, contains) {
			t.Fatalf("%s missing %s: %s", path, contains, v)
		}
	}
	localOnly := func() {
		t.Helper()
		var a []map[string]any
		if json.Unmarshal([]byte(call("GET", "media/movies", "", 200)), &a) != nil || len(a) != 1 || a[0]["title"] != "Local" {
			t.Fatal(a)
		}
	}
	localOnly()
	call("GET", "stream/1600000002", "", 404)
	db.Model(&src).Update("tv", true)
	ua = "Mozilla/5.0 (Android)"
	localOnly()
	ua = "okhttp/4.12.0"
	occupied = true
	localOnly()
	call("POST", "playback/progress", `{"media_id":1600000008,"position":30,"duration":250}`, 404)
	occupied = false
	get("media/movies?limit=20", "1600000002")
	get("media/search?q=Mov", "1080p")
	get("series", "1600000007")
	get("series/1600000007/seasons", `"episode_count":2`)
	get("series/1600000007/seasons/1/episodes", "1600000008")
	get("media/1600000008", `"series_id":1600000007`)
	get("stream/1600000002/info", "/api/stream/1600000002")
	call("GET", "preview-clips/1600000008", "", 404)
	if last != "" {
		t.Fatal("browsing fetched media")
	}
	ua = "AndroidXMedia3"
	call("GET", "stream/1600000002", "", 206)
	if last != "/private/0.mp4" {
		t.Fatal(last)
	}
	get("thumbnails/1600000002", "pic")
	if last != "/private/banner.jpg" {
		t.Fatal(last)
	}
	get("media/1600000002/subtitles", "vtt")
	get("media/1600000002/subtitles/1/file", "Hello")
	ua = "okhttp/4.12.0"
	call("POST", "playback/progress", `{"media_id":77,"position":30,"duration":250}`, 201)
	call("POST", "playback/progress", `{"media_id":1600000008,"position":30,"duration":250}`, 204)
	get("playback/progress/1600000008", `"position":30`)
	get("playback/recently-watched", `"progress_seconds":30`)
	call("POST", "mylist/1600000007?type=series", "", 204)
	get("mylist/check/1600000007", `"in_list":true`)
	get("mylist", `"media_type":"series"`)
	call("DELETE", "mylist/1600000007", "", 204)
	get("mylist/check/1600000007", `"in_list":false`)
	db.Model(&src).Update("prefer_local", true)
	localOnly()
	db.Model(&src).Update("tv", false)
	call("POST", "mylist/1600000007", "", 404)
	call("GET", "stream/1600000002", "", 404)
	db.Model(&src).Update("tv", true)
	db.Model(&src).Update("published", false)
	localOnly()
	call("GET", "stream/1600000002", "", 404)
	call("POST", "playback/progress", `{"media_id":1600000008,"position":31,"duration":250}`, 404)
}
