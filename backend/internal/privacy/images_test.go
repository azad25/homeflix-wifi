package privacy

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeTMDB serves a 200 KB "poster" for any path, counting requests.
func fakeTMDB(t *testing.T, delay time.Duration, status int) (*httptest.Server, *atomic.Int32, []byte) {
	t.Helper()
	body := bytes.Repeat([]byte("poster-bytes-"), 16000)
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		time.Sleep(delay)
		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write(body)
	}))
	t.Cleanup(srv.Close)
	oldBase, oldClient := tmdbImageBase, imageClient
	tmdbImageBase, imageClient = srv.URL+"/t/p", srv.Client()
	t.Cleanup(func() { tmdbImageBase, imageClient = oldBase, oldClient })
	return srv, &hits, body
}

func serve(path string, hdr http.Header) (*httptest.ResponseRecorder, bool) {
	r := httptest.NewRequest("GET", "/api/img/tmdb"+path, nil)
	for k, v := range hdr {
		r.Header[k] = v
	}
	w := httptest.NewRecorder()
	ok := ServeTMDBImage(w, r, path, func(ct string) { w.Header().Set("Content-Type", ct) })
	return w, ok
}

func TestMain(m *testing.M) {
	dir, _ := os.MkdirTemp("", "hfx-img-*")
	os.Setenv("HOMEFLIX_IMAGE_CACHE_DIR", dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func TestImageProxyFetchesOnceThenServesFromCache(t *testing.T) {
	_, hits, body := fakeTMDB(t, 0, 200)
	w, ok := serve("/w500/firstPoster1.jpg", nil)
	if !ok || w.Code != 200 || !bytes.Equal(w.Body.Bytes(), body) || w.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("first: ok=%v code=%d len=%d", ok, w.Code, w.Body.Len())
	}
	start := time.Now()
	w, ok = serve("/w500/firstPoster1.jpg", nil)
	took := time.Since(start)
	if !ok || !bytes.Equal(w.Body.Bytes(), body) || hits.Load() != 1 {
		t.Fatalf("second: ok=%v hits=%d", ok, hits.Load())
	}
	t.Logf("cached 200 KB picture served in %v", took)
	// Browsers asking for part of it, or revalidating, still work.
	w, _ = serve("/w500/firstPoster1.jpg", http.Header{"Range": {"bytes=0-99"}})
	if w.Code != http.StatusPartialContent || w.Body.Len() != 100 {
		t.Fatalf("range: %d %d", w.Code, w.Body.Len())
	}
}

func TestImageProxyConcurrentRequestsFetchOnce(t *testing.T) {
	_, hits, body := fakeTMDB(t, 150*time.Millisecond, 200)
	var wg sync.WaitGroup
	var bad atomic.Int32
	for i := 0; i < 30; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w, ok := serve("/w342/samePoster22.jpg", nil)
			if !ok || !bytes.Equal(w.Body.Bytes(), body) {
				bad.Add(1)
			}
		}()
	}
	wg.Wait()
	if bad.Load() != 0 || hits.Load() != 1 {
		t.Fatalf("bad=%d hits=%d", bad.Load(), hits.Load())
	}
}

func TestImageProxyGivesUpQuicklyWhenTMDBIsSlowOrFails(t *testing.T) {
	old := imageHeaderTimeout
	imageHeaderTimeout = 200 * time.Millisecond
	defer func() { imageHeaderTimeout = old }()
	fakeTMDB(t, 2*time.Second, 200)
	start := time.Now()
	if _, ok := serve("/w500/slowPoster33.jpg", nil); ok {
		t.Fatal("slow TMDB should fall back")
	}
	if took := time.Since(start); took > time.Second {
		t.Fatalf("fallback took %v", took)
	}

	fakeTMDB(t, 0, http.StatusNotFound)
	if _, ok := serve("/w500/missingPoster.jpg", nil); ok {
		t.Fatal("404 should fall back")
	}
	if _, ok := serve("/w500/../../etc/passwd", nil); ok {
		t.Fatal("bad path served")
	}
}
