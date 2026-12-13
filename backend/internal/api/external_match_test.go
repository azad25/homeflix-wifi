package api

import (
	"encoding/json"
	"testing"

	"homeflix-backend/internal/services"
)

func TestNormTitle(t *testing.T) {
	for a, b := range map[string]string{
		"The Lord of the Rings":   "Lord of the Rings",
		"Amélie":                  "amelie",
		"Fast & Furious":          "Fast and Furious",
		"Ocean's Eleven":          "Oceans Eleven",
		"Spider-Man: No Way Home": "Spider Man No Way Home",
		"  Hawa  ":                "hawa",
	} {
		if normTitle(a) != normTitle(b) {
			t.Errorf("%q and %q differ: %q %q", a, b, normTitle(a), normTitle(b))
		}
	}
	if normTitle("Hawa") == normTitle("Hawaa") {
		t.Error("different titles matched")
	}
}

func TestSearchTitle(t *testing.T) {
	for in, want := range map[string]string{
		"Jawan (2023)":            "Jawan",
		"Jawan 2023 1080p WEB-DL": "Jawan",
		"Toofan.2024.720p.HDRip":  "Toofan",
		"2012":                    "2012",
		"Blade Runner 2049":       "Blade Runner",
		"Hawa":                    "Hawa",
	} {
		if got := searchTitle(in); got != want {
			t.Errorf("searchTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPickMatch(t *testing.T) {
	c := func(id int, name, date string, votes int) candidate {
		return candidate{id, []string{name, ""}, date, votes}
	}
	cases := []struct {
		title string
		year  int
		found []candidate
		want  int
	}{
		{"Jawan", 2023, []candidate{c(1, "Jawan", "2023-09-07", 900)}, 1},
		// A provider year one off still matches when nothing has the exact year.
		{"Jawan", 2024, []candidate{c(1, "Jawan", "2023-09-07", 900)}, 1},
		{"Jawan", 2025, []candidate{c(1, "Jawan", "2023-09-07", 900)}, 0},
		// The exact year wins over a neighbour.
		{"Dune", 2021, []candidate{c(1, "Dune", "2020-01-01", 10), c(2, "Dune", "2021-09-15", 9000)}, 2},
		// Equally known remakes stay unmatched; a much better known one wins.
		{"Twin", 2020, []candidate{c(1, "Twin", "2020-01-01", 40), c(2, "Twin", "2020-05-01", 45)}, 0},
		{"Twin", 2020, []candidate{c(1, "Twin", "2020-01-01", 3), c(2, "Twin", "2020-05-01", 450)}, 2},
		{"Blade Runner 2049", 2017, []candidate{c(1, "Blade Runner", "1982-06-25", 9000), c(2, "Blade Runner 2049", "2017-10-04", 9000)}, 2},
		{"Jawan (2023) 1080p", 2023, []candidate{c(1, "Jawan", "2023-09-07", 900)}, 1},
		{"Toofan", 2024, []candidate{c(1, "Toofan Express", "2024-01-01", 5)}, 0},
	}
	for _, tc := range cases {
		if got := pickMatch(tc.title, tc.year, tc.found); got != tc.want {
			t.Errorf("%s %d: got %d want %d", tc.title, tc.year, got, tc.want)
		}
	}
}

func TestBestTrailer(t *testing.T) {
	v := func(key, site, kind string, official bool) services.TMDBVideo {
		return services.TMDBVideo{Key: key, Site: site, Type: kind, Official: official}
	}
	if got := bestTrailer([]services.TMDBVideo{v("t1", "YouTube", "Teaser", true), v("v1", "Vimeo", "Trailer", true), v("t2", "YouTube", "Trailer", false), v("t3", "YouTube", "Trailer", true), v("c", "YouTube", "Clip", true)}); got != "t3" {
		t.Fatal(got)
	}
	if got := bestTrailer([]services.TMDBVideo{v("t1", "YouTube", "Teaser", false)}); got != "t1" {
		t.Fatal(got)
	}
	if bestTrailer(nil) != "" {
		t.Fatal("trailer from nothing")
	}
}

func TestCastJSON(t *testing.T) {
	out := castJSON(services.TMDBCredits{
		Cast: []services.TMDBCast{{ID: 1, Name: "Ada", Character: "Rina", ProfilePath: "/a.jpg"}, {ID: 2, Name: "Ben"}},
		Crew: []services.TMDBCrew{{ID: 3, Name: "Ren", Job: "Director", ProfilePath: "/r.jpg"}, {ID: 4, Name: "Sam", Job: "Editor"}},
	})
	var doc struct {
		Cast []services.CastMember `json:"cast"`
		Crew []services.CrewMember `json:"crew"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Cast) != 2 || doc.Cast[0].ImageURL != "https://image.tmdb.org/t/p/w185/a.jpg" || doc.Cast[1].ImageURL != "" || len(doc.Crew) != 1 || doc.Crew[0].Job != "Director" {
		t.Fatal(out)
	}
	if castJSON(services.TMDBCredits{}) != "" {
		t.Fatal("empty cast stored")
	}
}
