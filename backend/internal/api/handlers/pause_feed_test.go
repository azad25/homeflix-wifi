package handlers

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"homeflix-backend/internal/external"
	"homeflix-backend/internal/models"
	"homeflix-backend/internal/services"
)

func TestPauseFeed(t *testing.T) {
	db := matchDB(t)
	if err := db.AutoMigrate(&models.PlaybackProgress{}, &models.RecentlyWatched{}, &models.UserRating{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	ago := func(d int) string { return now.AddDate(0, 0, -d).Format("2006-01-02") }
	poster, back := "https://image.tmdb.org/t/p/w500/p.jpg", "https://image.tmdb.org/t/p/w1280/b.jpg"
	fresh := models.Media{Title: "Fresh Film", Type: "movie", Year: now.Year(), TMDBID: 11, UUID: "f", FilePath: "/f.mkv",
		PosterPath: poster, TMDBBackdropURL: back, LogoPath: "logos/f.png"}
	old := models.Media{Title: "Old Film", Type: "movie", Year: 2001, TMDBID: 12, UUID: "o", FilePath: "/o.mkv",
		PosterPath: poster, TMDBBackdropURL: back}
	db.Create(&fresh)
	db.Create(&old)
	db.Model(&old).UpdateColumn("created_at", now.AddDate(-1, 0, 0))
	show := models.Series{Title: "Show", Year: 2020, TMDBID: 21, UUID: "s", TMDBPosterURL: poster, TMDBBackdropURL: back}
	db.Create(&show)
	db.Create(&models.Media{Title: "S2E1", Type: "episode", UUID: "e", FilePath: "/e.mkv", SeriesID: &show.ID})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		row := func(id int, title, date, genres string) string {
			return fmt.Sprintf(`{"id":%d,"title":%q,"name":%q,"poster_path":"/p%d.jpg","backdrop_path":"/b%d.jpg","release_date":%q,"first_air_date":%q,"genre_ids":[%s]}`,
				id, title, title, id, id, date, date, genres)
		}
		var rows []string
		switch {
		case r.URL.Path == "/movie/now_playing" && r.URL.Query().Get("page") == "1":
			rows = []string{row(31, "In Cinemas", ago(5), "28"), row(32, "Cartoon", ago(5), "16"), row(11, "Fresh Film", ago(40), "18")}
		case r.URL.Path == "/tv/on_the_air":
			rows = []string{row(21, "Show", ago(900), "18"), row(41, "Weekly", ago(900), "18")}
		case strings.HasSuffix(r.URL.Path, "/images"):
			fmt.Fprint(w, `{"logos":[{"file_path":"/de.png","iso_639_1":"de","vote_average":9},{"file_path":"/en.png","iso_639_1":"en","vote_average":5}]}`)
			return
		}
		fmt.Fprintf(w, `{"results":[%s]}`, strings.Join(rows, ","))
	}))
	defer srv.Close()
	services.ResetShelfCache()
	freshSaverCache.mu.Lock()
	freshSaverCache.until = time.Time{}
	freshSaverCache.mu.Unlock()
	saverGenreCache.until = time.Time{}
	t.Cleanup(func() { freshSaverCache.until = time.Time{}; saverGenreCache.until = time.Time{} })

	isp := []external.Suggestion{
		{ID: 1600000100, Type: "movie", Title: "ISP New", Href: "/movie/1600000100", Poster: "/isp/p", Backdrop: "/isp/b", Added: now.Add(-time.Hour).Unix(), TMDB: 51},
		{ID: 1600000102, Type: "movie", Title: "ISP Old", Href: "/movie/1600000102", Poster: "/isp/p", Backdrop: "/isp/b", Added: now.AddDate(0, -6, 0).Unix()},
		{ID: 1600000105, Type: "series", Title: "ISP Show", Href: "/tv-series/1600000105", Poster: "/isp/p", Date: ago(10)},
	}
	feed := buildPauseFeed(services.NewMediaService(db), services.NewTMDBServiceAt(srv.URL, "k", srv.Client()), isp, now)

	byKey := map[string]PauseItem{}
	for _, row := range feed.Rows {
		for _, it := range row.Items {
			byKey[it.Title] = it
		}
	}
	check := func(title, badge, href string) {
		t.Helper()
		it, ok := byKey[title]
		if !ok || it.Badge != badge || it.Href != href {
			t.Fatalf("%s = %+v (ok %v)", title, it, ok)
		}
	}
	check("ISP New", "JUST ADDED", "/movie/1600000100")
	check("ISP Show", "NEW SERIES", "/tv-series/1600000105")
	check("Fresh Film", "JUST ADDED", fmt.Sprintf("/movie/%d", fresh.ID))
	check("Show", "NEW EPISODES", fmt.Sprintf("/tv-series/%d", show.ID))
	check("In Cinemas", "IN THEATERS", "/tmdb-movie/31?type=movie")
	check("Weekly", "NEW EPISODES", "/tmdb-movie/41?type=tv")
	for _, gone := range []string{"ISP Old", "Old Film", "Cartoon"} {
		if _, ok := byKey[gone]; ok {
			t.Fatalf("%s should not be on the pause screen", gone)
		}
	}
	if byKey["Fresh Film"].Source != "library" || byKey["ISP New"].SourceLabel != "ISP" {
		t.Fatalf("sources: %+v %+v", byKey["Fresh Film"], byKey["ISP New"])
	}
	if len(feed.Slides) == 0 || feed.Rows[0].ID != "latest" {
		t.Fatalf("feed = %+v", feed)
	}
	for _, s := range feed.Slides {
		if s.Title == "In Cinemas" && s.Logo != "https://image.tmdb.org/t/p/w500/en.png" {
			t.Fatalf("logo = %q", s.Logo)
		}
	}
}
