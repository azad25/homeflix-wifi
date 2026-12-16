package external

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestPublishedLibrary(t *testing.T) {
	t.Setenv("HOMEFLIX_EXTERNAL_PRESET", "off")
	db, err := openCatalog(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	src := Source{Name: "Test ISP", Enabled: true, Origin: Origin{Address: "https://private.example", IP: "192.168.1.12"}}
	if err = db.Create(&src).Error; err != nil {
		t.Fatal(err)
	}
	n := 1
	for i := 1; i <= 30; i++ {
		e := Entry{Title: fmt.Sprintf("Film %02d", i), Year: 2023, Rating: 8, PosterPath: "/secret.jpg", BannerPath: "/secret-banner.jpg", Path: fmt.Sprintf("/secret/%d.mp4", i)}
		if i == 1 || i == 2 {
			e.Language = "en"
		} else {
			e.Language = "Bengali"
		}
		if i == 3 {
			e.Year = 2026 // imported before older films
		}
		if i == 2 {
			e.Title = "Film 01"
		}
		if i >= 29 {
			ep := i - 28
			e.Title = "Series A"
			e.TMDB = 90
			e.Season = &n
			e.Episode = &ep
			e.Captions = []Caption{{Path: "/secret.vtt", Language: "bn"}}
		}
		if err = db.Create(&Item{SourceID: src.ID, Entry: e, AddedAt: 1700000000 + int64(i)}).Error; err != nil {
			t.Fatal(err)
		}
	}
	// No banner from the provider and no TMDB match: out of the art-led rows
	// (home, TV), but listed in the library grid and search, which show posters.
	if err = db.Create(&Item{SourceID: src.ID, Entry: Entry{Title: "Bare Film", Year: 2023, PosterPath: "/secret.jpg", Path: "/secret/bare.mp4"}, AddedAt: 1}).Error; err != nil {
		t.Fatal(err)
	}
	calls := 0
	s := service{db: db, get: func(ctx context.Context, o Origin, method, path, r string) (*http.Response, error) {
		calls++
		return &http.Response{Body: io.NopCloser(strings.NewReader("ab")), StatusCode: 206, ContentLength: 2, Header: http.Header{"Content-Type": {"video/mp4"}, "Content-Range": {"bytes 0-1/10"}}}, nil
	}, local: func(e Entry) []LocalVersion { return []LocalVersion{{ID: 77}} }}
	r := gin.New()
	g := r.Group("/api")
	s.libraryRoutes(g)
	g.PATCH("/admin/:id", s.change)
	request := func(method, path, body string, code int) string {
		t.Helper()
		req := httptest.NewRequest(method, "/api/"+path, strings.NewReader(body))
		req.Header.Set("X-HomeFlix-Viewer", "1")
		req.Header.Set("Range", "bytes=0-1")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != code {
			t.Fatalf("%s status %d: %s", path, w.Code, w.Body.String())
		}
		result := w.Body.String()
		for _, secret := range []string{"private.example", "192.168", "secret", "\"path\""} {
			if strings.Contains(result, secret) {
				t.Fatal("leaked provider details")
			}
		}
		return result
	}
	list := func(query string, count int) []viewerItem {
		t.Helper()
		var doc struct{ Items []viewerItem }
		if json.Unmarshal([]byte(request("GET", "isp/titles?"+query, "", 200)), &doc) != nil || len(doc.Items) != count {
			t.Fatalf("query %q got %d expected %d", query, len(doc.Items), count)
		}
		return doc.Items
	}
	list("", 0)
	request("GET", "isp/1/items/1/stream", "", 404)
	request("PATCH", "admin/1", `{"visibility":{"published":true,"home":true,"prefer_local":true}}`, 204)
	for _, query := range []string{"", "sort=recent", "kind=movie", "surface=home&kind=movie", "sort=year", "sort=added"} {
		if first := list(query, 24)[0]; first.Year != 2026 {
			t.Fatalf("%q led with %s (%d)", query, first.Title, first.Year)
		}
	}
	if byTitle := list("sort=title", 24); byTitle[0].Title != "Bare Film" || byTitle[1].Title != "Film 01" {
		t.Fatalf("alphabetical order lost: %s, %s", byTitle[0].Title, byTitle[1].Title)
	}
	list("page=2", 5) // 24 + 4 titles + Bare Film
	list("kind=tv", 1)
	list("surface=search&q=film", 0)
	list("surface=tv", 0)
	list("surface=recommended", 0)
	list("surface=related", 0)
	request("PATCH", "admin/1", `{"visibility":{"published":true,"home":true,"search":true,"tv":true,"recommendations":true}}`, 204)
	list("q=Film%2001", 1)
	list("q=Bare", 1)
	list("surface=home&q=Bare", 1)
	list("surface=home", 24)
	if home := list("surface=home&page=2", 4); home[len(home)-1].Title == "Bare Film" {
		t.Fatal("poster-only title in the home rows")
	}
	list("surface=tv", 24)
	list("surface=recommended", 24)
	list("surface=related", 24)
	list("language=en", 1)
	// Provider genre spellings match the library's genre names.
	if err = db.Model(&Item{}).Where("title = ?", "Bare Film").Update("genres", "Sci-Fi, drama").Error; err != nil {
		t.Fatal(err)
	}
	list("genre=Science%20Fiction", 1)
	var genres genreList
	if json.Unmarshal([]byte(request("GET", "isp/genres", "", 200)), &genres) != nil || genres.Total != 29 ||
		!slices.Contains(genres.Genres, genreCount{"Science Fiction", 1}) || !slices.Contains(genres.Genres, genreCount{"Drama", 1}) {
		t.Fatalf("genres %+v", genres)
	}
	// More Like This: same kind, shared genre first, never the title itself.
	if err = db.Model(&Item{}).Where("title IN ?", []string{"Film 01", "Film 07", "Film 12"}).Update("genres", "Drama").Error; err != nil {
		t.Fatal(err)
	}
	var related catalogPage
	if json.Unmarshal([]byte(request("GET", "isp/related/1", "", 200)), &related) != nil || len(related.Items) != 18 {
		t.Fatalf("related %d", len(related.Items))
	}
	firstThree := []string{related.Items[0].Title, related.Items[1].Title, related.Items[2].Title}
	slices.Sort(firstThree)
	if !slices.Equal(firstThree, []string{"Bare Film", "Film 07", "Film 12"}) {
		t.Fatalf("related order %v", firstThree)
	}
	for _, v := range related.Items {
		if v.Title == "Film 01" || v.Season != nil {
			t.Fatalf("related listed %s", v.Title)
		}
	}
	if json.Unmarshal([]byte(request("GET", fmt.Sprintf("isp/related/%d", TVBase+2*29), "", 200)), &related) != nil || len(related.Items) != 0 {
		t.Fatalf("series related %+v", related.Items)
	}
	result := request("GET", "isp/1/items/30", "", 200)
	if !strings.Contains(result, `"local":[{"id":77`) || !strings.Contains(result, `"episode":2`) || !strings.Contains(result, `"captions":["bn"]`) {
		t.Fatal(result)
	}
	request("PUT", "isp/1/items/1/activity", `{"saved":true}`, 204)
	request("PUT", "isp/1/items/1/activity", `{"position":31,"duration":300}`, 204)
	if current := list("language=en", 1)[0]; !current.Saved || current.Position != 31 {
		t.Fatal("cached stale progress", current)
	}
	if !list("surface=saved", 1)[0].Saved || list("surface=continue", 1)[0].Position != 31 {
		t.Fatal("lost activity")
	}
	request("PUT", "isp/1/items/1/activity", `{"position":299,"duration":300}`, 204)
	list("surface=continue", 0)
	list("surface=saved", 1)
	if calls != 0 {
		t.Fatal("browsing contacted provider")
	}
	request("GET", "isp/1/items/1/stream", "", 206)
	request("PATCH", "admin/1", `{"visibility":{"published":false}}`, 204)
	list("", 0)
	list("language=en", 0)
	list("surface=related", 0)
	request("GET", "isp/1/items/1/stream", "", 404)
	if calls != 1 {
		t.Fatal("hidden provider accessed")
	}
}
