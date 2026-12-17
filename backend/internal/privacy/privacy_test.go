package privacy

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

type captureRT struct{ got *http.Request }

func (c *captureRT) RoundTrip(r *http.Request) (*http.Response, error) {
	c.got = r
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("")), Header: http.Header{}, Request: r}, nil
}

func useSettings(t *testing.T, s Settings) {
	t.Helper()
	t.Setenv("HOMEFLIX_PRIVACY_FILE", filepath.Join(t.TempDir(), "privacy.json"))
	if err := Save(s); err != nil {
		t.Fatal(err)
	}
}

func TestTransportStripsLeaks(t *testing.T) {
	s := Defaults()
	s.PlainUserAgent = true
	useSettings(t, s)
	c := &captureRT{}
	tr := &Transport{Base: c}
	req, _ := http.NewRequest("GET", "https://api.themoviedb.org/3/movie/1?api_key=k&utm_source=x&language=en&fbclid=1", nil)
	req.Header.Set("Referer", "http://192.168.0.109:3008/movie/1")
	req.Header.Set("X-Forwarded-For", "192.168.0.20")
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; HomeFlix/5.5; +https://github.com/azad25/homeflix-wifi)")
	if _, err := tr.RoundTrip(req); err != nil {
		t.Fatal(err)
	}
	g := c.got
	if g.Header.Get("Referer") != "" || g.Header.Get("X-Forwarded-For") != "" {
		t.Fatalf("leak headers kept: %v", g.Header)
	}
	if g.URL.RawQuery != "api_key=k&language=en" {
		t.Fatalf("query = %q", g.URL.RawQuery)
	}
	if ua := g.Header.Get("User-Agent"); strings.Contains(strings.ToLower(ua), "homeflix") || strings.Contains(ua, "github") {
		t.Fatalf("UA still names HomeFlix: %q", ua)
	}
	if req.Header.Get("Referer") == "" {
		t.Fatal("caller's request was changed")
	}
	if len(Recent(5)) == 0 || Recent(1)[0].Host != "api.themoviedb.org" {
		t.Fatalf("log = %+v", Recent(5))
	}
}

func TestTransportLeavesLocalAndKeepsOpenSubtitlesUA(t *testing.T) {
	s := Defaults()
	s.PlainUserAgent = true
	useSettings(t, s)
	c := &captureRT{}
	tr := &Transport{Base: c}
	req, _ := http.NewRequest("GET", "http://192.168.0.5:9117/api?utm_source=x", nil)
	req.Header.Set("Referer", "r")
	tr.RoundTrip(req)
	if c.got != req {
		t.Fatal("local request should pass through untouched")
	}
	req, _ = http.NewRequest("GET", "https://api.opensubtitles.com/api/v1/subtitles", nil)
	req.Header.Set("User-Agent", "HomeFlix v1.0")
	tr.RoundTrip(req)
	if c.got.Header.Get("User-Agent") != "HomeFlix v1.0" {
		t.Fatal("OpenSubtitles needs its app name")
	}
}

