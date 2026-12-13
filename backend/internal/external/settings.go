package external

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"
)

func privateFile(path string) bool {
	st, err := os.Lstat(path)
	return err == nil && st.Mode().IsRegular() && st.Mode().Perm()&0077 == 0
}

// Existing builds keep their directory. Any legacy ISP admin token is ignored.
func settingsConfig() (dir, key, problem string) {
	dir, explicit := os.LookupEnv("HOMEFLIX_EXTERNAL_DIR")
	if !explicit {
		const file = ".env.isp.local"
		if _, err := os.Lstat(file); os.IsNotExist(err) {
			return "", "", ""
		}
		if !privateFile(file) {
			return "", "", "Check permissions on backend/.env.isp.local (expected 600)."
		}
		cfg, err := godotenv.Read(file)
		if err != nil || cfg["HOMEFLIX_EXTERNAL_DIR"] == "" {
			return "", "", "Set HOMEFLIX_EXTERNAL_DIR in backend/.env.isp.local."
		}
		dir = cfg["HOMEFLIX_EXTERNAL_DIR"]
	}
	if dir == "" {
		return "", "", ""
	}
	key = os.Getenv("HOMEFLIX_SETTINGS_SIGNING_KEY")
	const file = ".env.isp-session.local"
	if key == "" && privateFile(file) {
		raw, _ := os.ReadFile(file)
		key = strings.TrimSpace(string(raw))
	}
	if b, err := hex.DecodeString(key); err != nil || len(b) != 32 || key != strings.ToLower(key) {
		return "", "", "Run bash scripts/build-isp.sh as the HomeFlix service user and restart HomeFlix."
	}
	return dir, key, ""
}

func settingsSignature(key, expiry string) string {
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte("homeflix-settings-v1:" + expiry))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func settingsSession(r *http.Request, key string) bool {
	cookie, err := r.Cookie("hf_settings")
	if err != nil {
		return false
	}
	expiry, sig, ok := strings.Cut(cookie.Value, ".")
	n, err := strconv.ParseInt(expiry, 10, 64)
	return ok && err == nil && n > time.Now().Unix() && hmac.Equal([]byte(sig), []byte(settingsSignature(key, expiry)))
}

func guard(key string) gin.HandlerFunc {
	return func(c *gin.Context) {
		r := c.Request
		c.Header("Cache-Control", "private, no-store")
		if site := r.Header.Get("Sec-Fetch-Site"); (site != "" && site != "same-origin" && site != "none") || (r.Method != "GET" && r.Header.Get("X-HomeFlix-Settings") != "1") {
			c.AbortWithStatus(403)
			return
		}
		if !settingsSession(r, key) && !canPlay(r, key) {
			c.AbortWithStatus(401)
			return
		}
		r.Body = http.MaxBytesReader(c.Writer, r.Body, 1<<20)
		c.Next()
	}
}

func unavailable(api *gin.RouterGroup, reason string) {
	api.GET("/admin/external", func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		c.JSON(503, gin.H{"error": reason})
	})
}
