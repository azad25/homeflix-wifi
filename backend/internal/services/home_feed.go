package services

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"time"
)

// The web Home page is built from one scored list (GET /api/home/feed).
// Every title the household can watch gets a score from 0 to 1 made of:
//
//	fresh    how new the release is (half of the points go every year)
//	added    how recently it arrived here (half of the points go every 2 weeks)
//	taste    how close it is to what this household watches and rates
//	quality  its rating
//	trend    TMDB trending this week, else TMDB popularity
//
// Titles released more than 10 years ago keep 60% of their score, more than
// 25 years ago 40%. Finished, started and "not for me" titles are left out of
// the hero and Recommended for you; New releases and Recently added list
// everything, newest first, because that is what their names say.
// See docs/HOME_FEED.md.
const (
	homeWFresh   = 0.30
	homeWAdded   = 0.20
	homeWTaste   = 0.25
	homeWQuality = 0.15
	homeWTrend   = 0.10

	homeFreshHalfLife = 365.0 // days
	homeAddedHalfLife = 14.0  // days
	homeNewDays       = 548   // "New releases": about the last 18 months
	homeAddedDays     = 45    // "Recently added"
	homeRatedYears    = 10    // "Top rated": released in the last 10 years
	homeHeroYears     = 3     // hero: released in the last 3 years (6 if too few)
	homeHeroSlides    = 9     // hero: before the Coming Soon slides
)

// HomeScore is a title's score and what it is made of (each part 0..1).
type HomeScore struct {
	Fresh   float64 `json:"fresh"`
	Added   float64 `json:"added"`
	Taste   float64 `json:"taste"`
	Quality float64 `json:"quality"`
	Trend   float64 `json:"trend"`
	Total   float64 `json:"total"`
}

// HomeItem is one title on the Home page.
type HomeItem struct {
	TasteItem
	Released string    `json:"released,omitempty"` // YYYY-MM-DD
	AddedAt  int64     `json:"added_at,omitempty"` // unix seconds
	Parts    HomeScore `json:"score_parts"`
}

// HomeRow is one row of the Home page.
type HomeRow struct {
	ID       string     `json:"id"`
	Title    string     `json:"title"`
	Subtitle string     `json:"subtitle,omitempty"`
	Style    string     `json:"style"` // landscape | spotlight | ranked
	Items    []HomeItem `json:"items"`
}

// HomeFeedResult is the whole Home page below the Coming Soon slides.
type HomeFeedResult struct {
	Personalized bool       `json:"personalized"`
	Hero         []HomeItem `json:"hero"`
	Rows         []HomeRow  `json:"rows"`
	ScoredAt     time.Time  `json:"scored_at"`
}

// HomeOptions tune one Home feed.
type HomeOptions struct {
	PerRow int // titles per row (default 20)
	// TMDB trending this week, keyed "movie:<tmdb id>" / "series:<tmdb id>".
	Trending map[string]bool
	// Adds another catalog's titles and plays (optional).
	extend func(*tasteIndex, []tasteSignal, time.Time) (*tasteIndex, []tasteSignal)
}

var youTubeKey = regexp.MustCompile(`(?:v=|youtu\.be/|embed/|shorts/)([A-Za-z0-9_-]{11})`)

// releasedAt is the release date, or the middle of the release year when
// only the year is known (never later than now).
func releasedAt(u *tasteUnit, now time.Time) time.Time {
	t := u.released
	if (t.IsZero() || t.Year() < 1900) && u.year > 1900 {
		t = time.Date(u.year, 7, 1, 0, 0, 0, 0, time.UTC)
		if t.After(now) {
			t = time.Date(u.year, 1, 1, 0, 0, 0, 0, time.UTC)
		}
	}
	if t.Year() < 1900 {
		return time.Time{}
	}
	return t
}

func halfLife(age time.Duration, days float64) float64 {
	d := age.Hours() / 24
	if d < 0 {
		d = 0
	}
	return math.Pow(0.5, d/days)
}

func ageYears(released, now time.Time) float64 {
	if released.IsZero() {
		return 99
	}
	return now.Sub(released).Hours() / 24 / 365.25
}

func hasArt(it TasteItem) bool {
	return it.BackdropPath != "" || it.TMDBBackdropURL != "" || it.PosterPath != "" || it.TMDBPosterURL != ""
}

