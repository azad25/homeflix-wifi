package external

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestVideoType(t *testing.T) {
	for _, c := range []struct {
		header, path, want string
		ok                 bool
	}{
		{"video/mp4", "/a.mkv", "video/mp4", true},
		{"application/octet-stream", "/a.mkv", "video/x-matroska", true},
		{"", "/a.MP4", "video/mp4", true},
		{"application/octet-stream", "/a.txt", "", false},
		{"text/html; charset=utf-8", "/a.mkv", "", false},
		{"application/json", "/a.mp4", "", false},
	} {
		got, ok := videoType(c.header, c.path)
		if got != c.want || ok != c.ok {
			t.Fatalf("%q %q: %q %v", c.header, c.path, got, ok)
		}
	}
}

func TestSameOriginRedirect(t *testing.T) {
	o := Origin{Address: "https://isp.example", IP: "192.168.1.2"}
	base, _ := url.Parse("https://isp.example/server1/Movies/A%20B.mkv")
	if p, ok := sameOriginRedirect(o, base, "/server1/Movies/A B.mkv/"); !ok || p != "/server1/Movies/A%20B.mkv/" {
		t.Fatal(p, ok)
	}
	for _, loc := range []string{"https://other.example/x.mkv", "http://isp.example/x.mkv", "/x.mkv?token=1", "", "https://isp.example/server1/Movies/A%20B.mkv"} {
		if p, ok := sameOriginRedirect(o, base, loc); ok {
			t.Fatal("followed", loc, p)
		}
	}
}

// With a play hook, stream decisions and HLS for ISP versions go to the
// regular handlers, and the hook only resolves visible versions.
func TestPlayHook(t *testing.T) {
	db, err := openCatalog(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	src := Source{Name: "ISP", Enabled: true, Visibility: Visibility{Published: true}, Origin: Origin{Address: "https://private.example", IP: "192.168.1.12"}}
	hidden := Source{Name: "Hidden", Enabled: true, Origin: Origin{Address: "https://hidden.example", IP: "192.168.1.13"}}
	for _, s := range []*Source{&src, &hidden} {
		if err = db.Create(s).Error; err != nil {
			t.Fatal(err)
		}
	}
	for j, sid := range []uint{src.ID, hidden.ID} {
		if err := db.Create(&Item{SourceID: sid, Entry: Entry{Title: "Movie", Year: 2025, Path: fmt.Sprintf("/m/%d.mkv", j)}}).Error; err != nil {
			t.Fatal(err)
		}
	}
	s := &service{db: db, slots: make(chan struct{}, 2), get: func(ctx context.Context, o Origin, method, path, r string) (*http.Response, error) {
		return &http.Response{StatusCode: 206, Body: io.NopCloser(strings.NewReader("ok")), ContentLength: 2, Header: http.Header{"Content-Type": {"application/octet-stream"}, "Content-Range": {"bytes 0-1/100"}}}, nil
	}}
	play := &PlayHook{}
	bridge := tvBridge{s, TVCatalog{Play: play}}
	play.Find = bridge.playable
	r := gin.New()
	g := r.Group("/api")
	g.Use(bridge.handle)
	g.GET("/stream/:id/info", func(c *gin.Context) {
		var id uint64
		fmt.Sscan(c.Param("id"), &id)
		p, ok := play.Find(c, id)
		c.JSON(200, gin.H{"ok": ok, "path": p.Path, "title": p.Title})
	})
	g.GET("/stream/:id", func(c *gin.Context) { c.String(200, "local") })
	call := func(path string) string {
		req := httptest.NewRequest("GET", "/api/"+path, nil)
		req.Header.Set("User-Agent", "Lavf/60")
		req.Header.Set("Range", "bytes=0-1")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if strings.Contains(w.Body.String(), "/m/") {
			t.Fatal("leaked provider path", w.Body.String())
		}
		return fmt.Sprint(w.Code, " ", w.Body.String())
	}
	if got := call("stream/1600000002/info"); got != `200 {"ok":true,"path":"/api/stream/1600000002","title":"Movie"}` {
		t.Fatal(got)
	}
	for _, id := range []string{"1600000004", "1600000003", "1600000010"} {
		if got := call("stream/" + id + "/info"); !strings.Contains(got, `"ok":false`) {
			t.Fatal(id, got)
		}
	}
	// The byte stream itself stays on the proxy, now accepting octet-stream video.
	if got := call("stream/1600000002"); got != "206 ok" {
		t.Fatal(got)
	}
}
