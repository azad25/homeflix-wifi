package external

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// Every ISP slide's name, poster, backdrop and title logo describe the same
// title, and no slide goes out without a poster and a backdrop. An automatic
// TMDB match that is another film (another name, year or TMDB id) must not
// lend its backdrop or logo to the ISP row.
func TestScreensaverSlidesKeepOneTitlesData(t *testing.T) {
	db, err := openCatalog(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	src := Source{Name: "ISP", Enabled: true, Visibility: Visibility{Published: true, TV: true}, Origin: Origin{Address: "https://private.example", IP: "192.168.1.12"}}
	if err := db.Create(&src).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	add := func(n int, e Entry, auto string) Item {
		t.Helper()
		e.PosterPath, e.BannerPath = "/p.jpg", "/b.jpg"
		e.Path = fmt.Sprintf("/%d.mp4", n)
		it := Item{SourceID: src.ID, Entry: e, AddedAt: now - int64(n), AutoKey: auto}
		if err := db.Create(&it).Error; err != nil {
			t.Fatal(err)
		}
		return it
	}
	match := func(kind string, id int, name, date, art string) {
		t.Helper()
		m := Metadata{SourceID: src.ID, Identity: fmt.Sprintf("auto:%s:%d", kind, id), MatchID: id, Name: name, Date: date,
			Poster: "/" + art + "_p.jpg", Backdrop: "/" + art + "_b.jpg", Logo: "/" + art + "_l.png"}
		if err := db.Create(&m).Error; err != nil {
			t.Fatal(err)
		}
	}
	match("movie", 500, "Dhaka Express", "2019-03-01", "express")
	match("movie", 634649, "Spider-Man: No Way Home", "2021-12-15", "spidey")
	match("movie", 88, "Somebody Else", "2020-01-01", "else")
	match("movie", 949, "Heat", "1995-12-15", "heat")
	match("series", 900, "Another Show", "2010-01-01", "another")
	match("series", 1399, "Game of Thrones", "2011-04-17", "got")
	s1, e1 := 1, 1
	wrongName := add(1, Entry{Title: "Dhaka Nights", Year: 2024}, "auto:movie:500")
	right := add(2, Entry{Title: "Spiderman No Way Home", Year: 2021}, "auto:movie:634649")
	ownID := add(3, Entry{Title: "Own ID", Year: 2020, TMDB: 77}, "auto:movie:88")
	wrongYear := add(4, Entry{Title: "Heat", Year: 2024}, "auto:movie:949")
	wrongShow := add(5, Entry{Title: "My Show", Year: 2023, Season: &s1, Episode: &e1}, "auto:series:900")
	rightShow := add(6, Entry{Title: "Game of Thrones", Year: 2011, Season: &s1, Episode: &e1}, "auto:series:1399")

	bridge := tvBridge{&service{db: db, get: artServer(map[string][2]int{"/p.jpg": {400, 600}, "/b.jpg": {1280, 720}}, nil)}, TVCatalog{}}
	feed, _ := bridge.buildScreensaver(context.Background())

	isp := func(it Item, asset string) string {
		return fmt.Sprintf("/api/isp/%d/items/%d/art/%s", src.ID, it.ID, asset)
	}
	tmdb := func(size, art, kind string) string {
		return "https://image.tmdb.org/t/p/" + size + "/" + art + "_" + kind
	}
	type want struct{ poster, backdrop, logo string }
	wants := map[string]want{
		// Wrong matches: the ISP's own artwork, no TMDB logo.
		"Dhaka Nights": {isp(wrongName, "poster"), isp(wrongName, "banner"), ""},
		"Own ID":       {isp(ownID, "poster"), isp(ownID, "banner"), ""},
		"Heat":         {isp(wrongYear, "poster"), isp(wrongYear, "banner"), ""},
		"My Show":      {isp(wrongShow, "poster"), isp(wrongShow, "banner"), ""},
		// Right matches: everything from that TMDB entry.
		"Spiderman No Way Home": {tmdb("w342", "spidey", "p.jpg"), tmdb("w780", "spidey", "b.jpg"), tmdb("w500", "spidey", "l.png")},
		"Game of Thrones":       {tmdb("w342", "got", "p.jpg"), tmdb("w780", "got", "b.jpg"), tmdb("w500", "got", "l.png")},
	}
	tmdbIDs := map[string]int{"Dhaka Nights": 0, "Own ID": 77, "Heat": 0, "My Show": 0, "Spiderman No Way Home": 634649, "Game of Thrones": 1399}

	seen := map[string]bool{}
	for _, l := range [][]ScreensaverTitle{feed.New, feed.Trending} {
		for _, s := range l {
			if s.Title == "" || s.Poster == "" || s.Backdrop == "" {
				t.Fatalf("slide without a title or artwork: %+v", s)
			}
			w, ok := wants[s.Title]
			if !ok {
				t.Fatalf("unexpected slide %+v", s)
			}
			if s.Poster != w.poster || s.Backdrop != w.backdrop || s.Logo != w.logo || s.TMDB != tmdbIDs[s.Title] {
				t.Fatalf("%q mixes data from another title:\n got poster %s backdrop %s logo %s tmdb %d\nwant poster %s backdrop %s logo %s tmdb %d",
					s.Title, s.Poster, s.Backdrop, s.Logo, s.TMDB, w.poster, w.backdrop, w.logo, tmdbIDs[s.Title])
			}
			// The same title's art: ISP images of one row, or one TMDB entry.
			if strings.HasPrefix(s.Poster, "/api/isp/") && strings.TrimSuffix(s.Poster, "poster") != strings.TrimSuffix(s.Backdrop, "banner") {
				t.Fatalf("%q poster and backdrop from different rows: %+v", s.Title, s)
			}
			seen[s.Title] = true
		}
	}
	if len(seen) != len(wants) {
		t.Fatalf("slides = %v, want all of %v", seen, wants)
	}

	// A series started on the ISP (a position saved, not finished) and a film
	// played are continue watching / recently played: both leave the screen
	// saver and are reported as played.
	db.Create(&activity{SourceID: src.ID, ItemID: rightShow.ID, Position: 300, Duration: 3000})
	db.Create(&activity{SourceID: src.ID, ItemID: right.ID, Played: time.Now().UnixMilli()})
	feed, _ = bridge.buildScreensaver(context.Background())
	for _, l := range [][]ScreensaverTitle{feed.New, feed.Trending} {
		for _, s := range l {
			if s.Title == "Game of Thrones" || s.Title == "Spiderman No Way Home" {
				t.Fatalf("played title on the screen saver: %+v", s)
			}
		}
	}
	played := map[string]string{}
	for _, p := range feed.Played {
		played[p.Title] = p.Type
	}
	if len(played) != 2 || played["Game of Thrones"] != "series" || played["Spiderman No Way Home"] != "movie" {
		t.Fatalf("played = %+v", feed.Played)
	}
}

func TestMatchAgrees(t *testing.T) {
	m := Metadata{Identity: "auto:movie:1", MatchID: 1, Name: "The Matrix", Date: "1999-03-30"}
	for _, c := range []struct {
		row  Item
		want bool
	}{
		{Item{Entry: Entry{Title: "Matrix", Year: 1999}}, true},
		{Item{Entry: Entry{Title: "The Matrix (1999)", Year: 1999}}, true},
		{Item{Entry: Entry{Title: "The Matrix", Year: 2000}}, true},
		{Item{Entry: Entry{Title: "The Matrix", Year: 2003}}, false},
		{Item{Entry: Entry{Title: "The Matrix Reloaded", Year: 1999}}, false},
		{Item{Entry: Entry{Title: "Anything", TMDB: 1}}, true},
		{Item{Entry: Entry{Title: "The Matrix", Year: 1999, TMDB: 2}}, false},
	} {
		if got := matchAgrees(c.row, m, false); got != c.want {
			t.Errorf("%+v: %v, want %v", c.row.Entry, got, c.want)
		}
	}
}
