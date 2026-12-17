package privacy

import (
	"net"
	"net/http"
	"net/url"
	"strings"
)

// CrossSiteAdmin reports whether an admin request was sent by a page on
// another website. Browsers let any page send a plain POST to a LAN address,
// so without this a web page Ferdous visits could call the admin API
// (including the terminal) on his server. Requests with no Origin and no
// Sec-Fetch-Site header (the TV app, curl, scripts) are not browsers and pass.
func CrossSiteAdmin(r *http.Request) bool {
	switch strings.ToLower(r.Header.Get("Sec-Fetch-Site")) {
	case "cross-site":
		return true
	case "same-origin", "same-site", "none":
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return false
	}
	if origin == "null" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() == "" {
		return true
	}
	oh := strings.ToLower(u.Hostname())
	if u.Scheme == "tauri" || oh == "tauri.localhost" || oh == "localhost" || oh == "127.0.0.1" || oh == "::1" {
		return false
	}
	for _, h := range []string{r.Host, r.Header.Get("X-Forwarded-Host")} {
		for _, part := range strings.Split(h, ",") {
			part = strings.TrimSpace(part)
			if host, _, err := net.SplitHostPort(part); err == nil {
				part = host
			}
			if part != "" && strings.EqualFold(strings.Trim(part, "[]"), oh) {
				return false
			}
		}
	}
	return true
}

// IsStateChanging is true for methods that change something, and for
// WebSocket upgrades (the terminal stream), which browsers never preflight.
func IsStateChanging(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
	}
	return true
}
