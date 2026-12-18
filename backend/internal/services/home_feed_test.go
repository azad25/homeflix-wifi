package services

import (
	"testing"
	"time"

	"gorm.io/gorm"

	"homeflix-backend/internal/models"
)

func homeMovie(db *gorm.DB, t *testing.T, title string, released time.Time, added time.Time, rating float64, trailer bool) models.Media {
	t.Helper()
	m := models.Media{UUID: title, Title: title, Type: "movie", Year: released.Year(), ReleaseDate: released, Rating: rating,
		GenreNames: []string{"Action"}, Language: "en", FilePath: "/m/" + title, TMDBBackdropURL: "https://img/" + title}
	if trailer {
		m.TMDBTrailerURL = "https://www.youtube.com/watch?v=abcdefghijk"
	}
	if err := db.Create(&m).Error; err != nil {
		t.Fatal(err)
	}
	db.Model(&m).UpdateColumn("created_at", added)
	return m
}

func homeShow(db *gorm.DB, t *testing.T, title string, released time.Time, added time.Time) models.Series {
	t.Helper()
	s := models.Series{Title: title, Year: released.Year(), ReleaseDate: released, Rating: 8, GenreNames: []string{"Drama"},
		TMDBBackdropURL: "https://img/" + title, TMDBTrailerURL: "https://youtu.be/abcdefghijk"}
	if err := db.Create(&s).Error; err != nil {
		t.Fatal(err)
	}
	db.Model(&s).UpdateColumn("created_at", added)
	return s
}

func homeRow(res *HomeFeedResult, id string) []string {
	for _, r := range res.Rows {
		if r.ID == id {
			out := []string{}
			for _, it := range r.Items {
				out = append(out, it.Title)
			}
			return out
		}
	}
	return nil
}

func TestHomeFeedLeadsWithNewAndRecent(t *testing.T) {
	db := newTasteTestDB(t)
	now := time.Now()
	day := 24 * time.Hour
	old := homeMovie(db, t, "Old Classic", now.AddDate(-30, 0, 0), now.Add(-2*day), 9.5, true)
	homeMovie(db, t, "Older Hit", now.AddDate(-12, 0, 0), now.Add(-200*day), 9, true)
	homeMovie(db, t, "Brand New", now.Add(-20*day), now.Add(-3*day), 7, true)
	homeMovie(db, t, "Last Year", now.Add(-300*day), now.Add(-100*day), 7.5, true)
	homeMovie(db, t, "New No Trailer", now.Add(-40*day), now.Add(-1*day), 7, false)
	watched := homeMovie(db, t, "Watched New", now.Add(-10*day), now.Add(-5*day), 8, true)
	homeMovie(db, t, "Another New", now.Add(-60*day), now.Add(-60*day), 6.5, true)
	homeShow(db, t, "New Show", now.Add(-90*day), now.Add(-4*day))
	homeShow(db, t, "Second Show", now.Add(-400*day), now.Add(-30*day))
	watch(db, t, watched, 100, 2*day)

	res, err := NewTasteService(db).HomeFeed("1", HomeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Personalized {
		t.Fatal("one finished title should personalise the feed")
	}
	// Hero: newest titles with trailers, about two films per series,
	// nothing finished and nothing older than the hero window.
	var kinds []string
	for _, it := range res.Hero {
		kinds = append(kinds, it.Type)
		if it.Title == "Watched New" || it.Title == "Old Classic" || it.Title == "Older Hit" || it.Title == "New No Trailer" {
			t.Errorf("hero has %q", it.Title)
		}
	}
	if len(kinds) < 3 || kinds[0] != "movie" || kinds[1] != "movie" || kinds[2] != "series" {
		t.Errorf("hero kinds = %v, want movie, movie, series first", kinds)
	}
	// New releases: films only, newest release first, finished ones included.
	got := homeRow(res, "new-releases")
	want := []string{"Watched New", "Brand New", "New No Trailer", "Another New", "Last Year"}
	if len(got) != len(want) {
		t.Fatalf("new releases = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("new releases = %v, want %v", got, want)
		}
	}
	// Recently added: newest arrival first, within 45 days, both kinds.
	got = homeRow(res, "recently-added")
	if len(got) < 3 || got[0] != "New No Trailer" || got[1] != "Old Classic" || got[2] != "Brand New" {
		t.Errorf("recently added = %v", got)
	}
	// Recommended: no finished title, and the 30-year-old film (even just
	// added, rated 9.5) ranks below every new one.
	rec := homeRow(res, "recommended")
	pos := map[string]int{}
	for i, title := range rec {
		pos[title] = i
	}
	if _, ok := pos["Watched New"]; ok {
		t.Errorf("recommended has a finished title: %v", rec)
	}
	if i, ok := pos["Old Classic"]; ok && i < pos["New No Trailer"] {
		t.Errorf("old film ranked above new ones: %v", rec)
	}
	// Top rated only lists titles from the last 10 years.
	for _, title := range homeRow(res, "top-rated") {
		if title == old.Title || title == "Older Hit" {
			t.Errorf("top rated has %q", title)
		}
	}
	if s := homeRow(res, "series"); len(s) != 2 {
		t.Errorf("series row = %v", s)
	}
}

func TestHomeScoreParts(t *testing.T) {
	now := time.Now()
	u := &tasteUnit{kind: "movie", rating: 8, createdAt: now}
	s := homeScore(u, now.AddDate(-1, 0, 0), 0, 0, false, false, now)
	if s.Fresh < 0.49 || s.Fresh > 0.51 || s.Added < 0.99 || s.Quality != 0.8 {
		t.Errorf("parts = %+v", s)
	}
	oldS := homeScore(u, now.AddDate(-30, 0, 0), 0, 0, false, false, now)
	if oldS.Total >= s.Total*0.6 {
		t.Errorf("30-year-old title not held back: %v vs %v", oldS.Total, s.Total)
	}
	tr := homeScore(u, now.AddDate(-1, 0, 0), 0, 0, true, false, now)
	if tr.Trend != 1 || tr.Total <= s.Total {
		t.Errorf("trending = %+v", tr)
	}
}
