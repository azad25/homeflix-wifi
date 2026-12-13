package external

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestDormantPreset(t *testing.T) {
	t.Setenv("HOMEFLIX_EXTERNAL_PRESET", "")
	db, err := openCatalog(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	if err := installPreset(db); err != nil {
		t.Fatal(err)
	}
	var src Source
	if db.First(&src).Error != nil || src.Address != "https://dhakamovie.com" || src.IP != "172.17.50.240" || src.Enabled || src.Connected != nil {
		t.Fatal("expected a dormant preset", src)
	}
	if db.Delete(&src).Error != nil || installPreset(db) != nil {
		t.Fatal("remove and reopen failed")
	}
	var n int64
	if db.Model(&Source{}).Count(&n).Error != nil || n != 0 {
		t.Fatal("removed preset came back")
	}
}

func TestPresetPreservesExistingSettings(t *testing.T) {
	t.Setenv("HOMEFLIX_EXTERNAL_PRESET", "off")
	db, err := openCatalog(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	if err := installPreset(db); err != nil {
		t.Fatal(err)
	}
	src := Source{Name: "Personal", Enabled: true, Origin: Origin{Address: "https://dhakamovie.com", IP: "192.168.1.8"}}
	if db.Create(&src).Error != nil {
		t.Fatal("opt out ignored")
	}
	t.Setenv("HOMEFLIX_EXTERNAL_PRESET", "")
	if err := installPreset(db); err != nil {
		t.Fatal(err)
	}
	var stored []Source
	if db.Find(&stored).Error != nil || len(stored) != 1 || stored[0].Name != "Personal" || !stored[0].Enabled || stored[0].IP != src.IP {
		t.Fatal(stored)
	}
}

func TestLocalPlayerPreflight(t *testing.T) {
	r := gin.New()
	r.Use(PlayerCORS(func(c *gin.Context) { c.AbortWithStatus(418) }))
	for _, tc := range []struct {
		path, origin string
		want         int
	}{
		{"/api/admin/external/1/items/7/stream", "http://localhost:3008", 403},
		{"/api/admin/external/1/items/7/stream", "https://other.example.org", 403},
		{"/api/admin/external/1/items/7/metadata", "http://localhost:3008", 403},
	} {
		req := httptest.NewRequest("OPTIONS", tc.path, nil)
		req.Header.Set("Origin", tc.origin)
		req.Header.Set("Access-Control-Request-Method", "POST")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != tc.want || w.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Fatal(w.Code, w.Header())
		}
	}
}
func TestTextTracks(t *testing.T) {
	srt := "\ufeff1\r\n00:00:01,000 --> 00:00:02,500\r\nবাংলা <script>\r\n"
	if got := webVTT([]byte(srt)); !strings.Contains(got, "00:00:01.000 --> 00:00:02.500\nবাংলা &lt;script&gt;") {
		t.Fatal(got)
	}
	if got := webVTT([]byte("WEBVTT\n\nSTYLE\nfoo\n\n00:01.000 --> 00:03.000 align:start\nHello")); strings.Contains(got, "STYLE") || !strings.Contains(got, "Hello") {
		t.Fatal(got)
	}
	if webVTT([]byte("<html>unavailable</html>")) != "" || validCaption(Caption{Path: "https://other.test/track.srt", Language: "en"}) {
		t.Fatal("invalid captions accepted")
	}
}
func TestGrantExpiry(t *testing.T) {
	r := httptest.NewRequest("GET", "/api/admin/external/1/items/7/stream", nil)
	r.AddCookie(&http.Cookie{Name: playerCookie, Value: "100." + signature(r, "secret", "100")})
	if canPlay(r, "secret") {
		t.Fatal("expired cookie accepted")
	}
}

func TestBuildConfigurationAndPresetActivation(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	for _, key := range []string{"HOMEFLIX_SETTINGS_SIGNING_KEY", "HOMEFLIX_EXTERNAL_DIR"} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOMEFLIX_EXTERNAL_PRESET", "")
	token := strings.Repeat("a", 64)
	data := filepath.Join(dir, "external")
	cfg := []byte("HOMEFLIX_EXTERNAL_ADMIN_TOKEN=obsolete\nHOMEFLIX_EXTERNAL_DIR=" + data + "\n")
	if err := os.WriteFile(".env.isp-session.local", []byte(token), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(".env.isp.local", cfg, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(".env.isp.local", 0644); err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	Register(router.Group("/api"), nil, nil)
	if len(router.Routes()) != 1 {
		t.Fatal("loaded insecure credentials")
	}
	router = gin.New()
	if err := os.Chmod(".env.isp.local", 0600); err != nil {
		t.Fatal(err)
	}
	count := 0
	register(router.Group("/api"), nil, func(_ context.Context, origin Origin, method, path, r string) (*http.Response, error) {
		count++
		if origin.Address != "https://dhakamovie.com" || method != "HEAD" || path != "/" {
			t.Fatal("unexpected preset request")
		}
		return &http.Response{Body: http.NoBody, StatusCode: 200}, nil
	}, nil)
	if count != 0 {
		t.Fatal("contacted ISP on startup")
	}
	request := func(method, path, body string, status int) string {
		req := httptest.NewRequest(method, "/api/admin/external"+path, strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:11999"
		addSettingsSession(req, token)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatal(w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	if got := request("GET", "", "", 200); !strings.Contains(got, `"enabled":false`) || strings.Contains(got, token) {
		t.Fatal("unsafe default")
	}
	request("POST", "/1/discover", `{"page":"/"}`, 409)
	if count != 0 {
		t.Fatal("disabled provider contacted")
	}
	request("PUT", "/1", `{"enabled":true}`, 204)
	request("DELETE", "/1/index", "", 200)
	if count != 1 || !strings.Contains(request("GET", "", "", 200), `"enabled":true`) {
		t.Fatal("activation failed")
	}
}
