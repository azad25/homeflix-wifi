package handlers

import (
	"log"
	"net/http"
	"strings"

	"homeflix-backend/internal/privacy"

	"github.com/gin-gonic/gin"
)

// Privacy guard endpoints (docs/PRIVACY_GUARD.md).

// GetPrivacyPublic gives the web app the switches it applies in the browser.
func GetPrivacyPublic() gin.HandlerFunc {
	return func(c *gin.Context) {
		s := privacy.Current()
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, gin.H{
			"image_proxy":      s.ImageProxy,
			"nocookie_youtube": s.NoCookieYouTube,
			"block_web_fonts":  s.BlockWebFonts,
		})
	}
}

func privacyView() gin.H {
	s := privacy.Current()
	shown := s
	shown.Proxy = privacy.Redacted(s.Proxy)
	files, bytes := privacy.ImageCacheSize()
	return gin.H{
		"ok":          true,
		"settings":    shown,
		"defaults":    privacy.Defaults(),
		"env_off":     privacy.Disabled(),
		"hosts":       privacy.Hosts(),
		"recent":      privacy.Recent(100),
		"image_cache": gin.H{"files": files, "bytes": bytes},
	}
}

// GetPrivacy returns the guard's settings and the connection log.
func GetPrivacy() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, privacyView())
	}
}

// PutPrivacy changes some switches; fields left out keep their value.
func PutPrivacy() gin.HandlerFunc {
	return func(c *gin.Context) {
		var body struct {
			StripReferrer   *bool   `json:"strip_referrer"`
			StripTracking   *bool   `json:"strip_tracking_params"`
			PlainUserAgent  *bool   `json:"plain_user_agent"`
			Proxy           *string `json:"proxy"`
			DoH             *bool   `json:"doh"`
			DoHURL          *string `json:"doh_url"`
			ConnectionLog   *bool   `json:"connection_log"`
			AdminGuard      *bool   `json:"admin_guard"`
			ImageProxy      *bool   `json:"image_proxy"`
			NoCookieYouTube *bool   `json:"nocookie_youtube"`
			BlockWebFonts   *bool   `json:"block_web_fonts"`
			Reset           bool    `json:"reset"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"ok": false, "error": "invalid settings"})
			return
		}
		s := privacy.Current()
		if body.Reset {
			s = privacy.Defaults()
		}
		set := func(dst *bool, v *bool) {
			if v != nil {
				*dst = *v
			}
		}
		set(&s.StripReferrer, body.StripReferrer)
		set(&s.StripTracking, body.StripTracking)
		set(&s.PlainUserAgent, body.PlainUserAgent)
		set(&s.DoH, body.DoH)
		set(&s.ConnectionLog, body.ConnectionLog)
		set(&s.AdminGuard, body.AdminGuard)
		set(&s.ImageProxy, body.ImageProxy)
		set(&s.NoCookieYouTube, body.NoCookieYouTube)
		set(&s.BlockWebFonts, body.BlockWebFonts)
		if body.Proxy != nil {
			p := strings.TrimSpace(*body.Proxy)
			// Settings shows the password as xxxxx; sending that back keeps it.
			if p != privacy.Redacted(privacy.Current().Proxy) || p == "" {
				s.Proxy = p
			}
		}
		if body.DoHURL != nil {
			s.DoHURL = strings.TrimSpace(*body.DoHURL)
		}
		if err := privacy.Save(s); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"ok": false, "error": err.Error()})
			return
		}
		log.Printf("🛡️ Privacy guard settings changed")
		c.JSON(http.StatusOK, privacyView())
	}
}

// ClearPrivacyLog forgets the connection log.
func ClearPrivacyLog() gin.HandlerFunc {
	return func(c *gin.Context) {
		privacy.ClearLog()
		c.JSON(http.StatusOK, privacyView())
	}
}

// TMDBImageProxy serves /api/img/tmdb/<size>/<file> from the server's cache.
// If TMDB can't be reached and the picture isn't cached yet, the browser is
// sent to TMDB itself so posters still show.
func TMDBImageProxy() gin.HandlerFunc {
	return func(c *gin.Context) {
		p := c.Param("path")
		if !privacy.ValidTMDBImagePath(p) {
			c.Status(http.StatusNotFound)
			return
		}
		file, ctype, err := privacy.TMDBImage(c.Request.Context(), p)
		if err != nil {
			c.Header("Cache-Control", "no-store")
			c.Redirect(http.StatusFound, "https://image.tmdb.org/t/p"+p)
			return
		}
		c.Header("Content-Type", ctype)
		c.Header("Cache-Control", "public, max-age=31536000, immutable")
		c.Header("X-Content-Type-Options", "nosniff")
		if ctype == "image/svg+xml" {
			c.Header("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
		}
		c.File(file)
	}
}

// AdminGuard refuses admin actions (and the terminal's WebSocket) sent by a
// page on another website. See privacy.CrossSiteAdmin.
func AdminGuard(c *gin.Context) {
	r := c.Request
	if !strings.HasPrefix(r.URL.Path, "/api/admin") || !privacy.IsStateChanging(r) || !privacy.Current().AdminGuard {
		return
	}
	if privacy.CrossSiteAdmin(r) {
		log.Printf("🛡️ Privacy guard: refused %s %s from another website (Origin %q)", r.Method, r.URL.Path, r.Header.Get("Origin"))
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"ok": false, "error": "Admin actions can only come from HomeFlix's own pages."})
	}
}
