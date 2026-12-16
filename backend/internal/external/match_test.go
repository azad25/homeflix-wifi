package external

import (
	"context"
	"testing"
)

func TestNormalTitle(t *testing.T) {
	for in, want := range map[string]string{
		"Spider-Man: No Way Home": "spider man no way home",
		"  Fast & Furious ":       "fast and furious",
		"Ocean's Eleven":          "ocean s eleven",
		"The Office":              "the office",
		"!!!":                     "",
	} {
		if got := NormalTitle(in); got != want {
			t.Errorf("NormalTitle(%q) = %q, want %q", in, got, want)
		}
	}
	if NormalTitle("The Office") == NormalTitle("Office") {
		t.Error("articles must not be dropped")
	}
}

func TestMatchTMDB(t *testing.T) {
	db, err := openCatalog(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	tvSrc := Source{Name: "BDIX", Enabled: true, Visibility: Visibility{Published: true, TV: true}, Origin: Origin{Address: "https://private.example", IP: "192.168.1.12"}}
	webSrc := Source{Name: "Web only", Enabled: true, Visibility: Visibility{Published: true}, Origin: Origin{Address: "https://other.example", IP: "192.168.1.13"}}
	for _, s := range []*Source{&tvSrc, &webSrc} {
		if err = db.Create(s).Error; err != nil {
			t.Fatal(err)
		}
	}
	add := func(src uint, e Entry) Item {
		t.Helper()
		e.PosterPath, e.BannerPath = "/p.jpg", "/b.jpg"
		it := Item{SourceID: src, Entry: e}
		if err := db.Create(&it).Error; err != nil {
			t.Fatal(err)
		}
		return it
	}
	fight720 := add(tvSrc.ID, Entry{Title: "Fight Club", Year: 1999, TMDB: 550, Quality: "720p", Path: "/fc720.mkv"})
	fight1080 := add(tvSrc.ID, Entry{Title: "Fight Club", Year: 1999, TMDB: 550, Quality: "1080p", Path: "/fc1080.mp4"})
	spidey := add(tvSrc.ID, Entry{Title: "Spider Man - No Way Home", Year: 2021, Path: "/nwh.mp4"})
	add(tvSrc.ID, Entry{Title: "Dune", Year: 2021, TMDB: 438631, Path: "/dune.mp4"})
	webOnly := add(webSrc.ID, Entry{Title: "Web Film", Year: 2020, TMDB: 777, Path: "/web.mp4"})
	s1, e1, e2 := 1, 1, 2
	ep1 := add(tvSrc.ID, Entry{Title: "Show", Year: 2024, TMDB: 23, Season: &s1, Episode: &e1, Path: "/s1e1.mp4"})
	add(tvSrc.ID, Entry{Title: "Show", Year: 2024, TMDB: 23, Season: &s1, Episode: &e2, Path: "/s1e2.mp4"})

	s := &service{db: db, catalog: &TVCatalog{Occupied: func() (bool, error) { return false, nil }}}
	ctx := context.Background()

	// By TMDB id: the best version, as the TV list and the web page open it.
	m := s.matchTMDB(ctx, false, 550, "Fight Club", 1999, false)
	if m == nil || m.By != "tmdb" || m.Type != "movie" || m.ID != tvID(fight1080.ID) || m.Href != "/movie/"+decimal(tvID(fight1080.ID)) || m.Provider != "BDIX" {
		t.Fatalf("by id = %+v (720p is %d)", m, fight720.ID)
	}
	// TMDB movie and series ids are separate: movie 23 is not the show.
	if m := s.matchTMDB(ctx, false, 23, "", 0, false); m != nil {
		t.Fatalf("movie 23 matched %+v", m)
	}
	// Series open their series page.
	if m := s.matchTMDB(ctx, true, 23, "Show", 2024, false); m == nil || m.Type != "series" || m.ID != tvID(ep1.ID)+1 || m.Href != "/tv-series/"+decimal(tvID(ep1.ID)+1) {
		t.Fatalf("series = %+v", m)
	}
	// No TMDB id on the ISP side: title + year + type.
	if m := s.matchTMDB(ctx, false, 634649, "Spider-Man: No Way Home", 2021, false); m == nil || m.By != "title" || m.ItemID != spidey.ID {
		t.Fatalf("by title = %+v", m)
	}
	for name, q := range map[string]struct {
		series bool
		tmdb   int
		title  string
		year   int
	}{
		"wrong year":             {false, 634649, "Spider-Man: No Way Home", 2022},
		"no year":                {false, 634649, "Spider-Man: No Way Home", 0},
		"series of that name":    {true, 99, "Spider-Man: No Way Home", 2021},
		"other title, same tmdb": {false, 999, "Dune", 2021}, // the ISP Dune is TMDB 438631
		"part of a title":        {false, 1, "Spider-Man", 2021},
	} {
		if m := s.matchTMDB(ctx, q.series, q.tmdb, q.title, q.year, false); m != nil {
			t.Errorf("%s: matched %+v", name, m)
		}
	}
	// Android TV only sees sources shown on TV.
	if m := s.matchTMDB(ctx, false, 777, "Web Film", 2020, false); m == nil || m.ItemID != webOnly.ID {
		t.Fatalf("web = %+v", m)
	}
	if m := s.matchTMDB(ctx, false, 777, "Web Film", 2020, true); m != nil {
		t.Fatalf("TV saw a web-only source: %+v", m)
	}
	// Without virtual IDs, the ISP page.
	plain := &service{db: db}
	if m := plain.matchTMDB(ctx, false, 550, "", 0, false); m == nil || m.ID != 0 || m.Href == "" || m.Href[:5] != "/isp/" {
		t.Fatalf("unbridged = %+v", m)
	}

	// Lists: by id only.
	got := s.matchTMDBIDs(ctx, false, []int{550, 23, 634649, 438631, 550}, false)
	if len(got) != 2 || got[550] == nil || got[550].ID != tvID(fight1080.ID) || got[438631] == nil {
		t.Fatalf("ids = %+v", got)
	}
	if shows := s.matchTMDBIDs(ctx, true, []int{23}, true); shows[23] == nil || shows[23].Type != "series" {
		t.Fatalf("series ids = %+v", shows)
	}
}
