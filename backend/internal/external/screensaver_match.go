package external

import (
	"context"
	"strconv"
	"strings"
)

// The screen saver shows each ISP title's name (or its TMDB title logo), its
// poster and its backdrop together, so all of them have to describe the same
// film or series. The automatic TMDB match (auto_key) is found by searching
// TMDB for the ISP's title, and it is sometimes another film with a similar
// name. The library pages live with that (the row's own title stays on top),
// but on the screen saver it put another film's backdrop and title logo next
// to this one's name and poster.
//
// screensaverRows keeps an automatic match only when it agrees with the row:
// the same TMDB id when the ISP gave one, else the same title and (for films)
// a year within one. A match that disagrees is left out, and the slide uses
// the ISP's own title and artwork instead. tmdbPoster is the TMDB poster of
// the match the slide uses (manual details first, then a trusted automatic
// match), "" when there is none.
func (s *service) screensaverRows(rows []Item, series bool) (out []Item, tmdbPoster []string) {
	out = append([]Item(nil), rows...)
	tmdbPoster = make([]string, len(rows))
	keys := map[uint][]string{}
	for _, i := range rows {
		keys[i.SourceID] = append(keys[i.SourceID], identity(i))
		if i.AutoKey != "" {
			keys[i.SourceID] = append(keys[i.SourceID], i.AutoKey)
		}
	}
	meta := map[uint]map[string]Metadata{}
	for id, k := range keys {
		meta[id] = map[string]Metadata{}
		for len(k) > 0 {
			n := min(len(k), 400)
			var found []Metadata
			if s.db.Where("source_id=? AND identity IN ?", id, k[:n]).Find(&found).Error == nil {
				for _, m := range found {
					meta[id][m.Identity] = m
				}
			}
			k = k[n:]
		}
	}
	for n, i := range out {
		manual, hasManual := meta[i.SourceID][identity(i)]
		auto, hasAuto := meta[i.SourceID][i.AutoKey]
		if i.AutoKey != "" && (!hasAuto || !matchAgrees(i, auto, series)) {
			out[n].AutoKey = ""
			hasAuto = false
		}
		switch {
		case hasManual && artwork(manual.Poster) != "":
			tmdbPoster[n] = artwork(manual.Poster)
		case !hasManual && hasAuto:
			tmdbPoster[n] = artwork(auto.Poster)
		}
	}
	return out, tmdbPoster
}

// matchAgrees reports whether an automatic TMDB match m describes row i.
func matchAgrees(i Item, m Metadata, series bool) bool {
	id := m.MatchID
	if id <= 0 {
		id, _ = autoMatch(m.Identity)
	}
	if id <= 0 {
		return false
	}
	if i.TMDB > 0 {
		return id == i.TMDB
	}
	if !sameName(i.Title, m.Name, i.Year) {
		return false
	}
	if !series && i.Year > 0 && len(m.Date) >= 4 {
		if y, err := strconv.Atoi(m.Date[:4]); err == nil && y > 0 && (y-i.Year > 1 || i.Year-y > 1) {
			return false
		}
	}
	return true
}

// sameName compares two titles ignoring case, punctuation, spacing, a
// leading "the" and a trailing year ("Spiderman No Way Home 2021" and
// "Spider-Man: No Way Home" are the same).
func sameName(a, b string, year int) bool {
	fold := func(s string) string {
		words := strings.Fields(NormalTitle(s))
		if len(words) > 1 && words[0] == "the" {
			words = words[1:]
		}
		if n := len(words); n > 1 && year > 0 && words[n-1] == strconv.Itoa(year) {
			words = words[:n-1]
		}
		return strings.Join(words, "")
	}
	fa, fb := fold(a), fold(b)
	return fa != "" && fa == fb
}

// PlayedTitle is a title the household has played (or started), which the
// screen saver leaves out wherever it comes from.
type PlayedTitle struct {
	Type  string // movie | series
	Title string
	Year  int
	TMDB  int // the ISP's own TMDB id, 0 when it gave none
	// Genres (as the source or its TMDB match names them), for the screen
	// saver's "for you" picks.
	Genres []string
}

type playedGroup struct {
	source uint
	g      string
}

// playedGroups lists the ISP title groups with any playback: played, or a
// position saved (continue watching). For a series, any episode counts.
func (b tvBridge) playedGroups(ctx context.Context, series bool) (map[playedGroup]bool, []PlayedTitle) {
	var rows []struct {
		SourceID uint
		G        string
		Title    string
		Year     int
		TMDB     int
		Genres   string
	}
	if b.chartBase(ctx, series).Joins("JOIN external_activity a ON a.item_id=t.id AND a.source_id=t.source_id").
		Where("coalesce(a.played,0)>0 OR coalesce(a.position,0)>0").
		Select("t.source_id AS source_id,"+titleGroup+" AS g,t.title AS title,coalesce(t.year,0) AS year,coalesce(t.tmdb,0) AS tmdb,coalesce(nullif(d.genres,''),t.genres,'') AS genres").
		Scan(&rows).Error != nil {
		return nil, nil
	}
	kind := "movie"
	if series {
		kind = "series"
	}
	groups := map[playedGroup]bool{}
	var titles []PlayedTitle
	for _, r := range rows {
		k := playedGroup{r.SourceID, r.G}
		if groups[k] {
			continue
		}
		groups[k] = true
		p := PlayedTitle{Type: kind, Title: r.Title, Year: r.Year, TMDB: r.TMDB}
		if r.Genres != "" {
			p.Genres = names(r.Genres)
		}
		titles = append(titles, p)
	}
	return groups, titles
}

// unplayed drops the anchors of played title groups.
func unplayed(anchors []chartAnchor, played map[playedGroup]bool) []chartAnchor {
	if len(played) == 0 {
		return anchors
	}
	out := anchors[:0:0]
	for _, a := range anchors {
		if !played[playedGroup{a.SourceID, a.G}] {
			out = append(out, a)
		}
	}
	return out
}

// trustMatches drops each automatic TMDB match that describes another title
// (see matchAgrees), so the row keeps its own name, art and trailer. The
// Home page lists use it: they show a title's backdrop, logo and trailer
// together, like the screen saver.
func (s *service) trustMatches(rows []Item) []Item {
	out := append([]Item(nil), rows...)
	keys := map[uint][]string{}
	for _, i := range rows {
		if i.AutoKey != "" {
			keys[i.SourceID] = append(keys[i.SourceID], i.AutoKey)
		}
	}
	auto := map[uint]map[string]Metadata{}
	for id, k := range keys {
		auto[id] = map[string]Metadata{}
		for len(k) > 0 {
			n := min(len(k), 400)
			var found []Metadata
			if s.db.Where("source_id=? AND identity IN ?", id, k[:n]).Find(&found).Error == nil {
				for _, m := range found {
					auto[id][m.Identity] = m
				}
			}
			k = k[n:]
		}
	}
	for n, i := range out {
		if i.AutoKey == "" {
			continue
		}
		if m, ok := auto[i.SourceID][i.AutoKey]; !ok || !matchAgrees(i, m, i.Season != nil) {
			out[n].AutoKey = ""
		}
	}
	return out
}
