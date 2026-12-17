package privacy

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"
)

// dial opens outbound connections. With DNS-over-HTTPS on and no proxy, the
// host name is resolved by the DoH resolver instead of the system's DNS, so
// the network the server sits on doesn't see which names it looks up. If the
// resolver can't answer, the system resolver is used so nothing breaks; the
// connection log shows when that happened.
func dial(ctx context.Context, d *net.Dialer, network, addr string) (net.Conn, error) {
	s := Current()
	host, port, err := net.SplitHostPort(addr)
	if err != nil || !s.DoH || s.Proxy != "" || IsLocalHost(host) {
		return d.DialContext(ctx, network, addr)
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return d.DialContext(ctx, network, addr)
	}
	ips, err := resolveDoH(ctx, s.DoHURL, host)
	if err != nil || len(ips) == 0 {
		record(Entry{Time: time.Now(), Host: host, Method: "DNS", Route: "system DNS (DNS-over-HTTPS failed)", Error: errText(err)})
		return d.DialContext(ctx, network, addr)
	}
	var lastErr error
	for _, ip := range ips {
		if isLocalIP(ip) {
			continue // a public name that resolves to the local network is refused (DNS rebinding)
		}
		c, err := d.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return c, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = errors.New("DNS-over-HTTPS returned only local addresses for " + host)
	}
	return nil, lastErr
}

type dohAnswer struct {
	ips     []netip.Addr
	expires time.Time
}

var (
	dohMu    sync.Mutex
	dohCache = map[string]dohAnswer{}
	// The resolver's own client dials directly: it must not use the guard.
	dohClient = &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{
		Proxy: nil, TLSHandshakeTimeout: 5 * time.Second, MaxIdleConns: 4, IdleConnTimeout: 90 * time.Second, ForceAttemptHTTP2: true,
	}}
	dohLogOnce sync.Once
)

func resetDoHCache() {
	dohMu.Lock()
	dohCache = map[string]dohAnswer{}
	dohMu.Unlock()
}

// resolveDoH asks a JSON DNS-over-HTTPS resolver (Cloudflare, Google and
// Quad9 all speak it) for A and AAAA records, cached for the records' TTL.
func resolveDoH(ctx context.Context, endpoint, host string) ([]netip.Addr, error) {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	dohMu.Lock()
	if a, ok := dohCache[host]; ok && time.Now().Before(a.expires) {
		dohMu.Unlock()
		return a.ips, nil
	}
	dohMu.Unlock()

	var ips []netip.Addr
	ttl := uint32(3600)
	var firstErr error
	for _, typ := range []string{"A", "AAAA"} {
		got, t, err := queryDoH(ctx, endpoint, host, typ)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		ips = append(ips, got...)
		if t < ttl {
			ttl = t
		}
	}
	if len(ips) == 0 {
		if firstErr == nil {
			firstErr = errors.New("no address for " + host)
		}
		return nil, firstErr
	}
	if ttl < 60 {
		ttl = 60
	}
	dohMu.Lock()
	if len(dohCache) > 2048 {
		dohCache = map[string]dohAnswer{}
	}
	dohCache[host] = dohAnswer{ips: ips, expires: time.Now().Add(time.Duration(ttl) * time.Second)}
	dohMu.Unlock()
	dohLogOnce.Do(func() {
		log.Printf("🛡️ Privacy guard: resolving outbound names over DNS-over-HTTPS (%s)", endpoint)
	})
	return ips, nil
}

func queryDoH(ctx context.Context, endpoint, host, typ string) ([]netip.Addr, uint32, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return nil, 0, err
	}
	q := u.Query()
	q.Set("name", host)
	q.Set("type", typ)
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Accept", "application/dns-json")
	res, err := dohClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, 0, errors.New("DNS-over-HTTPS resolver returned " + res.Status)
	}
	var body struct {
		Status int `json:"Status"`
		Answer []struct {
			Type int    `json:"type"`
			TTL  uint32 `json:"TTL"`
			Data string `json:"data"`
		} `json:"Answer"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(nil, res.Body, 64<<10)).Decode(&body); err != nil {
		return nil, 0, err
	}
	want := 1
	if typ == "AAAA" {
		want = 28
	}
	var ips []netip.Addr
	ttl := uint32(3600)
	for _, a := range body.Answer {
		if a.Type != want {
			continue
		}
		ip, err := netip.ParseAddr(strings.TrimSpace(a.Data))
		if err != nil {
			continue
		}
		ips = append(ips, ip)
		if a.TTL < ttl {
			ttl = a.TTL
		}
	}
	return ips, ttl, nil
}
