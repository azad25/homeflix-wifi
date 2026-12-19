package handlers

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"homeflix-backend/internal/models"
	"homeflix-backend/internal/services"
	"homeflix-backend/internal/services/screensaver"
)

func TestFreshSaverSlide(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	s := services.ShelfItem{ID: 5, MediaType: "tv", Title: " Show ", PosterPath: "/p.jpg", BackdropPath: "/b.jpg",
		Date: "2026-12-01", Rating: 7.9, GenreIDs: []int{10765, 18, 35, 80}}
	it, ok := tmdbSaverSlide(s, "New Series", now)
	if !ok || it.Key != "soon:tv:5" || it.Kind != screensaver.KindComingSoon || it.Title != "Show" || it.Year != 2026 ||
		it.DaysUntil != 0 || it.ReleaseLabel != "New Series" || it.PosterURL != "https://image.tmdb.org/t/p/w500/p.jpg" ||
		len(it.Genres) != 3 || it.Genres[0] != "Sci-Fi & Fantasy" {
		t.Fatalf("slide %+v", it)
	}
	if _, ok := tmdbSaverSlide(services.ShelfItem{ID: 6, MediaType: "movie", Title: "No poster", BackdropPath: "/b.jpg", Date: "2026-12-01"}, "", now); ok {
		t.Fatal("slide without a poster")
	}
	if !releasedWithin("2026-11-20", saverMonthDays, now) || releasedWithin("2026-10-01", saverMonthDays, now) ||
		releasedWithin("2027-01-05", saverMonthDays, now) || releasedWithin("", 30, now) {
		t.Fatal("releasedWithin")
	}
}

func TestSaverPrefs(t *testing.T) {
	p := prefsFromCounts(map[string]int{"Drama": 5, "Science Fiction": 4, "sci-fi": 2, "Comedy": 3, "Western": 1, "Nonsense": 9})
	// Sci-fi counts both spellings (6), then drama (5), then comedy (3).
	if len(p.Movie) != 3 || p.Movie[0] != 878 || p.Movie[1] != 18 || p.Movie[2] != 35 {
		t.Fatalf("movie prefs %v", p.Movie)
	}
	if len(p.TV) != 3 || p.TV[0] != 10765 {
		t.Fatalf("tv prefs %v", p.TV)
	}
	if prefsFromCounts(nil).key() != "" {
		t.Fatal("empty prefs")
	}

	db, err := gorm.Open(sqlite.Open("file:saverprefs?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.Genre{}, &models.Series{}, &models.Season{}, &models.Media{},
		&models.PlaybackProgress{}, &models.RecentlyWatched{}, &models.UserRating{}); err != nil {
		t.Fatal(err)
	}
	horror, comedy := models.Genre{Name: "Horror"}, models.Genre{Name: "Comedy"}
	db.Create(&horror)
	db.Create(&comedy)
	film := models.Media{Title: "Scary", Type: "movie", UUID: "scary", FilePath: "/s.mp4", Genres: []models.Genre{horror}}
	db.Create(&film)
	show := models.Series{Title: "Funny", UUID: "funny", Genres: []models.Genre{comedy}}
	db.Create(&show)
	ep := models.Media{Title: "Ep", Type: "episode", UUID: "ep", FilePath: "/e.mp4", SeriesID: &show.ID}
	db.Create(&ep)
	db.Create(&models.PlaybackProgress{UserID: "1", MediaID: film.ID, LastWatched: time.Now()})
	db.Create(&models.RecentlyWatched{UserID: "1", MediaID: ep.ID, WatchedAt: time.Now()})
	db.Create(&models.UserRating{UserID: 1, MediaID: film.ID, Rating: 9})
	counts := map[string]int{}
	countWatchedGenres(db, counts)
	if counts["Horror"] != 3 || counts["Comedy"] != 1 {
		t.Fatalf("counts %v", counts)
	}
}

func TestFreshSaverLists(t *testing.T) {
	now := time.Now()
	ago := func(d int) string { return now.AddDate(0, 0, -d).Format("2006-01-02") }
	var forYou string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		row := func(id int, title, date string) string {
			return fmt.Sprintf(`{"id":%d,"title":%q,"name":%q,"poster_path":"/p%d.jpg","backdrop_path":"/b%d.jpg","release_date":%q,"first_air_date":%q,"genre_ids":[18]}`,
				id, title, title, id, id, date, date)
		}
		var rows []string
		switch r.URL.Path {
		case "/movie/now_playing":
			if r.URL.Query().Get("page") == "1" {
				rows = []string{row(1, "In Theaters", ago(10)), row(2, "Old Rerelease", ago(400))}
			}
		case "/trending/movie/week":
			rows = []string{row(3, "Trending New", ago(100)), row(4, "Trending Classic", ago(9000)),
				strings.Replace(row(8, "Cartoon", ago(60)), "[18]", "[16,10751]", 1)}
		case "/tv/on_the_air":
			// An anime series: Japanese, filed under Action & Adventure only.
			anime := strings.Replace(strings.Replace(row(9, "Anime Show", ago(400)), "[18]", "[10759]", 1), "}", `,"original_language":"ja"}`, 1)
			rows = []string{row(5, "Long Runner", ago(3000)), anime}
		case "/discover/movie":
			if !strings.Contains(r.URL.Query().Get("without_genres"), "16") {
				t.Errorf("discover asks for animation: %s", r.URL.RawQuery)
			}
			if r.URL.Query().Get("with_genres") != "" {
				forYou = r.URL.Query().Get("with_genres")
				rows = []string{row(6, "For You", ago(200))}
			}
		}
		fmt.Fprintf(w, `{"results":[%s]}`, strings.Join(rows, ","))
	}))
	defer srv.Close()
	services.ResetShelfCache()
	freshSaverCache.mu.Lock()
	freshSaverCache.until = time.Time{}
	freshSaverCache.mu.Unlock()
	t.Cleanup(func() { freshSaverCache.until = time.Time{} })

	tm := services.NewTMDBServiceAt(srv.URL, "k", srv.Client())
	got := freshSaverLists(tm, saverPrefs{Movie: []int{27, 35}})
	titles := func(l []screensaver.Item) string {
		var out []string
		for _, it := range l {
			out = append(out, it.Title+"|"+it.ReleaseLabel)
		}
		return strings.Join(out, ",")
	}
	if titles(got.Month) != "In Theaters|" {
		t.Fatalf("month = %s", titles(got.Month))
	}
	if titles(got.Fresh) != "Trending New|,Long Runner|New Episodes" {
		t.Fatalf("fresh = %s", titles(got.Fresh))
	}
	if titles(got.ForYou) != "For You|,For You|" || forYou != "27|35" {
		t.Fatalf("for you = %s (%q)", titles(got.ForYou), forYou)
	}
	if freshSaverLists(nil, saverPrefs{}).Month != nil {
		t.Fatal("no TMDB, no slides")
	}
}
