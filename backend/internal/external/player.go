package external

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

const playerCookie = "hf_external_video"

var videoRoute = regexp.MustCompile(`^/api/(admin/external|isp)/[1-9][0-9]*/items/[1-9][0-9]*/stream$`)

func IsVideoRequest(r *http.Request) bool {
	return r.Method == http.MethodGet && videoRoute.MatchString(r.URL.Path)
}

// ISP requests travel through the same-origin HomeFlix web server.
// Never opt the settings session into cross-origin requests.
func PlayerCORS(fallback gin.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.URL.Path == "/api/admin/external" || strings.HasPrefix(c.Request.URL.Path, "/api/admin/external/") {
			if c.Request.Method == "OPTIONS" {
				c.AbortWithStatus(403)
				return
			}
			c.Next()
			return
		}
		fallback(c)
	}
}

func signature(r *http.Request, token, expiry string) string {
	peer, _, _ := net.SplitHostPort(r.RemoteAddr)
	mac := hmac.New(sha256.New, []byte(token))
	for _, part := range []string{"external-video-v1", peer, r.Host, r.URL.Path, expiry} {
		mac.Write([]byte(part))
		mac.Write([]byte{0})
	}
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func canPlay(r *http.Request, token string) bool {
	if !IsVideoRequest(r) {
		return false
	}
	cookie, err := r.Cookie(playerCookie)
	if err != nil {
		return false
	}
	exp, sig, ok := strings.Cut(cookie.Value, ".")
	n, err := strconv.ParseInt(exp, 10, 64)
	return ok && err == nil && time.Now().Unix() < n && hmac.Equal([]byte(sig), []byte(signature(r, token, exp)))
}

func (s *service) session(token string) gin.HandlerFunc {
	return func(c *gin.Context) {
		r := c.Request
		cookie := &http.Cookie{Name: playerCookie, Path: r.URL.Path, HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode, MaxAge: -1}
		if r.Method == http.MethodPost {
			if _, _, ok := s.item(c); !ok {
				return
			}
			cookie.MaxAge = 6 * 60 * 60
			expiry := strconv.FormatInt(time.Now().Unix()+int64(cookie.MaxAge), 10)
			cookie.Value = expiry + "." + signature(r, token, expiry)
		}
		http.SetCookie(c.Writer, cookie)
		c.Status(204)
	}
}
