package external

import (
	"context"
	"strconv"
	"strings"
	"unicode"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// TMDBMatch is an ISP title that is the same title as a TMDB movie or series.
type TMDBMatch struct {
	// Href opens it in the web app: /movie/<id> or /tv-series/<id> when
	// virtual IDs are on, else the ISP page /isp/<source>/<item>.
	Href string `json:"href"`
	// ID is the movie or series ID the apps' lists carry for it (a virtual
	// ISP ID, or the local movie the source prefers); 0 when only the ISP
	// page can open it.
	ID       uint   `json:"id,omitempty"`
	Type     string `json:"type"` // movie | series
	SourceID uint   `json:"source_id"`
	ItemID   uint   `json:"item_id"`
	Title    string `json:"title"`
	Provider string `json:"provider,omitempty"`
	// tmdb: matched by TMDB id; title: by title, year and type.
	By string `json:"matched_by"`
}

// MatchTMDB finds the ISP title for a TMDB movie or series (series: TMDB
// "tv"), first by TMDB id, then by title + year. tv narrows it to sources
// shown on Android TV. Set by RegisterTV; nil when ISP storage is off.
var MatchTMDB func(ctx context.Context, series bool, tmdb int, title string, year int, tv bool) *TMDBMatch

// MatchTMDBIDs is MatchTMDB for many TMDB ids at once, by id only (lists).
var MatchTMDBIDs func(ctx context.Context, series bool, ids []int, tv bool) map[int]*TMDBMatch

// IsTVClient reports whether the request comes from the Android TV app.
func IsTVClient(c *gin.Context) bool { return tvClient(c) }

// NormalTitle folds a title for matching: lower case, letters and digits
// only (anything else separates words), "&" read as "and", single spaces. "Spider-Man: No Way Home" and
// "spider man no way home" are the same; nothing else is dropped, so
// "The Office" and "Office" stay different.
func NormalTitle(s string) string {
	var b strings.Builder
	space := false
	for _, r := range strings.ToLower(strings.ReplaceAll(s, "&", " and ")) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = false
			b.WriteRune(r)
		} else {
			space = true
		}
	}
	return b.String()
}

// longestWord is the SQL prefilter for a title match.
func longestWord(normal string) string {
	best := ""
	for _, w := range strings.Fields(normal) {
		if len([]rune(w)) > len([]rune(best)) {
			best = w
		}
	}
	return best
}

const matchLimit = 200

func (s *service) matchBase(ctx context.Context, series bool, tv bool) *gorm.DB {
	scope := activeSources
	if tv {
		scope += " AND s.tv"
	}
	db := s.db.WithContext(ctx).Table("external_titles t").
		Joins("JOIN external_sources s ON t.source_id=s.id AND "+scope).
		Joins(autoJoin).
		// Details loaded by hand for one title carry its TMDB match too.
		Joins("LEFT JOIN external_metadata m ON m.source_id=t.source_id AND m.identity='item:'||t.id AND s.preference!='isp_only'").
		Where("t.id<=?", tvMaxItem)
	if series {
		return db.Where("t.season IS NOT NULL")
	}
	return db.Where("t.season IS NULL")
}

// matchTMDB: see MatchTMDB.
func (s *service) matchTMDB(ctx context.Context, series bool, tmdb int, title string, year int, tv bool) *TMDBMatch {
	if tmdb > 0 {
		var rows []Item
		if s.matchBase(ctx, series, tv).Select("t.*").
			Where("t.tmdb=? OR coalesce(d.match_id,0)=? OR coalesce(m.match_id,0)=?", tmdb, tmdb, tmdb).
			Order("t.source_id, t.id").Limit(matchLimit).Find(&rows).Error == nil {
			if m := s.pickMatch(rows, series, func(v viewerItem, i Item) bool { return v.TMDB == tmdb || i.TMDB == tmdb }); m != nil {
				m.By = "tmdb"
				return m
			}
		}
	}
	want := NormalTitle(title)
	word := longestWord(want)
	if want == "" || word == "" || year <= 0 {
		return nil
	}
	var rows []Item
	if s.matchBase(ctx, series, tv).Select("t.*").
		Where("t.year=?", year).
		Where("instr(lower(t.title),?)>0 OR instr(lower(coalesce(d.name,'')),?)>0", word, word).
		Order("t.source_id, t.id").Limit(matchLimit).Find(&rows).Error != nil {
		return nil
	}
	m := s.pickMatch(rows, series, func(v viewerItem, i Item) bool {
		// A title matched to another TMDB entry is a different title.
		if tmdb > 0 && (v.TMDB > 0 && v.TMDB != tmdb || i.TMDB > 0 && i.TMDB != tmdb) {
			return false
		}
		return v.Year == year && (NormalTitle(v.Title) == want || NormalTitle(i.Title) == want)
	})
	if m != nil {
		m.By = "title"
	}
	return m
}

// pickMatch presents rows and keeps the first one that ok accepts, with its
// link (best version of a movie, or its series).
func (s *service) pickMatch(rows []Item, series bool, ok func(viewerItem, Item) bool) *TMDBMatch {
	if len(rows) == 0 {
		return nil
	}
	views, err := s.presentItems(rows)
	if err != nil || len(views) != len(rows) {
		return nil
	}
	for i, v := range views {
		if !ok(v, rows[i]) {
			continue
		}
		one := []viewerItem{v}
		s.link(rows[i:i+1], one)
		m := &TMDBMatch{Href: one[0].Href, Type: "movie", SourceID: v.SourceID, ItemID: v.ID, Title: v.Title, Provider: v.Provider}
		if series {
			m.Type = "series"
		}
		m.ID = hrefID(m.Href)
		return m
	}
	return nil
}

// hrefID is the movie or series ID in /movie/<id> or /tv-series/<id>.
func hrefID(href string) uint {
	for _, p := range []string{"/movie/", "/tv-series/"} {
		if rest, ok := strings.CutPrefix(href, p); ok {
			if n, err := strconv.ParseUint(rest, 10, 32); err == nil {
				return uint(n)
			}
		}
	}
	return 0
}

// matchTMDBIDs: see MatchTMDBIDs.
func (s *service) matchTMDBIDs(ctx context.Context, series bool, ids []int, tv bool) map[int]*TMDBMatch {
	out := map[int]*TMDBMatch{}
	want := map[int]bool{}
	var list []int
	for _, id := range ids {
		if id > 0 && !want[id] {
			want[id] = true
			list = append(list, id)
		}
	}
	if len(list) == 0 {
		return out
	}
	var rows []Item
	if s.matchBase(ctx, series, tv).Select("t.*").
		Where("t.tmdb IN ? OR coalesce(d.match_id,0) IN ? OR coalesce(m.match_id,0) IN ?", list, list, list).
		Order("t.source_id, t.id").Limit(matchLimit*4).Find(&rows).Error != nil || len(rows) == 0 {
		return out
	}
	views, err := s.presentItems(rows)
	if err != nil || len(views) != len(rows) {
		return out
	}
	for i, v := range views {
		id := v.TMDB
		if !want[id] {
			id = rows[i].TMDB
		}
		if !want[id] || out[id] != nil {
			continue
		}
		if m := s.pickMatch(rows[i:i+1], series, func(viewerItem, Item) bool { return true }); m != nil {
			m.By = "tmdb"
			out[id] = m
		}
	}
	return out
}
