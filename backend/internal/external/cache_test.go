package external

import (
	"bytes"
	"context"
	"errors"
	"github.com/gin-gonic/gin"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestBoundedCache(t *testing.T) {
	var m memoryCache
	var calls atomic.Int32
	fetch := func() ([]byte, error) { calls.Add(1); return []byte("hello"), nil }
	ctx := context.Background()
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b, e := m.load(ctx, "one", time.Minute, 9, fetch)
			if e != nil || string(b) != "hello" {
				t.Error(e)
			}
		}()
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatal("duplicate loads", calls.Load())
	}
	m.load(ctx, "two", time.Minute, 9, fetch)
	if m.get("one") != nil || m.bytes > 9 {
		t.Fatal("eviction")
	}
	m.load(ctx, "expired", -time.Second, 9, fetch)
	if m.get("expired") != nil {
		t.Fatal("stale")
	}
	m.load(ctx, "failure", time.Minute, 9, func() ([]byte, error) { return []byte("bad"), errors.New("upstream") })
	if m.get("failure") != nil {
		t.Fatal("cached failure")
	}
}
func TestBannerPreference(t *testing.T) {
	i := Item{Entry: Entry{BannerPath: "/isp.jpg"}}
	for _, pref := range []string{"isp", "isp_only", "tmdb"} {
		v := present(i, Source{Preference: pref}, Metadata{Backdrop: "/background.jpg"}, activity{})
		if (v.Banner == "https://image.tmdb.org/t/p/w780/background.jpg") != (pref != "isp_only") {
			t.Fatal(pref, v.Banner)
		}
	}
}

func TestArtworkRevalidationAndUnpublish(t *testing.T) {
	t.Setenv("HOMEFLIX_EXTERNAL_PRESET", "off")
	db, err := openCatalog(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	src := Source{Enabled: true, Visibility: Visibility{Published: true}, Name: "Test", Origin: Origin{Address: "https://example.org", IP: "192.168.1.2"}}
	if err := db.Create(&src).Error; err != nil {
		t.Fatal(err)
	}
	i := Item{SourceID: src.ID, Entry: Entry{Title: "Example", Path: "/movie.mp4", PosterPath: "/poster.jpg"}}
	if err := db.Create(&i).Error; err != nil {
		t.Fatal(err)
	}
	calls := 0
	s := service{db: db, get: func(context.Context, Origin, string, string, string) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader([]byte{255, 216, 255, 1, 2}))}, nil
	}}
	r := gin.New()
	s.libraryRoutes(r.Group("/api"))
	get := func(tag string, code int) string {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/api/isp/1/items/1/art/poster", nil)
		req.Header.Set("If-None-Match", tag)
		r.ServeHTTP(w, req)
		if w.Code != code {
			t.Fatalf("got %d want %d", w.Code, code)
		}
		return w.Header().Get("ETag")
	}
	etag := get("", 200)
	get(etag, 304)
	if err := db.Model(&src).Update("published", false).Error; err != nil {
		t.Fatal(err)
	}
	get(etag, 404)
	if calls != 1 {
		t.Fatal("upstream calls", calls)
	}
}
