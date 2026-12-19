package segments

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
	"gorm.io/gorm"
)

// Span is a stretch of the video in seconds.
type Span struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

// Result is what the players get.
type Result struct {
	Intro   *Span `json:"intro"`
	Recap   *Span `json:"recap"`
	Credits *Span `json:"credits"`
	// AfterCredits: something plays after the credits (a scene), so the
	// players offer Skip Credits instead of counting down to the next episode.
	AfterCredits bool   `json:"after_credits"`
	Source       string `json:"source,omitempty"`
}

// Empty reports a result with nothing to skip.
func (r Result) Empty() bool { return r.Intro == nil && r.Recap == nil && r.Credits == nil }

// Query names one episode.
type Query struct {
	Key      string  // cache key, e.g. "media:123" or "isp:1600000123"
	TMDB     int     // the show's TMDB id
	Season   int     // season number (1+; 0 = specials)
	Episode  int     // episode number
	Duration float64 // the file's length in seconds (0 = unknown)
	// Trusted: the TMDB id was confirmed for this file (library match or an
	// ISP title with a verified id). An automatic title match is only used
	// when TheIntroDB confirms the running time.
	Trusted bool
}

// MediaSegment caches one episode's answer.
type MediaSegment struct {
	Key       string    `gorm:"primaryKey;size:64"`
	Found     bool      `gorm:"index"`
	Source    string    `gorm:"size:16"`
	Data      string    `gorm:"type:text"`
	Duration  float64   // the running time the answer was checked against
	FetchedAt time.Time `gorm:"index"`
}

func (MediaSegment) TableName() string { return "media_segments" }

const (
	hitTTL  = 30 * 24 * time.Hour
	missTTL = 3 * 24 * time.Hour
)

// Where the databases live; tests point these at fakes.
var (
	TheIntroDBBase = "https://api.theintrodb.org/v4"
	IntroDBBase    = "https://api.introdb.app"
	TMDBBase       = "https://api.themoviedb.org/3"
)

var (
	db         *gorm.DB
	dbMu       sync.RWMutex
	flights    singleflight.Group
	client     = &http.Client{Timeout: 8 * time.Second}
	cooldownMu sync.Mutex
	cooldown   = map[string]time.Time{} // provider -> retry after
	keyProblem sync.Map                 // "theintrodb" -> message about the key
)

// Init gives the package its cache table.
func Init(g *gorm.DB) error {
	if g == nil {
		return errors.New("no database")
	}
	if err := g.AutoMigrate(&MediaSegment{}); err != nil {
		return err
	}
	dbMu.Lock()
	db = g
	dbMu.Unlock()
	return nil
}

func store() *gorm.DB {
	dbMu.RLock()
	defer dbMu.RUnlock()
	return db
}

func forgetMisses() {
	if g := store(); g != nil {
		g.Where("found = ?", false).Delete(&MediaSegment{})
	}
}

// KeyProblem is a note for Settings when TheIntroDB refused the saved key.
func KeyProblem() string {
	if v, ok := keyProblem.Load("theintrodb"); ok {
		return v.(string)
	}
	return ""
}

// Lookup returns the episode's intro, recap and credits, from the cache or
// the databases. ok is false when the feature is off or nothing is known.
func Lookup(ctx context.Context, q Query) (Result, bool) {
	s := Current()
	if Disabled() || !s.Enabled || q.TMDB <= 0 || q.Episode <= 0 || q.Season < 0 || q.Key == "" {
		return Result{}, false
	}
	if r, ok, fresh := cached(q); fresh {
		return r, ok
	}
	v, _, _ := flights.Do(q.Key, func() (any, error) {
		if r, ok, fresh := cached(q); fresh {
			return lookupAnswer{r, ok}, nil
		}
		r, found, final := fetch(ctx, q, s.APIKey)
		if final {
			save(q, r, found)
		}
		return lookupAnswer{r, found}, nil
	})
	a := v.(lookupAnswer)
	return a.r, a.ok
}

