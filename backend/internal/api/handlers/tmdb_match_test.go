package handlers

import (
	"context"
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"homeflix-backend/internal/external"
	"homeflix-backend/internal/models"
)

func matchDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.Genre{}, &models.Series{}, &models.Season{}, &models.Media{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestMatchLibrary(t *testing.T) {
	db := matchDB(t)
	rows := []any{
		&models.Media{Title: "Fight Club", Type: "movie", Year: 1999, TMDBID: 550, UUID: "a", FilePath: "/a.mp4"},
		&models.Media{Title: "Spider Man No Way Home", Type: "movie", Year: 2021, UUID: "b", FilePath: "/b.mp4"},
		&models.Media{Title: "Le Fabuleux Destin", OriginalTitle: "Amélie", Type: "movie", Year: 2001, UUID: "c", FilePath: "/c.mp4"},
		&models.Media{Title: "Dune", Type: "movie", Year: 2021, TMDBID: 438631, UUID: "d", FilePath: "/d.mp4"},
		&models.Media{Title: "Pilot", Type: "episode", Year: 2024, TMDBID: 23, UUID: "e", FilePath: "/e.mp4"},
		&models.Series{Title: "Show", Year: 2024, TMDBID: 23, UUID: "s1"},
		&models.Series{Title: "Old Show", Year: 1990, UUID: "s2"},
	}
	for _, r := range rows {
		if err := db.Create(r).Error; err != nil {
			t.Fatal(err)
		}
	}
	type q struct {
		series bool
		tmdb   int
		titles []string
		year   int
	}
	cases := map[string]struct {
		q    q
		href string
		by   string
	}{
		"movie by id":            {q{false, 550, nil, 0}, "/movie/1", "tmdb"},
		"movie by title":         {q{false, 634649, []string{"Spider-Man: No Way Home"}, 2021}, "/movie/2", "title"},
		"original title":         {q{false, 194, []string{"Amelie", "Amélie"}, 2001}, "/movie/3", "title"},
		"series by id":           {q{true, 23, nil, 0}, "/tv-series/1", "tmdb"},
		"series by title":        {q{true, 4000, []string{"Old Show"}, 1990}, "/tv-series/2", "title"},
		"episode is not a movie": {q{false, 23, nil, 0}, "", ""},
		"wrong year":             {q{false, 634649, []string{"Spider-Man: No Way Home"}, 2020}, "", ""},
		"other tmdb title":       {q{false, 999, []string{"Dune"}, 2021}, "", ""},
		"movie is not a series":  {q{true, 550, []string{"Fight Club"}, 1999}, "", ""},
	}
	for name, c := range cases {
		m := matchLibrary(db, c.q.series, c.q.tmdb, c.q.titles, c.q.year)
		if c.href == "" {
			if m != nil {
				t.Errorf("%s: matched %+v", name, m)
			}
			continue
		}
		if m == nil || m.Href != c.href || m.By != c.by {
			t.Errorf("%s: got %+v, want %s by %s", name, m, c.href, c.by)
		}
	}
}

func TestTMDBTitleYear(t *testing.T) {
	titles, year := tmdbTitleYear(map[string]interface{}{"title": "Amelie", "original_title": "Amélie", "release_date": "2001-04-25"}, false)
	if len(titles) != 2 || titles[1] != "Amélie" || year != 2001 {
		t.Fatalf("movie: %v %d", titles, year)
	}
	titles, year = tmdbTitleYear(map[string]interface{}{"name": "Show", "first_air_date": ""}, true)
	if len(titles) != 1 || titles[0] != "Show" || year != 0 {
		t.Fatalf("series: %v %d", titles, year)
	}
}

func TestTMDBMatchesAsksISPWithBothTitles(t *testing.T) {
	gin.SetMode(gin.TestMode)
	prev := external.MatchTMDB
	defer func() { external.MatchTMDB = prev }()
	var asked []string
	external.MatchTMDB = func(_ context.Context, series bool, tmdb int, title string, year int, tv bool) *external.TMDBMatch {
		asked = append(asked, fmt.Sprintf("%t/%d/%s/%d/%t", series, tmdb, title, year, tv))
		if title == "Amélie" {
			return &external.TMDBMatch{Href: "/movie/1600000002", ID: 1600000002, Type: "movie", By: "title"}
		}
		return nil
	}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("GET", "/api/tmdb-movie/194?type=movie", nil)
	c.Request.Header.Set("User-Agent", "okhttp/4.12.0")
	got := tmdbMatches(c, nil, false, 194, []string{"Amelie", "Amélie"}, 2001)
	if got.Local != nil || got.ISP == nil || got.ISP.ID != 1600000002 {
		t.Fatalf("got %+v", got)
	}
	if len(asked) != 2 || asked[0] != "false/194/Amelie/2001/true" || asked[1] != "false/194/Amélie/2001/true" {
		t.Fatalf("asked %v", asked)
	}
}
