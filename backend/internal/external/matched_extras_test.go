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
	"time"

	"github.com/gin-gonic/gin"
)

func TestMatchedExtras(t *testing.T) {
	db, err := openCatalog(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	src := Source{Name: "ISP", Enabled: true, Preference: "isp", Visibility: Visibility{Enrich: true, Published: true, Home: true, Search: true, Recommendations: true, TV: true}, Origin: Origin{Address: dhakaOrigin, IP: "172.17.50.240"}}
	if err = db.Create(&src).Error; err != nil {
		t.Fatal(err)
	}
	one, two := 1, 2
	for _, e := range []Entry{
		{Title: "Hawa", Year: 2022, Path: "/hawa.mp4", PosterPath: "/poster.jpg"},
		{Title: "Show", Year: 2021, Path: "/s1e1.mp4", Season: &one, Episode: &one, PosterPath: "/show.jpg", BannerPath: "/show-b.jpg"},
		{Title: "Show", Year: 2021, Path: "/s1e2.mp4", Season: &one, Episode: &two, PosterPath: "/show.jpg", BannerPath: "/show-b.jpg"},
	} {
		if err = db.Create(&Item{SourceID: src.ID, Entry: e}).Error; err != nil {
			t.Fatal(err)
		}
	}
	s := &service{db: db, slots: make(chan struct{}, 2), get: func(context.Context, Origin, string, string, string) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("\xff\xd8\xffpic")), Header: http.Header{"Content-Type": {"image/jpeg"}}}, nil
	}}
	var seen []Entry
	resolve := func(e Entry) (Metadata, error) {
		seen = append(seen, e)
		if e.Season == nil {
			return Metadata{MatchID: 11, Name: "Hawa", Poster: "/p.jpg", Backdrop: "/b.jpg", Trailer: "abcDEF123", People: `{"cast":[{"id":1,"name":"Ada","character":"Rina","image_url":"https://image.tmdb.org/t/p/w185/a.jpg","order":0}],"crew":[]}`}, nil
		}
		return Metadata{MatchID: 22, Name: "Show", Trailer: "bad key!", Episodes: []EpisodeInfo{{Season: 1, Episode: 1, Name: "Pilot", Overview: "It starts.", Still: "/s1.jpg"}, {Season: 1, Episode: 2, Name: "Second"}}}, nil
	}
	bridge := tvBridge{s, TVCatalog{}}
	r := gin.New()
	g := r.Group("/api")
	s.libraryRoutes(g)
	g.Use(bridge.handle)
	g.GET("/overview", func(c *gin.Context) { s.overview(c, true) })
	fallback := func(c *gin.Context) { c.JSON(200, []gin.H{}) }
	for _, path := range []string{"media/movies", "media/:id", "media/:id/cast-images", "series/:id/seasons/:season/episodes", "episode-stills/:id"} {
		g.GET("/"+path, fallback)
	}
	call := func(path string, code int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest("GET", "/api/"+path, nil)
		req.Header.Set("User-Agent", "okhttp/4.12.0")
		req.Header.Set("X-HomeFlix-Viewer", "1")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != code {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		return w
	}
	movie, episode := tvID(1), tvID(2)
	series := episode + 1
	// A poster alone is not enough to be listed.
	if body := call("media/movies", 200).Body.String(); strings.Contains(body, "Hawa") {
		t.Fatal("movie without a banner listed", body)
	}
	// The library grid shows posters, so there it is enough.
	if body := call("isp/titles", 200).Body.String(); !strings.Contains(body, "Hawa") || !strings.Contains(body, "Show") {
		t.Fatal(body)
	}
	if body := call("isp/titles?surface=home", 200).Body.String(); strings.Contains(body, "Hawa") || !strings.Contains(body, "Show") {
		t.Fatal(body)
	}
	overview := func() libraryCounts {
		t.Helper()
		var doc struct {
			Configured bool             `json:"configured"`
			Sources    []sourceOverview `json:"sources"`
		}
		if err := json.Unmarshal(call("overview", 200).Body.Bytes(), &doc); err != nil || !doc.Configured || len(doc.Sources) != 1 {
			t.Fatal(err, doc)
		}
		return doc.Sources[0].Library
	}
	if n := overview(); n != (libraryCounts{Movies: 1, Series: 1, Episodes: 2, Versions: 3, Waiting: 2, Hidden: 1}) {
		t.Fatalf("%+v", n)
	}
	now := time.Now()
	for i := 0; i < 3; i++ {
		s.enrichOne(resolve, now)
	}
	if len(seen) != 2 || fmt.Sprint(seen[0].Seasons) != "[]" && seen[0].Season == nil || seen[1].Season == nil || fmt.Sprint(seen[1].Seasons) != "[1]" {
		t.Fatalf("lookups %+v", seen)
	}
	if n := overview(); n != (libraryCounts{Movies: 1, Series: 1, Episodes: 2, Versions: 3, Matched: 2, Trailers: 1}) {
		t.Fatalf("%+v", n)
	}
	if body := call("media/movies", 200).Body.String(); !strings.Contains(body, "Hawa") || !strings.Contains(body, `"banner_path":"https://image.tmdb.org/t/p/w780/b.jpg"`) {
		t.Fatal("matched movie missing", body)
	}
	body := call(fmt.Sprintf("media/%d", movie), 200).Body.String()
	for _, want := range []string{`"tmdb_trailer_url":"https://www.youtube.com/watch?v=abcDEF123"`, `"tmdb_id":11`} {
		if !strings.Contains(body, want) {
			t.Fatal(want, body)
		}
	}
	if body := call(fmt.Sprintf("media/%d/cast-images", movie), 200).Body.String(); !strings.Contains(body, `"name":"Ada"`) || !strings.Contains(body, `"crew":[]`) {
		t.Fatal(body)
	}
	if body := call(fmt.Sprintf("media/%d/cast-images", episode), 200).Body.String(); body != `{"cast":[],"crew":[]}` {
		t.Fatal(body)
	}
	body = call(fmt.Sprintf("series/%d/seasons/1/episodes", series), 200).Body.String()
	for _, want := range []string{`"episode_title":"Pilot"`, `"episode_title":"Second"`, `"episode_still_path":"https://image.tmdb.org/t/p/w300/s1.jpg"`, `"description":"It starts."`} {
		if !strings.Contains(body, want) {
			t.Fatal(want, body)
		}
	}
	if strings.Contains(body, "tmdb_trailer_url") {
		t.Fatal("invalid trailer key passed through", body)
	}
	if w := call(fmt.Sprintf("episode-stills/%d", episode), 302); w.Header().Get("Location") != "https://image.tmdb.org/t/p/w300/s1.jpg" {
		t.Fatal(w.Header())
	}
	// Episode two has no still: the provider artwork stays the fallback.
	call(fmt.Sprintf("episode-stills/%d", tvID(3)), 200)

	// The one-time recheck queues unmatched titles first, then matched ones,
	// and a re-match reuses the earlier TMDB id.
	db.Model(&Item{}).Where("id=1").Update("auto_after", now.Add(40*24*time.Hour).Unix())
	if err := recheckMatches(db); err != nil {
		t.Fatal(err)
	}
	var after []int64
	db.Model(&Item{}).Order("id").Pluck("auto_after", &after)
	if fmt.Sprint(after) != "[1 1 1]" {
		t.Fatal(after)
	}
	db.Model(&Metadata{}).Where("identity=?", "auto:movie:11").Update("logo", "/logo.png")
	seen = nil
	s.enrichOne(resolve, now)
	if len(seen) != 1 || seen[0].Known != 11 {
		t.Fatalf("re-match %+v", seen)
	}
	var logo string
	db.Model(&Metadata{}).Where("identity=?", "auto:movie:11").Pluck("logo", &logo)
	if logo != "/logo.png" {
		t.Fatal("re-match dropped the logo")
	}
}

