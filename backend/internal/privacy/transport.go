package privacy

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

var (
	installOnce sync.Once
	guarded     *http.Transport // the default transport, configured by the guard
)

// Install puts the guard in front of http.DefaultTransport. Every client that
// doesn't bring its own transport (http.Get, http.DefaultClient,
// &http.Client{Timeout: …}) then goes through it. Call it once, early in
// main, before services create clients.
func Install() {
	installOnce.Do(func() {
		base, ok := http.DefaultTransport.(*http.Transport)
		if !ok {
			return
		}
		t := base.Clone()
		dialer := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
		t.Proxy = proxyFor
		t.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			return dial(ctx, dialer, network, addr)
		}
		guarded = t
		http.DefaultTransport = &Transport{Base: t}
	})
}

func closeIdle() {
	if guarded != nil {
		guarded.CloseIdleConnections()
	}
}

// Transport applies the request side of the guard, then hands the request to Base.
type Transport struct{ Base http.RoundTripper }

// Headers that would tell a third party who is behind the server, or which
// page a request came from. Outbound server requests have no reason to carry them.
var leakHeaders = []string{"Referer", "X-Forwarded-For", "X-Forwarded-Host", "X-Real-Ip", "Forwarded", "Via", "Cf-Connecting-Ip", "True-Client-Ip"}

// Services that need the HomeFlix name in the User-Agent (their API rules).
var uaKeepHosts = []string{"api.opensubtitles.com", "dl.opensubtitles.com", "api.github.com", "raw.githubusercontent.com", "github.com"}

func (g *Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	s := Current()
	host := strings.ToLower(req.URL.Hostname())
	if Disabled() || IsLocalHost(host) {
		return g.Base.RoundTrip(req)
	}
	if s.StripReferrer || s.StripTracking || s.PlainUserAgent {
		req = req.Clone(req.Context()) // never change the caller's request
		if s.StripReferrer {
			for _, h := range leakHeaders {
				req.Header.Del(h)
			}
		}
		if s.StripTracking {
			if q, changed := stripTracking(req.URL.RawQuery); changed {
				req.URL.RawQuery = q
			}
		}
		if s.PlainUserAgent && !hostIn(host, uaKeepHosts) {
			if ua := req.Header.Get("User-Agent"); ua != "" && strings.Contains(strings.ToLower(ua), "homeflix") {
				req.Header.Set("User-Agent", plainUA(ua))
			}
		}
	}
	start := time.Now()
	res, err := g.Base.RoundTrip(req)
	if s.ConnectionLog {
		status := 0
		if res != nil {
			status = res.StatusCode
		}
		record(Entry{Time: start, Host: host, Method: req.Method, Status: status, Millis: time.Since(start).Milliseconds(), Route: route(s, req), Error: errText(err)})
	}
	return res, err
}

// plainUA removes the HomeFlix product (and a project URL) from a User-Agent,
// keeping the rest. It never adds anything that imitates a browser.
var (
	uaURL      = regexp.MustCompile(`\+?https?://[^\s;)]*`)
	uaHomeflix = regexp.MustCompile(`(?i)homeflix[-\w]*(/[\w.]+)?(\s+v?[\d.]+)?`)
	uaSemi     = regexp.MustCompile(`\(\s*(;\s*)*|(\s*;)*\s*\)|;(\s*;)+`)
)

func plainUA(ua string) string {
	out := uaHomeflix.ReplaceAllString(uaURL.ReplaceAllString(ua, ""), "")
	out = uaSemi.ReplaceAllStringFunc(out, func(m string) string {
		switch {
		case strings.HasPrefix(m, "("):
			return "("
		case strings.HasSuffix(m, ")"):
			return ")"
		}
		return ";"
	})
	out = strings.ReplaceAll(out, "()", "")
	out = strings.Join(strings.Fields(out), " ")
	if out == "" {
		return "Go-http-client/1.1"
	}
	return out
}

func hostIn(host string, list []string) bool {
	for _, h := range list {
		if host == h || strings.HasSuffix(host, "."+h) {
			return true
		}
	}
	return false
}

var trackingParams = map[string]bool{
	"fbclid": true, "gclid": true, "dclid": true, "gbraid": true, "wbraid": true, "msclkid": true,
	"mc_cid": true, "mc_eid": true, "igshid": true, "yclid": true, "_ga": true, "_gl": true,
}

// stripTracking removes utm_* and other known tracking parameters. Every other
// parameter stays exactly as it was (signed URLs and API keys keep working).
func stripTracking(raw string) (string, bool) {
	if raw == "" || !strings.ContainsAny(raw, "_=") {
		return raw, false
	}
	parts := strings.Split(raw, "&")
	kept := parts[:0]
	changed := false
	for _, p := range parts {
		key := p
		if i := strings.IndexByte(p, '='); i >= 0 {
			key = p[:i]
		}
		k, err := url.QueryUnescape(key)
		if err != nil {
			k = key
		}
		k = strings.ToLower(k)
		if strings.HasPrefix(k, "utm_") || trackingParams[k] {
			changed = true
			continue
		}
		kept = append(kept, p)
	}
	return strings.Join(kept, "&"), changed
}

// IsLocalHost reports names and addresses on this machine or the local
// network: localhost, *.local, *.lan, and loopback, private, link-local and
// shared (CGNAT) IPs. The guard never proxies or rewrites these.
func IsLocalHost(host string) bool {
	host = strings.TrimSuffix(strings.Trim(strings.ToLower(host), "[]"), ".")
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") ||
		strings.HasSuffix(host, ".lan") || strings.HasSuffix(host, ".home.arpa") || strings.HasSuffix(host, ".internal") || !strings.Contains(host, ".") && !strings.Contains(host, ":") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	return isLocalIP(ip)
}

var cgnat = netip.MustParsePrefix("100.64.0.0/10")

func isLocalIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || cgnat.Contains(ip)
}

// proxyFor sends outbound requests through the configured proxy. Local
// addresses never go through it. With no proxy set, the usual HTTP_PROXY /
// HTTPS_PROXY environment variables still apply, as before the guard.
func proxyFor(req *http.Request) (*url.URL, error) {
	if IsLocalHost(req.URL.Hostname()) {
		return nil, nil
	}
	s := Current()
	if s.Proxy == "" {
		return http.ProxyFromEnvironment(req)
	}
	u, err := url.Parse(s.Proxy)
	if err != nil {
		return nil, err
	}
	if u.Scheme == "socks5h" {
		// Go's SOCKS5 client already sends the host name for the proxy to
		// resolve, which is what socks5h means elsewhere.
		u2 := *u
		u2.Scheme = "socks5"
		return &u2, nil
	}
	return u, nil
}

func route(s Settings, req *http.Request) string {
	if s.Proxy != "" {
		return "proxy"
	}
	if s.DoH {
		return "direct, DNS-over-HTTPS"
	}
	return "direct"
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if len(msg) > 160 {
		msg = msg[:160]
	}
	return msg
}

// YtDlpArgs returns the --proxy option for yt-dlp when an outbound proxy is
// set, so trailer downloads take the same route as the server's own requests.
func YtDlpArgs() []string {
	if p := Current().Proxy; p != "" && !Disabled() {
		return []string{"--proxy", p}
	}
	return nil
}
