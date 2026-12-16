// Package screensaver builds the TV app's idle screen saver feed: trailers of
// upcoming titles mixed with clips of movies recently added to the library,
// each with the art the screen saver draws (backdrop, poster, title logo).
package screensaver

import (
	"math/rand"
	"strings"
)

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
	// Set on titles from the ISP catalog. Trending: picked because it is
	// being watched or rated highly, not because it is new. Both are kind
	// "new" so apps that only know new | coming_soon show them as before.
	ISP      bool `json:"isp,omitempty"`
	Trending bool `json:"trending,omitempty"`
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
	return Interleave(limit, arrivals, upcoming)
}

// Interleave takes one slide from each list in turn, in the order given,
// with slides that have a video before still-only ones in each list, and
// keeps at most [limit] slides. A key already shown is skipped, and
// slides with no art at all are dropped. Empty lists are skipped.
func Interleave(limit int, lists ...[]Item) []Item {
	if limit <= 0 {
		return []Item{}
	}
	ordered := make([][]Item, len(lists))
	longest := 0
	for i, l := range lists {
		ordered[i] = videoFirst(usable(l))
		longest = max(longest, len(ordered[i]))
	}
	out := make([]Item, 0, limit)
	seen := map[string]bool{}
	for i := 0; i < longest && len(out) < limit; i++ {
		for _, l := range ordered {
			if i < len(l) && len(out) < limit && !seen[l[i].Key] {
				seen[l[i].Key] = true
				out = append(out, l[i])
			}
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

// Spread mixes lists for a long run: each list is shuffled with rng (nil
// keeps its order), then slides are taken from the lists in proportion to
// their sizes, so every list keeps turning up from the first slide to the
// last instead of the short ones running out early. A key already taken is
// skipped, slides with no art at all are dropped, and at most [limit] slides
// are kept, which samples every list evenly when there are more.
func Spread(limit int, rng *rand.Rand, lists ...[]Item) []Item {
	if limit <= 0 {
		return []Item{}
	}
	pools := make([][]Item, 0, len(lists))
	for _, l := range lists {
		l = usable(l)
		if rng != nil {
			rng.Shuffle(len(l), func(i, j int) { l[i], l[j] = l[j], l[i] })
		}
		if len(l) > 0 {
			pools = append(pools, l)
		}
	}
	taken := make([]int, len(pools))
	out := make([]Item, 0, min(limit, 512))
	seen := map[string]bool{}
	for len(out) < limit {
		// The list furthest behind its share goes next.
		next, best := -1, 0.0
		for i, l := range pools {
			if taken[i] >= len(l) {
				continue
			}
			share := (float64(taken[i]) + 0.5) / float64(len(l))
			if next < 0 || share < best {
				next, best = i, share
			}
		}
		if next < 0 {
			break
		}
		it := pools[next][taken[next]]
		taken[next]++
		if !seen[it.Key] {
			seen[it.Key] = true
			out = append(out, it)
		}
	}
	return out
}
