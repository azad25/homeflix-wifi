package external

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

// The TV's list request starts the lookup for the track the TV will load, so
// the file is saved even if the TV stopped waiting for it.
func TestWarmPickSavesTheTVTrack(t *testing.T) {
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
	calls := make(chan string, 4)
	catalog := TVCatalog{
		RemoteSubtitle: func(_ context.Context, q RemoteQuery) ([]byte, error) {
			calls <- q.Language
			return []byte("1\n00:00:01,000 --> 00:00:02,000\nHello\n"), nil
		},
	}
	s := &service{db: db, catalog: &catalog, captionSlots: make(chan struct{}, 3)}
	s.get = func(context.Context, Origin, string, string, string) (*http.Response, error) {
		return nil, errors.New("no hash")
	}
	b := tvBridge{service: s}
	tracks := []gin.H{
		{"id": exactBase + 1, "language": "bn"},
		{"id": exactBase, "language": "en"},
	}
	b.warmPick(src, item, tracks)
	select {
	case lang := <-calls:
		if lang != "en" {
			t.Fatalf("warmed %q, want en", lang)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no lookup started")
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if data, ok := s.savedSub(subKey("os", item, "en/0")); ok && len(data) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("not saved")
		}
		time.Sleep(20 * time.Millisecond)
	}
	// Saved: warming again does not search again.
	b.warmPick(src, item, tracks)
	select {
	case <-calls:
		t.Fatal("searched again")
	case <-time.After(200 * time.Millisecond):
	}
	// A caption or built-in first in English: nothing to warm.
	b.warmPick(src, item, []gin.H{{"id": 1, "language": "en"}, {"id": exactBase + 1, "language": "bn"}})
	select {
	case <-calls:
		t.Fatal("warmed a non-OpenSubtitles pick")
	case <-time.After(200 * time.Millisecond):
	}
}

// A slow lookup: the TV gets the WebVTT header at once, keep-alive NOTE
// lines, then the cues; a quick one is served whole; no match is a header.
func TestServeAutoTVKeepsTheTVWaiting(t *testing.T) {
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
	slow := Item{SourceID: src.ID, Entry: Entry{Title: "Slow", Path: "/slow.mkv", TMDB: 1, Year: 1999}}
	none := Item{SourceID: src.ID, Entry: Entry{Title: "None", Path: "/none.mkv", TMDB: 2, Year: 1999}}
	for _, it := range []*Item{&slow, &none} {
		if err = db.Create(it).Error; err != nil {
			t.Fatal(err)
		}
	}
	catalog := TVCatalog{
		RemoteSubtitle: func(_ context.Context, q RemoteQuery) ([]byte, error) {
			if q.TMDB == 2 {
				return nil, nil
			}
			time.Sleep(300 * time.Millisecond)
			return []byte("1\n00:00:01,000 --> 00:00:02,000\nHello\n"), nil
		},
	}
	s := &service{db: db, catalog: &catalog, captionSlots: make(chan struct{}, 3)}
	s.get = func(context.Context, Origin, string, string, string) (*http.Response, error) {
		return nil, errors.New("no hash")
	}
	oldWait, oldAlive := tvSubtitleFirstWait, tvSubtitleKeepAlive
	tvSubtitleFirstWait, tvSubtitleKeepAlive = 50*time.Millisecond, 80*time.Millisecond
	defer func() { tvSubtitleFirstWait, tvSubtitleKeepAlive = oldWait, oldAlive }()
	serve := func(item Item) (int, string) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("GET", "/file", nil)
		s.serveAutoTV(c, src, item, "en")
		return w.Code, w.Body.String()
	}
	code, body := serve(slow)
	if code != 200 || !strings.HasPrefix(body, "WEBVTT\n\nNOTE\n\n") || !strings.Contains(body, "Hello") || strings.Count(body, "WEBVTT") != 1 {
		t.Fatalf("slow: %d %q", code, body)
	}
	// Saved now: served whole, no keep-alive.
	if code, body = serve(slow); code != 200 || strings.Contains(body, "NOTE") || !strings.Contains(body, "Hello") {
		t.Fatalf("saved: %d %q", code, body)
	}
	for i := 0; i < 2; i++ { // first miss, then the saved miss
		if code, body = serve(none); code != 200 || body != "WEBVTT\n\n" {
			t.Fatalf("no match %d: %d %q", i, code, body)
		}
	}
}
