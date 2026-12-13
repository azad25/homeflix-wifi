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
		t := TasteItem{TrailerMatch: e.TrailerMatch, ID: e.ID, Title: e.Title, Type: e.Type, Year: e.Year, Rating: e.Rating, GenreNames: e.Genres, TMDBID: e.TMDB, ExternalHref: e.Href, PosterPath: e.Poster, BackdropPath: e.Backdrop}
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
