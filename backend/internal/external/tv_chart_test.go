package external

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestTVChartPool(t *testing.T) {
	db, err := openCatalog(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	src := Source{Name: "ISP", Enabled: true, Visibility: Visibility{Published: true, TV: true, Recommendations: true}, Origin: Origin{Address: "https://private.example", IP: "192.168.1.12"}}
	if err = db.Create(&src).Error; err != nil {
		t.Fatal(err)
	}
	add := func(e Entry) Item {
		t.Helper()
		it := Item{SourceID: src.ID, Entry: e}
		if err := db.Create(&it).Error; err != nil {
			t.Fatal(err)
		}
		return it
	}
	art := func(e Entry) Entry {
		e.PosterPath, e.BannerPath = "/p.jpg", "/b.jpg"
		return e
	}
	// An old film the household watched, two encodes of it, newer films,
	// a film without artwork (never listed on TV) and a series.
	classic720 := add(art(Entry{Title: "Classic", Year: 1999, Quality: "720p", Path: "/c720.mkv"}))
	classic1080 := add(art(Entry{Title: "Classic", Year: 1999, Quality: "1080p", Path: "/c1080.mp4"}))
	var newer []Item
	for i := 0; i < 6; i++ {
		newer = append(newer, add(art(Entry{Title: fmt.Sprintf("New %d", i), Year: 2020 + i, Rating: 6 + float64(i)/2, Path: fmt.Sprintf("/n%d.mp4", i)})))
	}
	bare := add(Entry{Title: "No Art", Year: 2025, Rating: 9.9, Path: "/x.mp4"})
	s1, e1, e2 := 1, 1, 2
	ep1 := add(art(Entry{Title: "Show", Year: 2024, TMDB: 23, Season: &s1, Episode: &e1, Path: "/s1e1.mp4"}))
	ep2 := add(art(Entry{Title: "Show", Year: 2024, TMDB: 23, Season: &s1, Episode: &e2, Path: "/s1e2.mp4"}))
	now := time.Now().UnixMilli()
	for _, a := range []activity{
		{SourceID: src.ID, ItemID: classic720.ID, Position: 5000, Duration: 6000, Played: now - 3600_000},
		{SourceID: src.ID, ItemID: ep2.ID, Position: 1200, Duration: 1300, Played: now - 7200_000},
		{SourceID: src.ID, ItemID: bare.ID, Position: 100, Duration: 6000, Played: now},
	} {
		if err := db.Create(&a).Error; err != nil {
			t.Fatal(err)
		}
	}

	bridge := tvBridge{&service{db: db}, TVCatalog{Occupied: func() (bool, error) { return false, nil }}}
	r := gin.New()
	g := r.Group("/api")
	g.Use(bridge.handle)
	g.GET("/charts/top10", func(c *gin.Context) {
		v, ok := c.Get("ispChart")
		if !ok {
			c.JSON(200, gin.H{"local": true})
			return
		}
		c.JSON(200, v)
	})
	g.GET("/media/movies", func(c *gin.Context) { c.JSON(200, []gin.H{{"id": 77, "title": "Local"}}) })
	call := func(ua, path string) string {
		t.Helper()
		req := httptest.NewRequest("GET", "/api/"+path, nil)
		req.Header.Set("User-Agent", ua)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	tv := "okhttp/4.12.0"

	// Browsers keep the local chart.
	if v := call("Mozilla/5.0", "charts/top10?kind=movie"); !strings.Contains(v, `"local":true`) {
		t.Fatalf("web chart changed: %s", v)
	}

	var movies []ChartTitle
	if json.Unmarshal([]byte(call(tv, "charts/top10?kind=movie")), &movies) != nil || len(movies) == 0 {
		t.Fatal("no ISP movies in the TV chart pool")
	}
	// The watched film comes first, as the best encode the TV list shows.
	if movies[0].ID != tvID(classic1080.ID) || movies[0].Type != "movie" || len(movies[0].Plays) != 1 || movies[0].Plays[0].Position != 5000 {
		t.Fatalf("first = %+v", movies[0])
	}
	for _, m := range movies {
		if m.ID == tvID(bare.ID) || m.ID == tvID(classic720.ID) {
			t.Fatalf("unlisted title in pool: %+v", m)
		}
		if m.Type != "movie" {
			t.Fatalf("series in movie pool: %+v", m)
		}
	}
	if len(movies) != 1+len(newer) {
		t.Fatalf("pool size %d", len(movies))
	}

	var shows []ChartTitle
	if json.Unmarshal([]byte(call(tv, "charts/top10?kind=series")), &shows) != nil || len(shows) != 1 {
		t.Fatalf("series pool = %+v", shows)
	}
	if shows[0].ID != tvID(ep1.ID)+1 || shows[0].Type != "series" || len(shows[0].Plays) != 1 || shows[0].TMDB != 23 {
		t.Fatalf("series = %+v", shows[0])
	}

	// The TV movie list always carries the pool, even when the watched film
	// is older than everything a short list would show.
	var list []map[string]any
	if json.Unmarshal([]byte(call(tv, "media/movies?limit=4")), &list) != nil {
		t.Fatal("bad list")
	}
	found := false
	for _, m := range list {
		if m["id"] == float64(tvID(classic1080.ID)) {
			found = true
		}
	}
	if !found || len(list) != 4 || list[0]["title"] != "Local" {
		t.Fatalf("list = %v", list)
	}

	// A fresh scan adds an old film outside both release-date windows.
	for i := 0; i < 305; i++ {
		add(art(Entry{Title: fmt.Sprintf("Catalog %d", i), Year: 2015, Path: fmt.Sprintf("/lib%d.mp4", i)}))
	}
	old := add(art(Entry{Title: "Fresh scan", Year: 1950, Path: "/fresh.mp4"}))
	if !strings.Contains(call(tv, "media/movies?limit=300"), "Fresh scan") {
		t.Fatal("new ISP arrival missing from movie catalog")
	}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("GET", "/api/recommendations/for-you?kind=movie&unique=1", nil)
	c.Request.Header.Set("User-Agent", tv)
	for _, v := range bridge.suggestions(c) {
		if v.ID == tvID(old.ID) && !v.HistoryOnly {
			return
		}
	}
	t.Fatal("new ISP arrival missing from recommendations")
}
