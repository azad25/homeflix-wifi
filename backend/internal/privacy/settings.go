// Package privacy is the HomeFlix privacy guard (docs/PRIVACY_GUARD.md).
//
// It covers what the server itself sends to third parties (TMDB, YouTube,
// OpenSubtitles, GitHub, news feeds, Gemini): every request made with Go's
// default HTTP transport goes through the guard, which drops the Referer,
// strips tracking parameters, can route through an outbound proxy and can
// resolve names over DNS-over-HTTPS. It also keeps a short log of which hosts
// the server talked to, and serves TMDB pictures from a local cache so
// browsers never contact TMDB themselves.
//
// Requests to addresses on the local network and to the ISP catalog are left
// exactly as they are: the ISP catalog uses its own pinned connection
// (internal/external/origin.go), which the guard does not touch.
package privacy

import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
)

// Settings are kept in .privacy.json in the repository root (gitignored).
type Settings struct {
	// Server side.
	StripReferrer  bool   `json:"strip_referrer"`        // drop Referer and client-IP headers on outbound requests
	StripTracking  bool   `json:"strip_tracking_params"` // drop utm_*, fbclid, gclid… from outbound URLs
	PlainUserAgent bool   `json:"plain_user_agent"`      // drop the HomeFlix name from outbound User-Agent headers
	Proxy          string `json:"proxy"`                 // "" = none; http://, https://, socks5:// or socks5h://
	DoH            bool   `json:"doh"`                   // resolve outbound names with DNS-over-HTTPS
	DoHURL         string `json:"doh_url"`               // JSON DoH endpoint, default https://1.1.1.1/dns-query
	ConnectionLog  bool   `json:"connection_log"`        // remember the last outbound hosts (host names only)
	AdminGuard     bool   `json:"admin_guard"`           // refuse admin actions sent by other websites

	// Browser side (read by the web app from GET /api/privacy).
	ImageProxy      bool `json:"image_proxy"`      // TMDB pictures through the server's cache
	NoCookieYouTube bool `json:"nocookie_youtube"` // trailers from youtube-nocookie.com
	BlockWebFonts   bool `json:"block_web_fonts"`  // no Google Fonts requests from the browser
}

// DefaultDoHURL is Cloudflare's resolver by IP, so finding it needs no DNS.
const DefaultDoHURL = "https://1.1.1.1/dns-query"

// Defaults are the settings used until something is saved: everything that
// cannot break playback or sources is on; proxy and DNS-over-HTTPS are off.
func Defaults() Settings {
	return Settings{
		// On by default: these change nothing a user can see. The server never
		// sets the stripped headers or tags itself, and the admin guard only
		// refuses admin actions sent from a public website.
		StripReferrer: true, StripTracking: true, ConnectionLog: true, AdminGuard: true,
		// Off by default: these change how pages load (posters through the
		// server, another YouTube host, other fonts), so they are opt-in in
		// Settings > Privacy.
		DoHURL: DefaultDoHURL,
	}
}

var (
	current  atomic.Pointer[Settings]
	saveMu   sync.Mutex
	filePath string
)

// Disabled reports HOMEFLIX_PRIVACY=off: the guard then changes nothing and
// the server behaves as it did before the guard existed.
func Disabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("HOMEFLIX_PRIVACY"))) {
	case "off", "0", "false", "no", "disabled":
		return true
	}
	return false
}

// Current returns the settings in force. With HOMEFLIX_PRIVACY=off every
// switch reads as off.
func Current() Settings {
	if Disabled() {
		return Settings{DoHURL: DefaultDoHURL}
	}
	if s := current.Load(); s != nil {
		return *s
	}
	s := load()
	current.Store(&s)
	return s
}

func settingsFile() string {
	if p := strings.TrimSpace(os.Getenv("HOMEFLIX_PRIVACY_FILE")); p != "" {
		return p
	}
	if filePath != "" {
		return filePath
	}
	dir, err := os.Getwd()
	if err != nil {
		return ".privacy.json"
	}
	for d := dir; ; {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			filePath = filepath.Join(d, ".privacy.json")
			return filePath
		}
		parent := filepath.Dir(d)
		if parent == d {
			break
		}
		d = parent
	}
	filePath = filepath.Join(dir, ".privacy.json")
	return filePath
}

func load() Settings {
	s := Defaults()
	if data, err := os.ReadFile(settingsFile()); err == nil {
		_ = json.Unmarshal(data, &s)
	}
	if v := strings.TrimSpace(os.Getenv("HOMEFLIX_PRIVACY_PROXY")); v != "" {
		s.Proxy = v
	}
	if s.DoHURL == "" {
		s.DoHURL = DefaultDoHURL
	}
	if ValidateProxy(s.Proxy) != nil {
		s.Proxy = "" // a bad saved value must not stop every outbound request
	}
	if ValidateDoH(s.DoHURL) != nil {
		s.DoHURL = DefaultDoHURL
	}
	return s
}

// Save validates and stores new settings, then applies them at once.
func Save(s Settings) error {
	if err := ValidateProxy(s.Proxy); err != nil {
		return err
	}
	if s.DoHURL == "" {
		s.DoHURL = DefaultDoHURL
	}
	if err := ValidateDoH(s.DoHURL); err != nil {
		return err
	}
	saveMu.Lock()
	defer saveMu.Unlock()
	data, _ := json.MarshalIndent(s, "", "  ")
	path := settingsFile()
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	current.Store(&s)
	resetDoHCache()
	closeIdle()
	return nil
}

// ValidateProxy accepts "" or an http, https, socks5 or socks5h URL with a host.
func ValidateProxy(raw string) error {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || u.Hostname() == "" {
		return errors.New("enter the proxy as scheme://host:port, for example socks5://127.0.0.1:9050")
	}
	switch u.Scheme {
	case "http", "https", "socks5", "socks5h":
	default:
		return errors.New("the proxy must start with http://, https://, socks5:// or socks5h://")
	}
	if u.Path != "" && u.Path != "/" || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("the proxy address takes no path or query")
	}
	return nil
}

// ValidateDoH accepts an https URL with a host.
func ValidateDoH(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return errors.New("the DNS-over-HTTPS address must be an https:// URL")
	}
	return nil
}

// Redacted is the proxy address without a password, for showing in Settings.
func Redacted(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.User == nil {
		return raw
	}
	if _, has := u.User.Password(); has {
		u.User = url.UserPassword(u.User.Username(), "xxxxx")
	}
	return u.String()
}