type lookupAnswer struct {
	r  Result
	ok bool
}

func cached(q Query) (Result, bool, bool) {
	g := store()
	if g == nil {
		return Result{}, false, false
	}
	var row MediaSegment
	if g.Where("key = ?", q.Key).Limit(1).Find(&row).Error != nil || row.Key == "" {
		return Result{}, false, false
	}
	ttl := missTTL
	if row.Found {
		ttl = hitTTL
	}
	if time.Since(row.FetchedAt) > ttl {
		return Result{}, false, false
	}
	// Checked against another running time (another file for this episode).
	if q.Duration > 0 && row.Duration > 0 && math.Abs(q.Duration-row.Duration) > 60 {
		return Result{}, false, false
	}
	if !row.Found {
		return Result{}, false, true
	}
	var r Result
	if json.Unmarshal([]byte(row.Data), &r) != nil {
		return Result{}, false, false
	}
	return r, !r.Empty(), true
}

func save(q Query, r Result, found bool) {
	g := store()
	if g == nil {
		return
	}
	data, _ := json.Marshal(r)
	row := MediaSegment{Key: q.Key, Found: found, Source: r.Source, Data: string(data), Duration: q.Duration, FetchedAt: time.Now()}
	g.Save(&row)
}

// fetch asks the databases. final is false when a database couldn't be
// reached, so the miss isn't remembered.
func fetch(ctx context.Context, q Query, key string) (Result, bool, bool) {
	ids, err := externalIDs(ctx, q.TMDB)
	if err != nil {
		return Result{}, false, false
	}
	final := true
	var r Result
	got, confirmed, err := theIntroDB(ctx, q, ids, key)
	if err != nil {
		final = false
	} else {
		r = got
	}
	if !q.Trusted && !confirmed {
		// An automatic title match: only trust times whose running time
		// TheIntroDB confirmed.
		r = Result{}
	} else if (r.Intro == nil || r.Credits == nil) && ids.IMDB != "" {
		more, err := introDB(ctx, q, ids.IMDB)
		if err != nil {
			final = false
		} else {
			r = merge(r, more)
		}
	}
	return r, !r.Empty(), final
}

func merge(a, b Result) Result {
	if a.Empty() {
		return b
	}
	if a.Intro == nil && b.Intro != nil {
		a.Intro = b.Intro
		a.Source += "+" + b.Source
	}
	if a.Recap == nil && b.Recap != nil {
		a.Recap = b.Recap
	}
	if a.Credits == nil && b.Credits != nil {
		a.Credits, a.AfterCredits = b.Credits, b.AfterCredits
		if !strings.Contains(a.Source, b.Source) {
			a.Source += "+" + b.Source
		}
	}
	return a
}

// ---- TMDB ids -------------------------------------------------------------

type ids struct {
	IMDB string `json:"imdb_id"`
	TVDB int    `json:"tvdb_id"`
}

var (
	idMu    sync.Mutex
	idCache = map[int]struct {
		ids
		at time.Time
	}{}
)

func externalIDs(ctx context.Context, tmdb int) (ids, error) {
	idMu.Lock()
	if v, ok := idCache[tmdb]; ok && time.Since(v.at) < 24*time.Hour {
		idMu.Unlock()
		return v.ids, nil
	}
	idMu.Unlock()
	token := strings.TrimSpace(os.Getenv("TMDB_API_KEY"))
	if token == "" {
		// TheIntroDB can still resolve a TMDB id itself.
		return ids{}, nil
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("%s/tv/%d/external_ids", TMDBBase, tmdb), nil)
	if len(token) == 32 && !strings.Contains(token, ".") {
		req.URL.RawQuery = "api_key=" + url.QueryEscape(token) // a v3 key
	} else {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return ids{}, err
	}
	defer resp.Body.Close()
	var out ids
	if resp.StatusCode == http.StatusNotFound {
		out = ids{}
	} else if resp.StatusCode != http.StatusOK {
		return ids{}, fmt.Errorf("tmdb external ids: %d", resp.StatusCode)
	} else if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&out); err != nil {
		return ids{}, err
	}
	if !strings.HasPrefix(out.IMDB, "tt") {
		out.IMDB = ""
	}
	idMu.Lock()
	if len(idCache) > 2000 {
		idCache = map[int]struct {
			ids
			at time.Time
		}{}
	}
	idCache[tmdb] = struct {
		ids
		at time.Time
	}{out, time.Now()}
	idMu.Unlock()
	return out, nil
}