// homeScore scores one title. sim is its taste match scaled to 0..1 (0 when
// there is no profile), pop its TMDB popularity scaled to 0..1.
func homeScore(u *tasteUnit, released time.Time, sim, pop float64, trending, personal bool, now time.Time) HomeScore {
	s := HomeScore{Taste: sim}
	if !released.IsZero() {
		s.Fresh = halfLife(now.Sub(released), homeFreshHalfLife)
	}
	if !u.createdAt.IsZero() {
		s.Added = halfLife(now.Sub(u.createdAt), homeAddedHalfLife)
	}
	s.Quality = 0.55 // unrated: about average
	if u.rating > 0 {
		s.Quality = math.Min(u.rating/10, 1)
	}
	s.Trend = 0.6 * pop
	if trending {
		s.Trend = 1
	}
	wf, wa, wt, wq, wr := homeWFresh, homeWAdded, homeWTaste, homeWQuality, homeWTrend
	if !personal { // nothing watched yet: the taste points go to the others
		wf, wa, wt, wq, wr = 0.40, 0.25, 0, 0.20, 0.15
	}
	total := wf*s.Fresh + wa*s.Added + wt*s.Taste + wq*s.Quality + wr*s.Trend
	switch age := ageYears(released, now); {
	case age > 25:
		total *= 0.4
	case age > 10:
		total *= 0.6
	}
	s.Total = math.Round(total*1000) / 1000
	return s
}

// homeReason says in a few words why a title is on the page.
func homeReason(u *tasteUnit, s HomeScore, trending bool, tasteReason string, personal bool) string {
	switch {
	case trending && s.Fresh >= 0.35:
		return "Trending now"
	case personal && tasteReason != "" && homeWTaste*s.Taste >= homeWFresh*s.Fresh && s.Taste >= 0.35:
		return tasteReason
	case s.Fresh >= 0.6 && u.kind == "series":
		return "New series"
	case s.Fresh >= 0.6:
		return "New release"
	case s.Added >= 0.5:
		return "Just added"
	case personal && tasteReason != "" && s.Taste >= 0.35:
		return tasteReason
	case u.rating >= 8:
		return "Highly rated"
	}
	return ""
}

type homeCand struct {
	u        *tasteUnit
	item     HomeItem
	released time.Time
	skip     bool // finished, started or "not for me"
	trailer  bool
}

