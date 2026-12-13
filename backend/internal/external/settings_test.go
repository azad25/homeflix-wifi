package external

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func addSettingsSession(req *http.Request, key string) {
	exp := strconv.FormatInt(time.Now().Unix()+3600, 10)
	req.AddCookie(&http.Cookie{Name: "hf_settings", Value: exp + "." + settingsSignature(key, exp)})
	req.Header.Set("X-HomeFlix-Settings", "1")
}

func TestSettingsFromAnyDevice(t *testing.T) {
	key := strings.Repeat("b", 64)
	router := gin.New()
	router.POST("/api/admin/external", guard(key), func(c *gin.Context) { c.Status(204) })
	for _, tc := range []struct {
		mode string
		want int
	}{{"lan", 204}, {"proxy", 204}, {"old bearer", 401}, {"expired", 401}, {"tampered", 401}, {"no header", 403}, {"cross site", 403}} {
		req := httptest.NewRequest("POST", "/api/admin/external", nil)
		req.RemoteAddr = "192.168.0.120:5001"
		addSettingsSession(req, key)
		switch tc.mode {
		case "proxy":
			req.Header.Set("X-Forwarded-For", "203.0.113.15")
			req.RemoteAddr = "127.0.0.1:5555"
		case "old bearer":
			req.Header.Del("Cookie")
			req.Header.Set("Authorization", "Bearer "+key)
		case "expired":
			req.Header.Set("Cookie", "hf_settings=1."+settingsSignature(key, "1"))
		case "tampered":
			req.Header.Set("Cookie", req.Header.Get("Cookie")+"a")
		case "no header":
			req.Header.Del("X-HomeFlix-Settings")
		case "cross site":
			req.Header.Set("Sec-Fetch-Site", "cross-site")
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != tc.want {
			t.Error(tc.mode, w.Code)
		}
	}
}
