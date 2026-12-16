package external

import (
	"slices"
	"testing"
)

func TestSearchMatch(t *testing.T) {
	t.Setenv("HOMEFLIX_EXTERNAL_PRESET", "off")
	db, err := openCatalog(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	titles := []string{"Avengers: Endgame", "Spider-Man: No Way Home", "Jawan", "Mr. & Mrs. Smith", "The Dark Knight", "Don't Look Up"}
	find := func(q string) []string {
		t.Helper()
		where, args := searchMatch(q, "t.title", "t.people")
		var got []string
		sql := "WITH t(title, people) AS (VALUES (?, ''), (?, ''), (?, 'Shah Rukh Khan'), (?, ''), (?, ''), (?, '')) SELECT title FROM t WHERE " + where
		all := []any{}
		for _, title := range titles {
			all = append(all, title)
		}
		if err := db.Raw(sql, append(all, args...)...).Scan(&got).Error; err != nil {
			t.Fatalf("%q: %v", q, err)
		}
		return got
	}
	for q, want := range map[string]string{
		"avengers endgame": "Avengers: Endgame",
		"Endgame":          "Avengers: Endgame",
		"spiderman":        "Spider-Man: No Way Home",
		"spider man home":  "Spider-Man: No Way Home",
		"shah rukh":        "Jawan",
		"mr mrs smith":     "Mr. & Mrs. Smith",
		"dark knight":      "The Dark Knight",
		"dont look up":     "Don't Look Up",
		"JAWAN":            "Jawan",
	} {
		if got := find(q); !slices.Contains(got, want) {
			t.Errorf("%q found %v, want %s", q, got, want)
		}
	}
	if got := find("knight endgame"); len(got) != 0 {
		t.Errorf("every word must match: %v", got)
	}
	if got := find("!!"); len(got) != 0 {
		t.Errorf("punctuation only: %v", got)
	}
}

func TestGenreMatch(t *testing.T) {
	t.Setenv("HOMEFLIX_EXTERNAL_PRESET", "off")
	db, err := openCatalog(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	cases := []struct {
		genre, value string
		want         bool
	}{
		{"Science Fiction", "Sci-Fi & Fantasy, Drama", true},
		{"Science Fiction", "Science Fiction", true},
		{"Action", "Action & Adventure", true},
		{"Documentary", "Documentaries", true},
		{"Romance", "Romantic Comedy", true},
		{"Horror", "Comedy, Drama", false},
	}
	for _, c := range cases {
		where, args := genreMatch(c.genre, "g")
		var n int64
		if err := db.Raw("SELECT count(*) FROM (SELECT ? AS g) WHERE "+where, append([]any{c.value}, args...)...).Scan(&n).Error; err != nil {
			t.Fatal(err)
		}
		if (n == 1) != c.want {
			t.Errorf("genre %q on %q: got %v, want %v", c.genre, c.value, n == 1, c.want)
		}
	}
}
