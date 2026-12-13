package external

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestProviderPaths(t *testing.T) {
	for _, v := range []string{"https://bad.example/server1/Movies/a.mp4", "//bad/server1/Movies/a.mp4", "/server1/Movies/%2e%2e/admin.mp4", "/server1/Movies/a.mp4?key=secret", "/api/admin.mp4", "/server1/Tv_Shows/a.html"} {
		if providerPath(v, true) != "" {
			t.Fatal(v)
		}
	}
	if dhakaFeed.MatchString(feedPath("movies", 1)+"&redirect=x") || dhakaFeed.MatchString(feedPath("movies", 0)) || !dhakaFeed.MatchString(feedPath("tv_series", 86)) {
		t.Fatal("unsafe catalog query")
	}
	if got := providerPath("server1/Tv_Shows/Hindi/Show-(2020-)/Season 05/S5E6.mp4", true); got != "/server1/Tv_Shows/Hindi/Show-(2020-)/Season%2005/S5E6.mp4" {
		t.Fatal(got)
	}
}

func TestProviderIndex(t *testing.T) {
	db, err := openCatalog(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	src := Source{Enabled: true, Origin: Origin{Address: dhakaOrigin, IP: "172.17.50.240"}}
	if err := db.Create(&src).Error; err != nil {
		t.Fatal(err)
	}
	s := service{db: db}
	s.get = func(_ context.Context, o Origin, method, path, r string) (*http.Response, error) {
		if method != "GET" || o != src.Origin || r != "" {
			return nil, fmt.Errorf("invalid provider request")
		}
		var body string
		switch path {
		case feedPath("movies", 1), feedPath("movies", 2):
			n := 1
			if path == feedPath("movies", 2) {
				n = 2
			}
			body = fmt.Sprintf(`{"success":true,"results":{"movies":{"current_page":%d,"last_page":2,"data":[{"title":"Film","year":"2026","image":"https://dhakamovie.com/uploads/poster.jpg","rating":"5.40","quality":"1080p","stream_url":"https://dhakamovie.com/server1/Movies/Film%%20%%282026%%29/a.mkv"}]},"series":[]}}`, n)
		case feedPath("tv_series", 1):
			body = `{"success":true,"results":{"movies":[],"series":{"current_page":1,"last_page":1,"total":1,"data":[{"slug":"show"}]}}}`
		case "/api/tv-series/show":
			body = `{"title":"Show","tmdb_key":"100","rating":8,"poster_url":"/uploads/show.jpg","property":{"backdrop_path":"/uploads/bg.jpg"},"seasons":[{"season_number":5,"episodes":[{"episode_number":6,"file_url":"","property":{"file_path":"server1/Tv_Shows/Show/Season 05/E6.mp4","runtime":35,"video_quality":"1080P"}}]}]}`
		default:
			return nil, fmt.Errorf("unexpected request: %s", path)
		}
		return &http.Response{Body: io.NopCloser(strings.NewReader(body))}, nil
	}
	j := providerIndex{SourceID: src.ID, Phase: "Scanning"}
	for step := 0; step < 4; step++ {
		entries, err := s.indexStep(context.Background(), src, &j)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.checkpoint(&j, entries); err != nil {
			t.Fatal(err)
		}
		j = providerIndex{}
		if err := db.First(&j).Error; err != nil {
			t.Fatal(err)
		}
	}
	if !j.done() || j.Added != 2 || j.Movies != 2 || j.Episodes != 1 {
		t.Fatalf("%+v", j)
	}
	var items []Item
	if err := db.Order("id").Find(&items).Error; err != nil || len(items) != 2 || items[0].PosterPath != "/uploads/poster.jpg" || items[0].Year != 2026 || items[1].TMDB != 100 || *items[1].Season != 5 || *items[1].Episode != 6 || items[1].Runtime != 35 || items[1].BannerPath != "/uploads/bg.jpg" {
		t.Fatalf("%+v %v", items, err)
	}
	if err := db.Delete(&j).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.startIndex(src, false); err != nil {
		t.Fatal(err)
	}
	if err := s.startIndex(src, true); err != nil || len(s.workers) != 1 {
		t.Fatal("concurrent job")
	}
	deadline := time.Now().Add(9 * time.Second)
	for time.Now().Before(deadline) {
		var job providerIndex
		if db.First(&job).Error == nil && job.Phase == "Completed" {
			if job.Added != 0 || job.Episodes != 1 {
				t.Fatalf("%+v", job)
			}
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("background scan failed to finish")
}

func TestStopAndResumeIndex(t *testing.T) {
	db, err := openCatalog(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	src := Source{ID: 1, Enabled: true, Origin: Origin{Address: dhakaOrigin}}
	s := service{db: db}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.startIndex(src, false); err != nil {
		t.Fatal(err)
	}
	if err := s.stopIndex(src.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.startIndex(src, false); err != nil || len(s.workers) > 0 {
		t.Fatal("manual stop lost on restart")
	}
	if err := s.startIndex(src, true); err != nil || len(s.workers) != 1 {
		t.Fatal("could not resume")
	}
	if err := s.stopIndex(src.ID); err != nil {
		t.Fatal(err)
	}
	var j providerIndex
	if err := db.First(&j).Error; err != nil || j.Phase != "Stopped" {
		t.Fatal("missing stop checkpoint")
	}
}
