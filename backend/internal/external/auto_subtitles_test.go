package external

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// The web ISP player asks for OpenSubtitles tracks with ?exact=<lang>. When
// title search is available it must use it, like the TV, instead of failing
// on releases whose file hash OpenSubtitles does not know.
func TestISPPageSubtitlesUseTitleSearch(t *testing.T) {
	db, err := openCatalog(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	src := Source{Name: "test", Enabled: true, Visibility: Visibility{Published: true}, Origin: Origin{Address: "https://isp.example", IP: "192.168.1.12"}}
	if err = db.Create(&src).Error; err != nil {
		t.Fatal(err)
	}
	item := Item{SourceID: src.ID, Entry: Entry{Title: "Test", Path: "/movie.mkv", TMDB: 603, Year: 1999}}
	if err = db.Create(&item).Error; err != nil {
		t.Fatal(err)
	}
	var got []RemoteQuery
	catalog := TVCatalog{
		ExactSubtitle: func(context.Context, string, string) ([]byte, error) { return nil, nil },
		RemoteSubtitle: func(_ context.Context, q RemoteQuery) ([]byte, error) {
			got = append(got, q)
			if q.Language == "bn" {
				return nil, nil
			}
			return []byte("1\n00:00:01,000 --> 00:00:02,000\nHello\n"), nil
		},
	}
	s := &service{db: db, catalog: &catalog, captionSlots: make(chan struct{}, 3)}
	s.get = func(context.Context, Origin, string, string, string) (*http.Response, error) {
		return nil, errors.New("no hash for this release")
	}
	r := gin.New()
	r.GET("/isp/:id/items/:item/subtitles", s.subtitles)
	get := func(query string, code int) string {
		t.Helper()
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", "/isp/"+decimal(src.ID)+"/items/"+decimal(item.ID)+"/subtitles?"+query, nil))
		if w.Code != code {
			t.Fatalf("%s: %d %s", query, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	if body := get("exact=en", 200); !strings.Contains(body, "WEBVTT") || !strings.Contains(body, "Hello") {
		t.Fatalf("no subtitle: %q", body)
	}
	if len(got) != 1 || got[0].TMDB != 603 || got[0].Language != "en" || got[0].Hash != "" {
		t.Fatalf("query %+v", got)
	}
	get("exact=bn", 404)
	get("exact=fr", 404)
	// Saved: a second ask does not search again.
	get("exact=en", 200)
	if len(got) != 2 {
		t.Fatalf("searched %d times", len(got))
	}
}