// HomeFeed scores every title and builds the Home page's hero and rows.
func (s *TasteService) HomeFeed(userID string, opts HomeOptions) (*HomeFeedResult, error) {
	perRow := opts.PerRow
	if perRow <= 0 || perRow > 40 {
		perRow = 20
	}
	idx, err := s.index()
	if err != nil {
		return nil, err
	}
	now := time.Now()
	signals, err := s.loadSignals(idx, userID, now)
	if err != nil {
		return nil, err
	}
	if opts.extend != nil {
		idx, signals = opts.extend(idx, signals, now)
	}

	profile := map[string]float64{}
	skip := map[string]bool{}
	positives := 0
	watchedCollections := map[string]bool{}
	for _, sg := range signals {
		skip[sg.unit.key] = true // finished, started or rated "not for me"
		if sg.weight > 0 {
			positives++
			if sg.unit.collection != "" {
				watchedCollections[normToken(sg.unit.collection)] = true
			}
		}
		if sg.unit.norm == 0 {
			continue
		}
		for f, v := range sg.unit.vec {
			profile[f] += sg.weight * v / sg.unit.norm
		}
	}
	// A liked title that isn't finished stays recommendable.
	for _, sg := range signals {
		if sg.liked && sg.engagement < 0.45 {
			skip[sg.unit.key] = false
		}
	}
	personal := positives > 0
	pn := 0.0
	for _, v := range profile {
		pn += v * v
	}
	pn = math.Sqrt(pn)

	maxPop, maxSim := 1.0, 0.0
	sims := make([]float64, len(idx.units))
	for i, u := range idx.units {
		if u.popularity > maxPop {
			maxPop = u.popularity
		}
		if personal && u.norm > 0 {
			sims[i] = cosine(profile, pn, u.vec, u.norm)
			if u.collection != "" && watchedCollections[normToken(u.collection)] {
				sims[i] += 0.3 // the next part of a franchise they're into
			}
			if sims[i] > maxSim {
				maxSim = sims[i]
			}
		}
	}

	var cands []homeCand
	for i, u := range idx.units {
		if !hasArt(u.item) {
			continue
		}
		sim := 0.0
		if maxSim > 0 {
			sim = math.Min(sims[i]/maxSim, 1)
		}
		pop := 0.0
		if u.popularity > 0 {
			pop = math.Log1p(u.popularity) / math.Log1p(maxPop)
		}
		trending := u.item.TMDBID > 0 && opts.Trending[fmt.Sprintf("%s:%d", u.kind, u.item.TMDBID)]
		released := releasedAt(u, now)
		sc := homeScore(u, released, sim, pop, trending, personal, now)
		_, why := reasonFor(u, profile)
		it := HomeItem{TasteItem: u.item, Parts: sc}
		it.Score = sc.Total
		it.Reason = homeReason(u, sc, trending, why, personal)
		if !released.IsZero() {
			it.Released = released.Format("2006-01-02")
		}
		if !u.createdAt.IsZero() {
			it.AddedAt = u.createdAt.Unix()
		}
		cands = append(cands, homeCand{u: u, item: it, released: released, skip: skip[u.key],
			trailer: youTubeKey.MatchString(u.item.TMDBTrailerURL) && (u.item.BackdropPath != "" || u.item.TMDBBackdropURL != "")})
	}
	byScore := func(list []homeCand) {
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].item.Score != list[j].item.Score {
				return list[i].item.Score > list[j].item.Score
			}
			return list[i].u.key < list[j].u.key
		})
	}
	byScore(cands)

	res := &HomeFeedResult{Personalized: personal, Hero: []HomeItem{}, Rows: []HomeRow{}, ScoredAt: now}
	items := func(list []homeCand, n int) []HomeItem {
		out := make([]HomeItem, 0, min(n, len(list)))
		for _, c := range list {
			if len(out) >= n {
				break
			}
			out = append(out, c.item)
		}
		return out
	}
	addRow := func(id, title, subtitle, style string, list []homeCand) {
		if len(list) == 0 {
			return
		}
		res.Rows = append(res.Rows, HomeRow{ID: id, Title: title, Subtitle: subtitle, Style: style, Items: items(list, perRow)})
	}

	// Hero: about two films for every series, newest and best scored first.
	heroPick := func(years float64) []homeCand {
		var movies, shows []homeCand
		for _, c := range cands {
			if c.skip || !c.trailer || ageYears(c.released, now) > years {
				continue
			}
			if c.u.kind == "series" {
				shows = append(shows, c)
			} else {
				movies = append(movies, c)
			}
		}
		var out []homeCand
		for len(out) < homeHeroSlides && (len(movies) > 0 || len(shows) > 0) {
			takeShow := len(out)%3 == 2 && len(shows) > 0 || len(movies) == 0
			if takeShow {
				out, shows = append(out, shows[0]), shows[1:]
			} else {
				out, movies = append(out, movies[0]), movies[1:]
			}
		}
		return out
	}
	hero := heroPick(homeHeroYears)
	if len(hero) < 6 {
		hero = heroPick(2 * homeHeroYears)
	}
	inHero := map[string]bool{}
	for _, c := range hero {
		inHero[c.u.key] = true
		res.Hero = append(res.Hero, c.item)
	}

	// Recommended for you: the best scores, at most about 40% series.
	var rec []homeCand
	series := 0
	for _, c := range cands {
		if c.skip || inHero[c.u.key] {
			continue
		}
		if c.u.kind == "series" {
			if float64(series+1) > 0.4*float64(perRow) {
				continue
			}
			series++
		}
		rec = append(rec, c)
	}
	sub := "New and recent titles picked for you"
	if !personal {
		sub = "The newest and most popular titles here"
	}
	addRow("recommended", "Recommended for you", sub, "landscape", rec)

	// New releases: films out in about the last 18 months, newest first.
	var fresh []homeCand
	for _, c := range cands {
		if c.u.kind == "movie" && !c.released.IsZero() && now.Sub(c.released) <= homeNewDays*24*time.Hour {
			fresh = append(fresh, c)
		}
	}
	sort.SliceStable(fresh, func(i, j int) bool {
		a, b := fresh[i], fresh[j]
		if !a.released.Equal(b.released) {
			return a.released.After(b.released)
		}
		return a.u.createdAt.After(b.u.createdAt)
	})
	addRow("new-releases", "New releases", "", "spotlight", fresh)

	// Recently added: everything that arrived in the last 45 days, newest first.
	var added []homeCand
	for _, c := range cands {
		if !c.u.createdAt.IsZero() && now.Sub(c.u.createdAt) <= homeAddedDays*24*time.Hour {
			added = append(added, c)
		}
	}
	sort.SliceStable(added, func(i, j int) bool {
		a, b := added[i], added[j]
		if !a.u.createdAt.Equal(b.u.createdAt) {
			return a.u.createdAt.After(b.u.createdAt)
		}
		return a.released.After(b.released)
	})
	addRow("recently-added", "Recently added", "", "landscape", added)

	// Series for you: series only, by score.
	var shows []homeCand
	for _, c := range cands {
		if c.u.kind == "series" && !c.skip {
			shows = append(shows, c)
		}
	}
	addRow("series", "Series for you", "", "landscape", shows)

	// Top rated: rated 7 or more and released in the last 10 years.
	var rated []homeCand
	for _, c := range cands {
		if c.u.rating >= 7 && ageYears(c.released, now) <= homeRatedYears {
			rated = append(rated, c)
		}
	}
	sort.SliceStable(rated, func(i, j int) bool {
		if rated[i].u.rating != rated[j].u.rating {
			return rated[i].u.rating > rated[j].u.rating
		}
		return rated[i].released.After(rated[j].released)
	})
	if len(rated) > 10 {
		rated = rated[:10]
	}
	addRow("top-rated", "Top rated", "Released in the last 10 years", "ranked", rated)
	return res, nil
}