func TestPlainUA(t *testing.T) {
	for in, want := range map[string]string{
		"HomeFlix-Server": "Go-http-client/1.1",
		"HomeFlix v1.0":   "Go-http-client/1.1",
		"HomeFlix-TV/1.0": "Go-http-client/1.1",
		"Mozilla/5.0 (compatible; HomeFlix/5.5; +https://github.com/azad25/homeflix-wifi)": "Mozilla/5.0 (compatible)",
	} {
		if got := plainUA(in); got != want {
			t.Errorf("plainUA(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestIsLocalHost(t *testing.T) {
	for _, h := range []string{"localhost", "127.0.0.1", "192.168.0.109", "10.1.2.3", "172.17.50.240", "100.64.1.1", "::1", "nas.local", "jackett"} {
		if !IsLocalHost(h) {
			t.Errorf("%s should be local", h)
		}
	}
	for _, h := range []string{"api.themoviedb.org", "8.8.8.8", "dhakamovie.com", "2606:4700::1111"} {
		if IsLocalHost(h) {
			t.Errorf("%s should not be local", h)
		}
	}
}

func TestProxySettings(t *testing.T) {
	for _, ok := range []string{"", "socks5://127.0.0.1:9050", "socks5h://u:p@host:1080", "http://proxy:3128", "https://p.example:443"} {
		if err := ValidateProxy(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"ftp://x:1", "127.0.0.1:9050", "socks5://", "http://p:1/path"} {
		if ValidateProxy(bad) == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
	s := Defaults()
	s.Proxy = "socks5h://127.0.0.1:9050"
	useSettings(t, s)
	u, _ := proxyFor(httptest.NewRequest("GET", "https://api.themoviedb.org/3", nil))
	if u == nil || u.String() != "socks5://127.0.0.1:9050" {
		t.Fatalf("proxy = %v", u)
	}
	u, _ = proxyFor(httptest.NewRequest("GET", "http://192.168.0.5/x", nil))
	if u != nil {
		t.Fatal("local addresses must not use the proxy")
	}
	if Redacted("socks5://me:secret@h:1") != "socks5://me:xxxxx@h:1" {
		t.Fatal(Redacted("socks5://me:secret@h:1"))
	}
}

func TestDisabledEnv(t *testing.T) {
	useSettings(t, Defaults())
	t.Setenv("HOMEFLIX_PRIVACY", "off")
	if Current().StripReferrer || Current().ImageProxy {
		t.Fatal("HOMEFLIX_PRIVACY=off must turn every switch off")
	}
}

func TestDoHAnswer(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "application/dns-json" || r.URL.Query().Get("name") != "api.themoviedb.org" {
			http.Error(w, "bad", 400)
			return
		}
		if r.URL.Query().Get("type") == "A" {
			io.WriteString(w, `{"Status":0,"Answer":[{"type":5,"TTL":30,"data":"x."},{"type":1,"TTL":300,"data":"13.224.1.2"}]}`)
			return
		}
		io.WriteString(w, `{"Status":0}`)
	}))
	defer srv.Close()
	old := dohClient
	dohClient = srv.Client()
	defer func() { dohClient = old }()
	resetDoHCache()
	ips, err := resolveDoH(context.Background(), srv.URL+"/dns-query", "api.themoviedb.org")
	if err != nil || len(ips) != 1 || ips[0].String() != "13.224.1.2" {
		t.Fatalf("ips=%v err=%v", ips, err)
	}
}

func TestCrossSiteAdmin(t *testing.T) {
	cases := []struct {
		host, origin, sfs, xfh string
		cross                  bool
	}{
		{"192.168.0.109:8252", "", "", "", false},                                   // TV app, curl
		{"192.168.0.109:8252", "http://192.168.0.109:3008", "same-site", "", false}, // web app
		{"192.168.0.109:8252", "http://192.168.0.109:3008", "", "", false},          // older browser
		{"localhost:8252", "https://homeflix.ferdousazad.com", "same-origin", "", false},
		{"localhost:8252", "https://homeflix.ferdousazad.com", "", "homeflix.ferdousazad.com", false},
		{"192.168.0.109:8252", "https://evil.example", "cross-site", "", true},
		{"192.168.0.109:8252", "https://evil.example", "", "", true},
		{"192.168.0.109:8252", "null", "", "", true},
		{"192.168.0.109:8252", "tauri://localhost", "", "", false},
		{"192.168.0.109:8252", "http://tauri.localhost", "cross-site", "", false},       // desktop app (Windows style)
		{"localhost:8252", "http://192.168.0.109:3008", "cross-site", "", false},        // page on the LAN IP calling localhost
		{"192.168.0.109:8252", "http://localhost:3008", "cross-site", "", false},        // page on localhost calling the LAN IP
		{"192.168.0.109:8252", "http://192.168.0.109:3009", "same-site", "", false},     // setup page
		{"localhost:8252", "http://azad-desktop:3008", "", "azad-desktop:3008", false},  // machine name through the web app's proxy
		{"192.168.0.109:8252", "http://homeflix.local:3008", "cross-site", "", false},   // .local name calling the IP
		{"100.101.102.103:8252", "http://100.101.102.103:3008", "same-site", "", false}, // Tailscale
		{"192.168.0.109:8252", "http://10.0.0.5:3008", "", "", false},                   // another LAN page
		{"homeflix.ferdousazad.com", "https://evil.example", "", "homeflix.ferdousazad.com", true},
		{"192.168.0.109:8252", "https://192-168-0-109.evil.example", "cross-site", "", true},
	}
	for _, c := range cases {
		r := httptest.NewRequest("POST", "http://"+c.host+"/api/admin/system/command", nil)
		r.Host = c.host
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		if c.sfs != "" {
			r.Header.Set("Sec-Fetch-Site", c.sfs)
		}
		if c.xfh != "" {
			r.Header.Set("X-Forwarded-Host", c.xfh)
		}
		if got := CrossSiteAdmin(r); got != c.cross {
			t.Errorf("%+v: cross=%v", c, got)
		}
	}
}

func TestTMDBImagePath(t *testing.T) {
	for _, ok := range []string{"/w500/abc123.jpg", "/original/x-Y_z9.png", "/h632/abcd.webp"} {
		if !ValidTMDBImagePath(ok) {
			t.Errorf("%s should pass", ok)
		}
	}
	for _, bad := range []string{"/w500/../etc/passwd", "/w500/a.jpg?x=1", "/evil/abcd.jpg", "w500/abcd.jpg", "/w500/abcd.exe"} {
		if ValidTMDBImagePath(bad) {
			t.Errorf("%s should fail", bad)
		}
	}
}