// ---- TheIntroDB ------------------------------------------------------------

type rawSeg struct {
	Start      *float64 `json:"start_ms"`
	End        *float64 `json:"end_ms"`
	Confidence *float64 `json:"confidence"`
	Count      *int     `json:"submission_count"`
}

func waitingOn(provider string) bool {
	cooldownMu.Lock()
	defer cooldownMu.Unlock()
	return time.Now().Before(cooldown[provider])
}

func backOff(provider string, d time.Duration) {
	cooldownMu.Lock()
	cooldown[provider] = time.Now().Add(d)
	cooldownMu.Unlock()
}

// theIntroDB returns the times and whether TheIntroDB confirmed the running
// time (its group_duration_ms is within reach of ours).
func theIntroDB(ctx context.Context, q Query, id ids, key string) (Result, bool, error) {
	if waitingOn("theintrodb") {
		return Result{}, false, errors.New("theintrodb cooling down")
	}
	v := url.Values{}
	// Our season and episode numbers follow TMDB. TheIntroDB v4 uses the
	// order of the ID sent, so tvdb_id would select TVDB's episode order,
	// which differs for some shows.
	switch {
	case q.TMDB > 0:
		v.Set("tmdb_id", strconv.Itoa(q.TMDB))
	case id.IMDB != "":
		v.Set("imdb_id", id.IMDB)
	case id.TVDB > 0:
		v.Set("tvdb_id", strconv.Itoa(id.TVDB))
	default:
		return Result{}, false, nil
	}
	v.Set("season", strconv.Itoa(q.Season))
	v.Set("episode", strconv.Itoa(q.Episode))
	if q.Duration >= 300 {
		v.Set("duration_ms", strconv.Itoa(int(q.Duration*1000)))
	}
	v.Set("details", "true")
	body, status, err := get(ctx, TheIntroDBBase+"/media?"+v.Encode(), key)
	if err != nil {
		backOff("theintrodb", 2*time.Minute)
		return Result{}, false, err
	}
	switch {
	case status == http.StatusNotFound:
		return Result{}, false, nil
	case (status == http.StatusUnauthorized || status == http.StatusForbidden) && key != "":
		keyProblem.Store("theintrodb", "TheIntroDB didn't accept the saved key, so lookups go without it.")
		log.Printf("segments: TheIntroDB refused the API key (status %d); asking without it", status)
		return theIntroDB(ctx, q, id, "")
	case status == http.StatusTooManyRequests:
		backOff("theintrodb", 5*time.Minute)
		return Result{}, false, errors.New("theintrodb rate limited")
	case status != http.StatusOK:
		backOff("theintrodb", 2*time.Minute)
		return Result{}, false, fmt.Errorf("theintrodb: %d", status)
	}
	if key != "" {
		keyProblem.Delete("theintrodb")
	}
	var raw struct {
		GroupDuration *float64 `json:"group_duration_ms"`
		Intro         []rawSeg `json:"intro"`
		Recap         []rawSeg `json:"recap"`
		Credits       []rawSeg `json:"credits"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return Result{}, false, nil
	}
	confirmed := false
	if raw.GroupDuration != nil && *raw.GroupDuration > 0 && q.Duration > 0 {
		theirs := *raw.GroupDuration / 1000
		if !sameCut(theirs, q.Duration) {
			return Result{}, false, nil // times for another cut of the episode
		}
		confirmed = true
	}
	r := build(raw.Intro, raw.Recap, raw.Credits, q.Duration, 0.5)
	r.Source = "theintrodb"
	if r.Empty() {
		r.Source = ""
	}
	return r, confirmed, nil
}

func sameCut(a, b float64) bool {
	return math.Abs(a-b) <= math.Max(90, 0.05*b)
}

// ---- IntroDB ---------------------------------------------------------------

func introDB(ctx context.Context, q Query, imdb string) (Result, error) {
	if waitingOn("introdb") {
		return Result{}, errors.New("introdb cooling down")
	}
	v := url.Values{}
	v.Set("imdb_id", imdb)
	v.Set("season", strconv.Itoa(q.Season))
	v.Set("episode", strconv.Itoa(q.Episode))
	if q.Season < 1 {
		return Result{}, nil // IntroDB has no specials
	}
	body, status, err := get(ctx, IntroDBBase+"/segments?"+v.Encode(), "")
	if err != nil {
		backOff("introdb", 2*time.Minute)
		return Result{}, err
	}
	switch {
	case status == http.StatusNotFound || status == http.StatusBadRequest:
		return Result{}, nil
	case status == http.StatusTooManyRequests:
		backOff("introdb", 5*time.Minute)
		return Result{}, errors.New("introdb rate limited")
	case status != http.StatusOK:
		backOff("introdb", 2*time.Minute)
		return Result{}, fmt.Errorf("introdb: %d", status)
	}
	var raw struct {
		Intro *rawSeg `json:"intro"`
		Recap *rawSeg `json:"recap"`
		Outro *rawSeg `json:"outro"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return Result{}, nil
	}
	list := func(s *rawSeg) []rawSeg {
		if s == nil {
			return nil
		}
		return []rawSeg{*s}
	}
	r := build(list(raw.Intro), list(raw.Recap), list(raw.Outro), q.Duration, 0.6)
	r.Source = "introdb"
	if r.Empty() {
		r.Source = ""
	}
	return r, nil
}

