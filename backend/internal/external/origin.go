// Package external keeps optional remote media outside the filesystem scanner.
package external

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"
)

type Origin struct {
	Address string `json:"address" gorm:"uniqueIndex"`
	IP      string `json:"ip"`
}

func (o Origin) validate() error {
	u, err := url.Parse(o.Address)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Hostname() != u.Host || o.Address != "https://"+u.Host || strings.ContainsAny(u.Host, "[]%") {
		return errors.New("use an HTTPS origin with no credentials, port, or path")
	}
	ip, err := netip.ParseAddr(o.IP)
	if err != nil || !ip.Is4() || !ip.IsGlobalUnicast() || ip.As4()[0] == 0 || ip.As4()[0] >= 224 || ip.String() == "100.100.100.200" {
		return errors.New("enter the server's exact unicast IPv4 address")
	}
	return nil
}

func validPath(path string) bool {
	u, err := url.ParseRequestURI(path)
	if err != nil || u.IsAbs() || u.Host != "" || u.RawQuery != "" || u.ForceQuery || !strings.HasPrefix(path, "/") || strings.ContainsAny(path, "?#") || strings.ContainsAny(u.Path, "\\\r\n\x00") || strings.Contains(u.Path, "//") {
		return false
	}
	for _, p := range strings.Split(u.Path, "/") {
		if p == ".." || p == "." {
			return false
		}
	}
	return true
}

type fetchFunc func(context.Context, Origin, string, string, string) (*http.Response, error)

// Pin every socket to the explicitly approved IP. The original hostname remains
// in the request for SNI and certificate verification. Never forward client headers.
func fetch(ctx context.Context, o Origin, method, path, byteRange string) (*http.Response, error) {
	if err := o.validate(); err != nil {
		return nil, err
	}
	if !validPath(path) && !(method == http.MethodGet && byteRange == "" && (validPage(path) || (o.Address == dhakaOrigin && dhakaFeed.MatchString(path)))) {
		return nil, errors.New("expected a path on the approved server")
	}
	tr := originTransport(o)
	for hop := 0; ; hop++ {
		req, err := http.NewRequestWithContext(ctx, method, o.Address+path, nil)
		if err != nil {
			return nil, errors.New("invalid request")
		}
		if byteRange != "" {
			req.Header.Set("Range", byteRange)
		}
		req.Header.Set("Accept-Encoding", "identity")
		// A single RoundTrip does not follow redirects or consult proxy environment variables.
		res, err := tr.RoundTrip(req)
		if err != nil {
			return nil, errors.New("HTTPS connection failed. Check the approved IP, certificate and server route")
		}
		if res.StatusCode/100 == 3 && hop < 2 {
			// Some file servers redirect to a canonical path (a trailing slash,
			// re-encoded name). Follow that only on the same approved origin.
			next, ok := sameOriginRedirect(o, req.URL, res.Header.Get("Location"))
			res.Body.Close()
			if ok {
				path = next
				continue
			}
			return nil, fmt.Errorf("server redirected away from the approved origin (HTTP %d)", res.StatusCode)
		}
		if res.StatusCode/100 != 2 {
			res.Body.Close()
			return nil, fmt.Errorf("server returned HTTP %d", res.StatusCode)
		}
		return res, nil
	}
}

func sameOriginRedirect(o Origin, base *url.URL, location string) (string, bool) {
	if location == "" {
		return "", false
	}
	u, err := base.Parse(location)
	if err != nil || u.Scheme != "https" || u.Host != base.Host || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", false
	}
	p := u.EscapedPath()
	return p, validPath(p) && o.Address+p != base.String()
}

// Seeking makes players open many short Range requests. A fresh TCP and TLS
// handshake to the provider for each one made starts and seeks slow, so keep a
// small idle pool per approved origin and pinned IP. Nothing is cached on disk.
var (
	transportsMu sync.Mutex
	transports   = map[Origin]*http.Transport{}
)

func originTransport(o Origin) *http.Transport {
	transportsMu.Lock()
	defer transportsMu.Unlock()
	if tr := transports[o]; tr != nil {
		return tr
	}
	if len(transports) >= 16 {
		// Origins only change from settings; drop stale pools rather than grow.
		for k, tr := range transports {
			tr.CloseIdleConnections()
			delete(transports, k)
		}
	}
	ip := o.IP
	tr := &http.Transport{
		DisableCompression: true, TLSHandshakeTimeout: 6 * time.Second, ResponseHeaderTimeout: 10 * time.Second, MaxResponseHeaderBytes: 32768,
		MaxIdleConns: 8, MaxIdleConnsPerHost: 8, IdleConnTimeout: 45 * time.Second,
		ReadBufferSize: 256 << 10, WriteBufferSize: 16 << 10,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			d := net.Dialer{Timeout: 6 * time.Second, KeepAlive: 30 * time.Second}
			return d.DialContext(ctx, "tcp4", net.JoinHostPort(ip, "443"))
		},
	}
	transports[o] = tr
	return tr
}
