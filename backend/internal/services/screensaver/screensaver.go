// Package screensaver builds the TV app's idle screen saver feed: trailers of
// upcoming titles mixed with clips of movies recently added to the library,
// each with the art the screen saver draws (backdrop, poster, title logo).
package screensaver

import "strings"

// Kinds of slide.
const (
	KindComingSoon = "coming_soon" // upcoming movie or series, with its trailer
	KindNew        = "new"         // recently added to the library, with its preview clip
)

// Item is one slide. URLs are server-relative ("/api/...") or absolute (TMDB art).
type Item struct {
	Key           string   `json:"key"`
	Kind          string   `json:"kind"`
	MediaType     string   `json:"media_type"` // movie | tv
	MediaID       uint     `json:"media_id,omitempty"`
	TMDBID        int      `json:"tmdb_id,omitempty"`
	Title         string   `json:"title"`
	Tagline       string   `json:"tagline,omitempty"`
	Overview      string   `json:"overview,omitempty"`
	Year          int      `json:"year,omitempty"`
	Rating        float64  `json:"rating,omitempty"`
	Certification string   `json:"certification,omitempty"`
	Genres        []string `json:"genres"`
	ReleaseDate   string   `json:"release_date,omitempty"`  // coming soon: YYYY-MM-DD
	ReleaseLabel  string   `json:"release_label,omitempty"` // coming soon series: "New Series" / "Season 3"
	DaysUntil     int      `json:"days_until,omitempty"`
	AddedAt       string   `json:"added_at,omitempty"` // new: RFC3339
	PosterURL     string   `json:"poster_url,omitempty"`
	BackdropURL   string   `json:"backdrop_url,omitempty"`
	LogoURL       string   `json:"logo_url,omitempty"`
	VideoURL      string   `json:"video_url,omitempty"`
	// Where to start the video and how long to show it, in seconds. Trailers
	// skip their studio cards and play a highlight instead of the whole thing.
	VideoStart    float64 `json:"video_start,omitempty"`
	VideoDuration float64 `json:"video_duration,omitempty"`
}

// HasVideo reports whether the slide can play a clip (else the app shows its art).
func (i Item) HasVideo() bool { return strings.TrimSpace(i.VideoURL) != "" }

// Highlight returns where a trailer of [duration] seconds should start and how
// long to play it: past the opening studio cards, about 30 seconds of it.
// Unknown or short videos play from the start, whole.
func Highlight(duration float64) (start, length float64) {
	const want = 30.0
	if duration <= want+10 {
		return 0, 0
	}
	start = duration * 0.12
	if start > 12 {
		start = 12
	}
	if start+want > duration {
		start = duration - want
	}
	return start, want
}

// Mix interleaves new arrivals and upcoming titles (new first), slides with a
// video before still-only ones in each list, and keeps at most [limit] slides.
// Duplicate keys and slides with no art at all are dropped.
func Mix(arrivals, upcoming []Item, limit int) []Item {
	if limit <= 0 {
		return []Item{}
	}
	a, u := videoFirst(usable(arrivals)), videoFirst(usable(upcoming))
	out := make([]Item, 0, limit)
	seen := map[string]bool{}
	add := func(it Item) {
		if len(out) < limit && !seen[it.Key] {
			seen[it.Key] = true
			out = append(out, it)
		}
	}
	for i := 0; i < len(a) || i < len(u); i++ {
		if i < len(a) {
			add(a[i])
		}
		if i < len(u) {
			add(u[i])
		}
	}
	return out
}

func usable(in []Item) []Item {
	out := make([]Item, 0, len(in))
	for _, it := range in {
		if it.Key == "" || strings.TrimSpace(it.Title) == "" {
			continue
		}
		if !it.HasVideo() && it.BackdropURL == "" && it.PosterURL == "" {
			continue
		}
		if it.Genres == nil {
			it.Genres = []string{}
		}
		out = append(out, it)
	}
	return out
}

// videoFirst keeps each list's order but moves still-only slides to the end.
func videoFirst(in []Item) []Item {
	out := make([]Item, 0, len(in))
	for _, it := range in {
		if it.HasVideo() {
			out = append(out, it)
		}
	}
	for _, it := range in {
		if !it.HasVideo() {
			out = append(out, it)
		}
	}
	return out
}
