package handlers

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"homeflix-backend/internal/external"
	"homeflix-backend/internal/models"
	"homeflix-backend/internal/services"
	"homeflix-backend/internal/services/screensaver"
)

func writePNG(t *testing.T, dir, name string, w, h int) string {
	t.Helper()
	p := filepath.Join(dir, name)
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, image.NewGray(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestScreensaverLibraryPool(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := matchDB(t)
	if err := db.AutoMigrate(&models.PlaybackProgress{}, &models.RecentlyWatched{}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	poster := writePNG(t, dir, "poster.png", 400, 600)
	backdrop := writePNG(t, dir, "backdrop.png", 1280, 720)
	square := writePNG(t, dir, "square.png", 800, 800)
	tiny := writePNG(t, dir, "tiny.png", 100, 150)
	tmdbBackdrop := "https://image.tmdb.org/t/p/w1280/back.jpg"

	drama := models.Genre{Name: "Drama"}
	db.Create(&drama)
	movie := func(title string, year int, tmdb int, posterPath, backdropPath, tmdbBack string, extra func(*models.Media)) models.Media {
		t.Helper()
		m := models.Media{Title: title, Type: "movie", Year: year, TMDBID: tmdb, UUID: title, FilePath: "/" + title + ".mp4",
			PosterPath: posterPath, BackdropPath: backdropPath, TMDBBackdropURL: tmdbBack, Rating: 7, Genres: []models.Genre{drama}}
		if extra != nil {
			extra(&m)
		}
		if err := db.Create(&m).Error; err != nil {
			t.Fatal(err)
		}
		return m
	}
	good := movie("Good", 2020, 101, poster, backdrop, "", nil)
	tmdbArt := movie("TMDB Backdrop", 2019, 102, poster, "", tmdbBackdrop, nil)
	movie("Square Backdrop", 2018, 103, poster, square, "", nil)
	movie("Tiny Poster", 2017, 104, tiny, backdrop, "", nil)
	movie("No Poster", 2016, 105, "", backdrop, "", nil)
	movie("Adult", 2015, 106, poster, backdrop, "", func(m *models.Media) { m.Adult = true })
	watched := movie("Watched", 2014, 107, poster, backdrop, "", nil)

	show := models.Series{Title: "Show", Year: 2024, TMDBID: 23, UUID: "show", Rating: 8,
		TMDBPosterURL: "https://image.tmdb.org/t/p/w500/p.jpg", TMDBBackdropURL: tmdbBackdrop}
	db.Create(&show)
	db.Create(&models.Series{Title: "Artless Show", Year: 2023, UUID: "bare"})
	ep := models.Media{Title: "Pilot", Type: "episode", UUID: "ep", FilePath: "/ep.mp4", SeriesID: &show.ID}
	db.Create(&ep)
	now := time.Now()
	db.Create(&models.PlaybackProgress{UserID: "1", MediaID: watched.ID, LastWatched: now})
	db.Create(&models.PlaybackProgress{UserID: "1", MediaID: ep.ID, LastWatched: now.Add(-time.Hour)})

	saverPool.mu.Lock()
	saverPool.until = time.Time{}
	saverPool.mu.Unlock()
	t.Cleanup(func() { saverPool.until = time.Time{} })

	media := services.NewMediaService(db)
	lists := librarySaverLists(media, nil)
	keys := func(l []screensaver.Item) map[string]screensaver.Item {
		out := map[string]screensaver.Item{}
		for _, it := range l {
			out[it.Key] = it
		}
		return out
	}
	recent := keys(lists.Recent)
	if len(recent) != 3 {
		t.Fatalf("recent = %+v", lists.Recent)
	}
	g := recent[fmt.Sprintf("new:%d", good.ID)]
	if g.PosterURL != fmt.Sprintf("/api/posters/%d", good.ID) || g.BackdropURL != fmt.Sprintf("/api/backdrops/%d", good.ID) {
		t.Fatalf("good = %+v", g)
	}
	if tb := recent[fmt.Sprintf("new:%d", tmdbArt.ID)]; tb.BackdropURL != tmdbBackdrop {
		t.Fatalf("tmdb backdrop = %+v", tb)
	}
	// TMDB poster + backdrop (one TMDB entry) win over a downloaded file,
	// which may come from a title search that found another film.
	paired := models.Media{ID: 9001, Title: "Paired", Type: "movie", PosterPath: "https://image.tmdb.org/t/p/w500/pp.jpg",
		BackdropPath: backdrop, TMDBBackdropURL: tmdbBackdrop}
	if it, ok := movieSaverSlide(paired); !ok || it.PosterURL != paired.PosterPath || it.BackdropURL != tmdbBackdrop {
		t.Fatalf("paired = %+v", it)
	}
	// Recently played (progress or recently watched) is collected, not listed.
	if !lists.Played["key:"+fmt.Sprintf("new:%d", watched.ID)] || !lists.Played["key:"+fmt.Sprintf("series:%d", show.ID)] ||
		!lists.Played["tv:tmdb:23"] || lists.Played["key:"+fmt.Sprintf("new:%d", good.ID)] {
		t.Fatalf("played = %v", lists.Played)
	}
	// Genre and random picks are films of the last saverLibraryYears, at
	// most saverPerGenre per genre (here the two newest Drama rows, which
	// have no usable art), so "Watched" (2014) is left out as too old.
	if len(lists.Genres) != 0 || len(lists.Discover) != 2 {
		t.Fatalf("genres = %d, discover = %d", len(lists.Genres), len(lists.Discover))
	}
	for _, it := range lists.Discover {
		if it.Year < time.Now().Year()-saverLibraryYears {
			t.Fatalf("old film in discover: %+v", it)
		}
	}
	if s := keys(lists.Series)[fmt.Sprintf("series:%d", show.ID)]; s.MediaType != "tv" || s.PosterURL == "" || len(keys(lists.Series)) != 1 {
		t.Fatalf("series = %+v", lists.Series)
	}

	// The TV app gets the whole rotation whatever limit it asks; titles
	// appear once, library before ISP; a Coming Soon series stays.
	feed := external.ScreensaverFeed{New: []external.ScreensaverTitle{
		{ID: 1600000010, Type: "movie", Title: "Good", Year: 2020, TMDB: 101, Poster: "/p", Backdrop: "/b"},
		{ID: 1600000020, Type: "movie", Title: "ISP Only", Year: 2025, Poster: "/p", Backdrop: "/b"},
	},
		// Played on the ISP: its library copy leaves the screen saver too.
		Played: []external.PlayedTitle{{Type: "movie", Title: "TMDB Backdrop", Year: 2019}},
	}
	r := gin.New()
	r.GET("/api/screensaver", func(c *gin.Context) { c.Set("ispScreensaver", feed) }, GetScreensaver(nil, media))
	call := func(ua, enc string) (*httptest.ResponseRecorder, []screensaver.Item) {
		req := httptest.NewRequest("GET", "/api/screensaver?limit=2", nil)
		req.Header.Set("User-Agent", ua)
		req.Header.Set("Accept-Encoding", enc)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		var body io.Reader = rec.Body
		if rec.Header().Get("Content-Encoding") == "gzip" {
			zr, err := gzip.NewReader(rec.Body)
			if err != nil {
				t.Fatal(err)
			}
			body = zr
		}
		var res struct{ Items []screensaver.Item }
		if err := json.NewDecoder(body).Decode(&res); err != nil {
			t.Fatal(err)
		}
		return rec, res.Items
	}
	if _, items := call("Mozilla/5.0", ""); len(items) != 2 {
		t.Fatalf("web limit: %d slides", len(items))
	}
	_, items := call("okhttp/4.12.0", "gzip")
	got := keys(items)
	// Good (once) and ISP Only. Watched and Show were played here, TMDB
	// Backdrop on the ISP: recently played stays off the screen saver.
	if len(items) != 2 || got["isp:1600000020"].Title != "ISP Only" || got[fmt.Sprintf("new:%d", good.ID)].Title != "Good" {
		t.Fatalf("tv slides = %+v", items)
	}
	if _, dup := got["isp:1600000010"]; dup {
		t.Fatal("the ISP copy of a library film was shown too")
	}
}

func TestDedupeSaverLists(t *testing.T) {
	local := []screensaver.Item{{Key: "series:1", Kind: screensaver.KindNew, MediaType: "tv", TMDBID: 23, Title: "Show", Year: 2024}}
	isp := []screensaver.Item{
		{Key: "isp:9", Kind: screensaver.KindNew, MediaType: "tv", Title: "Show!", Year: 2024},   // same title and year
		{Key: "isp:8", Kind: screensaver.KindNew, MediaType: "movie", Title: "Show", Year: 2024}, // a film, not the series
	}
	soon := []screensaver.Item{
		{Key: "soon:tv:23", Kind: screensaver.KindComingSoon, MediaType: "tv", TMDBID: 23, Title: "Show"},
		{Key: "soon:movie:8", Kind: screensaver.KindComingSoon, MediaType: "movie", Title: "Show", Year: 2024},
	}
	more := []screensaver.Item{{Key: "soon:tv:23", Kind: screensaver.KindComingSoon, MediaType: "tv", TMDBID: 23, Title: "Show"}}
	out := dedupeSaverLists(local, isp, soon, more)
	if len(out[0]) != 1 || len(out[1]) != 1 || out[1][0].Key != "isp:8" || len(out[2]) != 1 || out[2][0].Key != "soon:tv:23" || len(out[3]) != 0 {
		t.Fatalf("out = %+v", out)
	}
}

func TestScreensaverGzipsLongAnswers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var feed external.ScreensaverFeed
	for i := 0; i < 100; i++ {
		feed.New = append(feed.New, external.ScreensaverTitle{ID: uint(1600000000 + 2*i), Type: "movie", Title: fmt.Sprintf("Film %d", i),
			Overview: "A long enough overview to make the answer worth packing.", Poster: "/p", Backdrop: "/b"})
	}
	r := gin.New()
	r.GET("/api/screensaver", func(c *gin.Context) { c.Set("ispScreensaver", feed) }, GetScreensaver(nil, nil))
	req := httptest.NewRequest("GET", "/api/screensaver", nil)
	req.Header.Set("User-Agent", "okhttp/4.12.0")
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("not packed: %v", rec.Header())
	}
	zr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	var res struct{ Items []screensaver.Item }
	if err := json.NewDecoder(zr).Decode(&res); err != nil || len(res.Items) != 100 {
		t.Fatalf("%v %d", err, len(res.Items))
	}
}
