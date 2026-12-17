package external

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestTVScreensaverNewAndTrending(t *testing.T) {
	db, err := openCatalog(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	src := Source{Name: "ISP", Enabled: true, Visibility: Visibility{Published: true, TV: true}, Origin: Origin{Address: "https://private.example", IP: "192.168.1.12"}}
	hidden := Source{Name: "Web only", Enabled: true, Visibility: Visibility{Published: true}, Origin: Origin{Address: "https://other.example", IP: "192.168.1.13"}}
	for _, s := range []*Source{&src, &hidden} {
		if err = db.Create(s).Error; err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().Unix()
	day := int64(86400)
	add := func(source uint, added int64, e Entry) Item {
		t.Helper()
		it := Item{SourceID: source, Entry: e, AddedAt: added}
		if err := db.Create(&it).Error; err != nil {
			t.Fatal(err)
		}
		return it
	}
	art := func(e Entry) Entry {
		e.PosterPath, e.BannerPath = "/p.jpg", "/b.jpg"
		return e
	}
	// An old film the household is watching, films added on different
	// days, a film without artwork, a film on a source hidden from TV and a
	// series that just got a new episode.
	watched := add(src.ID, now-90*day, art(Entry{Title: "Old Favourite", Year: 2001, Rating: 6, Path: "/old.mp4", Genres: "Drama, Crime", Description: "An old film."}))
	lastWeek := add(src.ID, now-7*day, art(Entry{Title: "Last Week", Year: 2024, Rating: 7, Path: "/lw.mp4", Genres: "Drama, Crime", Description: "A recent film."}))
	today := add(src.ID, now, art(Entry{Title: "Today", Year: 2025, Rating: 5, Path: "/today.mp4"}))
	add(src.ID, now, Entry{Title: "No Art", Year: 2025, Rating: 9.9, Path: "/bare.mp4"})
	add(hidden.ID, now, art(Entry{Title: "Not On TV", Year: 2025, Rating: 9.5, Path: "/hidden.mp4"}))
	s1, e1, e2 := 1, 1, 2
	ep1 := add(src.ID, now-60*day, art(Entry{Title: "Show", Year: 2024, TMDB: 23, Season: &s1, Episode: &e1, Path: "/s1e1.mp4"}))
	add(src.ID, now-day, art(Entry{Title: "Show", Year: 2024, TMDB: 23, Season: &s1, Episode: &e2, Path: "/s1e2.mp4"}))
	if err := db.Create(&activity{SourceID: src.ID, ItemID: watched.ID, Position: 600, Duration: 6000, Played: time.Now().UnixMilli()}).Error; err != nil {
		t.Fatal(err)
	}

	bridge := tvBridge{&service{db: db, get: artServer(map[string][2]int{"/p.jpg": {400, 600}, "/b.jpg": {1280, 720}}, nil)}, TVCatalog{Occupied: func() (bool, error) { return false, nil }}}
	r := gin.New()
	g := r.Group("/api")
	g.Use(bridge.handle)
	var got *ScreensaverFeed
	g.GET("/screensaver", func(c *gin.Context) {
		got = nil
		if v, ok := c.Get("ispScreensaver"); ok {
			f := v.(ScreensaverFeed)
			got = &f
		}
		c.JSON(200, gin.H{"items": []any{}})
	})
	call := func(ua string) {
		t.Helper()
		req := httptest.NewRequest("GET", "/api/screensaver", nil)
		req.Header.Set("User-Agent", ua)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	}

	// Browsers don't get ISP slides.
	call("Mozilla/5.0")
	if got != nil {
		t.Fatalf("web screensaver got ISP titles: %+v", got)
	}

	call("okhttp/4.12.0")
	if got == nil {
		t.Fatal("no ISP titles for the TV screen saver")
	}
	ids := func(l []ScreensaverTitle) []uint {
		var out []uint
		for _, x := range l {
			out = append(out, x.ID)
		}
		return out
	}
	// New: newest addition first; the series counts from its latest episode.
	// The film the household played is left out (recently played titles
	// stay off the screen saver) and reported as played.
	wantNew := []uint{tvID(today.ID), tvID(ep1.ID) + 1, tvID(lastWeek.ID)}
	if g := ids(got.New); len(g) != len(wantNew) || g[0] != wantNew[0] || g[1] != wantNew[1] || g[2] != wantNew[2] {
		t.Fatalf("new = %v, want %v (%+v)", g, wantNew, got.New)
	}
	show := got.New[1]
	if show.Type != "series" || show.TMDB != 23 || show.Added != now-day {
		t.Fatalf("series = %+v", show)
	}
	if len(got.Played) != 1 || got.Played[0].Title != "Old Favourite" || got.Played[0].Year != 2001 || got.Played[0].Type != "movie" {
		t.Fatalf("played = %+v", got.Played)
	}
	// Trending: the best rated; movies and series take turns.
	if len(got.Trending) < 2 || got.Trending[0].ID != tvID(lastWeek.ID) || got.Trending[1].Type != "series" {
		t.Fatalf("trending = %+v", got.Trending)
	}
	lw := got.Trending[0]
	if lw.Title != "Last Week" || lw.Overview != "A recent film." || len(lw.Genres) != 2 || lw.Genres[0] != "Drama" ||
		lw.Poster == "" || lw.Backdrop == "" || lw.Added != now-7*day {
		t.Fatalf("best rated film = %+v", lw)
	}
	for _, l := range [][]ScreensaverTitle{got.New, got.Trending} {
		for _, x := range l {
			if x.Title == "No Art" || x.Title == "Not On TV" || x.Title == "Old Favourite" {
				t.Fatalf("unlisted title on the screen saver: %+v", x)
			}
		}
	}
}