func get(ctx context.Context, u, key string) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "HomeFlix")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return body, resp.StatusCode, err
}

// ---- checks ----------------------------------------------------------------

func confident(s rawSeg, min float64) bool {
	if s.Confidence == nil {
		return true
	}
	c := *s.Confidence
	if c > 1 {
		c /= 100 // a percentage
	}
	return c >= min
}

// build keeps only times that make sense for a file of dur seconds: an intro
// or recap of 5 s to 5 min in the first half, end credits in the last
// quarter. Low-confidence entries are dropped.
func build(intro, recap, credits []rawSeg, dur, min float64) Result {
	var r Result
	opening := func(list []rawSeg, maxLen float64) *Span {
		for _, s := range list {
			if !confident(s, min) || s.End == nil {
				continue
			}
			start := 0.0
			if s.Start != nil {
				start = *s.Start / 1000
			}
			end := *s.End / 1000
			if end-start < 5 || end-start > maxLen || start < 0 {
				continue
			}
			if dur > 0 && (end > dur*0.5 || end >= dur) {
				continue
			}
			if dur <= 0 && end > 900 {
				continue
			}
			return &Span{Start: round(start), End: round(end)}
		}
		return nil
	}
	r.Intro = opening(intro, 300)
	r.Recap = opening(recap, 300)
	if r.Recap != nil && r.Intro != nil && overlaps(*r.Recap, *r.Intro) {
		r.Recap = nil
	}
	if dur > 0 {
		for i := len(credits) - 1; i >= 0; i-- {
			s := credits[i]
			if !confident(s, min) || s.Start == nil {
				continue
			}
			start := *s.Start / 1000
			end := dur
			if s.End != nil && *s.End/1000 < dur {
				end = *s.End / 1000
			}
			if start < dur*0.75 || start >= dur-3 || end-start < 3 {
				continue
			}
			r.Credits = &Span{Start: round(start), End: round(end)}
			r.AfterCredits = dur-end > 20
			break
		}
	}
	return r
}

func overlaps(a, b Span) bool { return a.Start < b.End && b.Start < a.End }

func round(v float64) float64 { return math.Round(v*10) / 10 }
