package services

import (
	"fmt"
	"sort"
	"time"

	"homeflix-backend/internal/external"
	"homeflix-backend/internal/models"
)

// Never append to the local taste cache. Its IDs are also used by the
// local-only charts, ratings and background recommendation jobs.
func withExternal(base *tasteIndex, signals []tasteSignal, extras []external.Suggestion, now time.Time) (*tasteIndex, []tasteSignal) {
	idx := &tasteIndex{byKey: map[string]*tasteUnit{}, built: now}
	byID := map[string]*tasteUnit{}
	byName := map[string]*tasteUnit{}
	keys := func(t TasteItem) (string, string) {
		var id, name string
		if t.TMDBID > 0 {
			id = fmt.Sprintf("%s:%d", t.Type, t.TMDBID)
		}
		if t.Year > 0 {
			name = fmt.Sprintf("%s:%s:%d", t.Type, normToken(t.Title), t.Year)
		}
		return id, name
	}
	remember := func(u *tasteUnit) {
		idx.byKey[u.key] = u
		id, name := keys(u.item)
		if id != "" {
			byID[id] = u
		}
		if name != "" && byName[name] == nil {
			byName[name] = u
		}
	}
	for _, src := range base.units {
		copy := *src
		idx.units = append(idx.units, &copy)
		remember(&copy)
	}
	for i := range signals {
		signals[i].unit = idx.byKey[signals[i].unit.key]
	}
	weighted := append([]*tasteUnit(nil), idx.units...)
	recent := map[string]tasteSignal{}
	for _, e := range extras {
		t := TasteItem{TrailerMatch: e.TrailerMatch, ID: e.ID, Title: e.Title, Type: e.Type, Year: e.Year, Rating: e.Rating, GenreNames: e.Genres, TMDBID: e.TMDB, ExternalHref: e.Href, PosterPath: e.Poster, BackdropPath: e.Backdrop, LogoPath: e.Logo}
		if e.Trailer != "" {
			t.TMDBTrailerURL = "https://www.youtube.com/watch?v=" + e.Trailer
		}
		id, name := keys(t)
		u := byID[id]
		if n := byName[name]; u == nil && n != nil && (e.TMDB == 0 || n.item.TMDBID == 0) {
			u = n
		}
		if u == nil {
			u = &tasteUnit{key: fmt.Sprintf("isp:%d", e.ID), kind: e.Type, id: e.ID, title: e.Title, year: e.Year, rating: e.Rating, createdAt: time.Unix(e.Added, 0), item: t, raw: map[string]float64{}, labels: map[string]string{}}
			if len(e.Date) >= 10 {
				u.released, _ = time.Parse("2006-01-02", e.Date[:10])
			}
			mediaFeatures(u.raw, u.labels, &models.Media{Year: e.Year, Language: e.Language, GenreNames: e.Genres, Stars: e.Actors, Director: e.Directors}, 1)
			remember(u)
			weighted = append(weighted, u)
			if !e.HistoryOnly {
				idx.units = append(idx.units, u)
			}
		}
		if e.Played <= 0 || e.Duration <= 0 {
			continue
		}
		watched := time.UnixMilli(e.Played)
		engagement := engagementWeight(100*float64(e.Position)/float64(e.Duration), e.Position == 0, watched, now)
		if prev, ok := recent[u.key]; !ok || watched.After(prev.lastWatched) {
			recent[u.key] = tasteSignal{unit: u, engagement: engagement, weight: engagement * recencyDecay(watched, now), lastWatched: watched}
		}
	}
	weightFeatures(weighted)
	for _, sg := range recent {
		signals = append(signals, sg)
	}
	sort.SliceStable(signals, func(i, j int) bool { return signals[i].lastWatched.After(signals[j].lastWatched) })
	return idx, signals
}

// externalPlay is one watched ISP item, mapped to its chart unit.
type externalPlay struct {
	unit     *tasteUnit
	progress float64
	played   time.Time
}

// chartExternal adds ISP titles to a copy of the local index for the Top 10.
// A title that is also in the local library (same TMDB id, or same name and
// year when one side has no TMDB id) stays the local unit and takes the ISP
// plays. Units the local library doesn't have get the median local
// popularity, as the ISP feed has none, so neither library is favoured.
func chartExternal(base *tasteIndex, extra []external.ChartTitle) (*tasteIndex, []externalPlay) {
	idx := &tasteIndex{byKey: map[string]*tasteUnit{}, built: base.built}
	byID := map[string]*tasteUnit{}
	byName := map[string]*tasteUnit{}
	keys := func(kind string, tmdb int, title string, year int) (string, string) {
		var id, name string
		if tmdb > 0 {
			id = fmt.Sprintf("%s:%d", kind, tmdb)
		}
		if year > 0 {
			name = fmt.Sprintf("%s:%s:%d", kind, normToken(title), year)
		}
		return id, name
	}
	remember := func(u *tasteUnit) {
		idx.units = append(idx.units, u)
		idx.byKey[u.key] = u
		id, name := keys(u.kind, u.item.TMDBID, u.title, u.year)
		if id != "" && byID[id] == nil {
			byID[id] = u
		}
		if name != "" && byName[name] == nil {
			byName[name] = u
		}
	}
	var pops []float64
	for _, src := range base.units {
		copy := *src
		remember(&copy)
		if copy.popularity > 0 {
			pops = append(pops, copy.popularity)
		}
	}
	median := 0.0
	if len(pops) > 0 {
		sort.Float64s(pops)
		median = pops[len(pops)/2]
	}
	var plays []externalPlay
	for _, e := range extra {
		if e.Type != "movie" && e.Type != "series" {
			continue
		}
		var u *tasteUnit
		if e.Local {
			u = idx.byKey[fmt.Sprintf("m:%d", e.ID)]
		} else {
			id, name := keys(e.Type, e.TMDB, e.Title, e.Year)
			u = byID[id]
			if n := byName[name]; u == nil && n != nil && (e.TMDB == 0 || n.item.TMDBID == 0) {
				u = n
			}
			if u == nil {
				key := fmt.Sprintf("isp:%d", e.ID)
				if u = idx.byKey[key]; u == nil {
					page := "/movie/"
					if e.Type == "series" {
						page = "/tv-series/"
					}
					item := TasteItem{ID: e.ID, Title: e.Title, Type: e.Type, Year: e.Year, Rating: e.Rating, TMDBID: e.TMDB, ExternalHref: page + fmt.Sprint(e.ID), PosterPath: e.Poster, BackdropPath: e.Backdrop}
					u = &tasteUnit{key: key, kind: e.Type, id: e.ID, title: e.Title, year: e.Year, rating: e.Rating, popularity: median, createdAt: time.Unix(e.Added, 0), item: item}
					remember(u)
				}
			}
		}
		if u == nil {
			continue
		}
		for _, p := range e.Plays {
			if p.Played <= 0 {
				continue
			}
			progress := 0.0
			if p.Duration > 0 {
				progress = 100 * float64(p.Position) / float64(p.Duration)
			}
			plays = append(plays, externalPlay{unit: u, progress: progress, played: time.UnixMilli(p.Played)})
		}
	}
	return idx, plays
}

// WithExternal adds ISP titles and plays to a Home feed.
func (o *HomeOptions) WithExternal(extras []external.Suggestion) {
	if len(extras) == 0 {
		return
	}
	o.extend = func(idx *tasteIndex, signals []tasteSignal, now time.Time) (*tasteIndex, []tasteSignal) {
		return withExternal(idx, signals, extras, now)
	}
}
