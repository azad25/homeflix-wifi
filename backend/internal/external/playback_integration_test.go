//go:build integration

package external

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

// Exercise a real browser-style grant, byte ranges, and video decoder without
// connecting to an ISP, opening a real library, or requiring any media files.
func TestSyntheticPlayback(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	dir := t.TempDir()
	file := filepath.Join(dir, "fixture.mp4")
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.CommandContext(ctx, "ffmpeg", args...).CombinedOutput(); err != nil {
			t.Fatalf("ffmpeg failed: %v %s", err, out)
		}
	}
	run("-v", "error", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=24", "-t", "40", "-c:v", "libx264", "-threads", "1", "-preset", "ultrafast", "-movflags", "+faststart", file)
	token := strings.Repeat("X", 48)
	t.Setenv("HOMEFLIX_EXTERNAL_ADMIN_TOKEN", token)
	t.Setenv("HOMEFLIX_EXTERNAL_DIR", filepath.Join(dir, "catalog"))
	t.Setenv("HOMEFLIX_EXTERNAL_PRESET", "off")
	router := gin.New()
	router.Use(PlayerCORS(func(c *gin.Context) { c.Next() }))
	register(router.Group("/api"), nil, func(ctx context.Context, origin Origin, method, path, r string) (*http.Response, error) {
		if path == "/" && method == "HEAD" {
			return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
		}
		if path != "/fixture.mp4" || method != "GET" {
			t.Errorf("unexpected upstream request %s %s", method, path)
		}
		req := httptest.NewRequest(method, path, nil)
		if r != "" {
			req.Header.Set("Range", r)
		}
		w := httptest.NewRecorder()
		http.ServeFile(w, req, file)
		return w.Result(), nil
	}, nil)
	server := httptest.NewServer(router)
	defer server.Close()
	api := server.URL + "/api/admin/external"
	post := func(path, body string, status int) *http.Response {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, "POST", api+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Origin", "http://localhost:3008")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { res.Body.Close() })
		if res.StatusCode != status {
			data, _ := io.ReadAll(res.Body)
			t.Fatalf("%s: %d %s", path, res.StatusCode, data)
		}
		return res
	}
	post("", `{"name":"Fixture","address":"https://media.example.org","ip":"192.0.2.100"}`, 200)
	batch := `{"entries":[{"title":"Fixture","path":"/fixture.mp4"}]`
	review := post("/1/review", batch+"}", 200)
	var plan Review
	if err := json.NewDecoder(review.Body).Decode(&plan); err != nil {
		t.Fatal(err)
	}
	post("/1/import", batch+`,"approval":"`+plan.Digest+`"}`, 200)
	path := "/1/items/1/stream"
	res := post(path, "", 204)
	if res.Header.Get("Access-Control-Allow-Credentials") != "true" || len(res.Cookies()) != 1 {
		t.Fatal("missing player credentials")
	}
	cookie := res.Cookies()[0]
	frame := filepath.Join(dir, "frame.raw")
	run("-v", "error", "-headers", "Cookie: "+cookie.Name+"="+cookie.Value+"\r\n", "-ss", "34", "-i", api+path, "-frames:v", "1", "-pix_fmt", "yuv420p", "-threads", "1", "-f", "rawvideo", frame)
	if info, err := os.Stat(frame); err != nil || info.Size() != 320*180*3/2 {
		t.Fatal("missing decoded frame")
	}
}