func TestEnrichClaim(t *testing.T) {
	db, err := openCatalog(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	src := Source{Name: "ISP", Enabled: true, Preference: "tmdb", Visibility: Visibility{Enrich: true, Published: true}, Origin: Origin{Address: dhakaOrigin, IP: "172.17.50.240"}}
	db.Create(&src)
	for i := 0; i < 12; i++ {
		db.Create(&Item{SourceID: src.ID, Entry: Entry{Title: fmt.Sprintf("Film %d", i), Year: 2020 + i%3, Path: fmt.Sprintf("/%d.mp4", i)}})
	}
	s := &service{db: db}
	calls := map[string]int{}
	done := make(chan bool)
	var mu = make(chan struct{}, 1)
	resolve := func(e Entry) (Metadata, error) {
		mu <- struct{}{}
		calls[e.Title]++
		<-mu
		time.Sleep(5 * time.Millisecond)
		return Metadata{}, ErrNoMatch
	}
	now := time.Now()
	for w := 0; w < 3; w++ {
		go func() {
			for i := 0; i < 10; i++ {
				s.enrichOne(resolve, now)
			}
			done <- true
		}()
	}
	for w := 0; w < 3; w++ {
		<-done
	}
	if len(calls) != 12 {
		t.Fatalf("checked %d of 12", len(calls))
	}
	for title, n := range calls {
		if n != 1 {
			t.Fatalf("%s looked up %d times", title, n)
		}
	}
}
