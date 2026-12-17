package privacy

import (
	"sort"
	"sync"
	"time"
)

// Entry is one outbound request. Only the host is kept, never the path or
// query, so the log doesn't become a record of what was searched or watched.
type Entry struct {
	Time   time.Time `json:"time"`
	Host   string    `json:"host"`
	Method string    `json:"method"`
	Status int       `json:"status,omitempty"`
	Millis int64     `json:"ms"`
	Route  string    `json:"route"`
	Error  string    `json:"error,omitempty"`
}

// HostCount totals the requests to one host since the server started or the log was cleared.
type HostCount struct {
	Host     string    `json:"host"`
	Count    int       `json:"count"`
	Failures int       `json:"failures"`
	Last     time.Time `json:"last"`
	Purpose  string    `json:"purpose,omitempty"`
}

const logSize = 300

var (
	logMu   sync.Mutex
	ring    [logSize]Entry
	ringN   int
	ringPos int
	hosts   = map[string]*HostCount{}
)

func record(e Entry) {
	if !Current().ConnectionLog {
		return
	}
	logMu.Lock()
	defer logMu.Unlock()
	ring[ringPos] = e
	ringPos = (ringPos + 1) % logSize
	if ringN < logSize {
		ringN++
	}
	h := hosts[e.Host]
	if h == nil {
		if len(hosts) > 1000 {
			hosts = map[string]*HostCount{}
		}
		h = &HostCount{Host: e.Host, Purpose: Purpose(e.Host)}
		hosts[e.Host] = h
	}
	h.Count++
	if e.Error != "" || e.Status >= 400 {
		h.Failures++
	}
	h.Last = e.Time
}

// Recent returns up to n entries, newest first.
func Recent(n int) []Entry {
	logMu.Lock()
	defer logMu.Unlock()
	if n <= 0 || n > ringN {
		n = ringN
	}
	out := make([]Entry, 0, n)
	for i := 1; i <= n; i++ {
		out = append(out, ring[(ringPos-i+logSize)%logSize])
	}
	return out
}

// Hosts returns the per-host totals, busiest first.
func Hosts() []HostCount {
	logMu.Lock()
	defer logMu.Unlock()
	out := make([]HostCount, 0, len(hosts))
	for _, h := range hosts {
		out = append(out, *h)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Host < out[j].Host
	})
	return out
}

// ClearLog forgets every entry and total.
func ClearLog() {
	logMu.Lock()
	ring = [logSize]Entry{}
	ringN, ringPos = 0, 0
	hosts = map[string]*HostCount{}
	logMu.Unlock()
}

// Purpose names what HomeFlix uses a host for, for the log in Settings.
func Purpose(host string) string {
	switch {
	case hostIn(host, []string{"api.themoviedb.org", "themoviedb.org"}):
		return "Movie and show details (TMDB)"
	case hostIn(host, []string{"image.tmdb.org"}):
		return "Posters and backdrops (TMDB)"
	case hostIn(host, []string{"youtube.com", "googlevideo.com", "ytimg.com", "youtu.be"}):
		return "Trailers and live channels (YouTube)"
	case hostIn(host, []string{"generativelanguage.googleapis.com"}):
		return "AI descriptions (Google Gemini)"
	case hostIn(host, []string{"googleapis.com"}):
		return "Google API"
	case hostIn(host, []string{"opensubtitles.com", "opensubtitles.org"}):
		return "Subtitles (OpenSubtitles)"
	case hostIn(host, []string{"github.com", "githubusercontent.com"}):
		return "Updates and community board (GitHub)"
	case hostIn(host, []string{"1.1.1.1", "cloudflare-dns.com", "dns.google", "dns.quad9.net"}):
		return "DNS-over-HTTPS"
	case hostIn(host, []string{"iptv-org.github.io"}):
		return "Live TV channel list"
	}
	return ""
}
