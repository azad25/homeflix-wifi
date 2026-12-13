package external

import (
	"bytes"
	"context"
	"fmt"
	"github.com/gin-gonic/gin"
	"homeflix-backend/internal/utils"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestExactISPSubtitle(t *testing.T) {
	db, err := openCatalog(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	src := Source{Name: "test", Enabled: true, Visibility: Visibility{Published: true, TV: true}, Origin: Origin{Address: "https://isp.example", IP: "192.168.1.12"}}
	if err = db.Create(&src).Error; err != nil {
		t.Fatal(err)
	}
	item := Item{SourceID: src.ID, Entry: Entry{Title: "Test", Path: "/movie.mp4", Captions: []Caption{{Language: "en", Path: "/test.srt"}}}}
	if err = db.Create(&item).Error; err != nil {
		t.Fatal(err)
	}
	body := make([]byte, 200001)
	for i := range body {
		body[i] = byte(i * 17)
	}
	file := t.TempDir() + "/video"
	if err = os.WriteFile(file, body, 0600); err != nil {
		t.Fatal(err)
	}
	want, _ := utils.ComputeMovieHash(file)
	calls, reads := 0, 0
	catalog := TVCatalog{ExactSubtitle: func(ctx context.Context, hash, lang string) ([]byte, error) {
		calls++
		if hash != want {
			return nil, fmt.Errorf("wrong hash %s", hash)
		}
		if lang == "bn" {
			return nil, nil
		}
		return []byte("1\n00:00:01,000 --> 00:00:02,000\n<test>\n"), nil
	}}
	s := &service{db: db, catalog: &catalog, captionSlots: make(chan struct{}, 3)}
	s.get = func(ctx context.Context, o Origin, method, path, r string) (*http.Response, error) {
		reads++
		var start, end int
		if _, err := fmt.Sscanf(r, "bytes=%d-%d", &start, &end); err != nil || end-start != 65535 || path != item.Path {
			return nil, fmt.Errorf("unexpected request")
		}
		return &http.Response{StatusCode: 206, ContentLength: 65536, Header: http.Header{"Content-Range": {fmt.Sprintf("bytes %d-%d/%d", start, end, len(body))}}, Body: io.NopCloser(bytes.NewReader(body[start : end+1]))}, nil
	}
	b := tvBridge{s, catalog}
	r := gin.New()
	g := r.Group("/api")
	g.Use(b.handle)
	fallback := func(c *gin.Context) { c.Status(418) }
	g.GET("/media/:id/subtitles", fallback)
	g.GET("/media/:id/subtitles/:trackId/file", fallback)
	get := func(path string, code int) string {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/api/media/"+path, nil)
		req.Header.Set("User-Agent", "Chrome")
		r.ServeHTTP(w, req)
		if w.Code != code {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	base := decimal(tvID(item.ID)) + "/subtitles"
	get("10/subtitles", 418)
	if tracks := get(base, 200); !strings.Contains(tracks, "on_demand") || !strings.Contains(tracks, "Bangla") || reads != 0 || calls != 0 {
		t.Fatal(tracks)
	}
	for i := 0; i < 2; i++ {
		if !strings.Contains(get(base+"/1000001/file", 200), "&lt;test&gt;") {
			t.Fatal("unsanitized VTT")
		}
		get(base+"/1000002/file", 404)
	}
	if calls != 2 || reads != 8 {
		t.Fatalf("requests %d, reads %d", calls, reads)
	}
	body[0]++
	get(base+"/1000001/file", 502)
	if calls != 3 {
		t.Fatal("stale cache")
	}
	s.get = func(context.Context, Origin, string, string, string) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("ignored range"))}, nil
	}
	get(base+"/1000001/file", 502)
	if calls != 3 {
		t.Fatal("invalid range reached OpenSubtitles")
	}
	catalog.ExactSubtitle = nil
	if strings.Contains(get(base, 200), "on_demand") {
		t.Fatal("missing key")
	}
	get(base+"/1000001/file", 404)
}
