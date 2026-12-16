package handlers

import (
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"homeflix-backend/internal/external"
	"homeflix-backend/internal/models"
)

// LibraryMatch is the local HomeFlix movie or series that is the same title
// as a TMDB entry.
type LibraryMatch struct {
	ID    uint   `json:"id"`
	Type  string `json:"type"` // movie | series
	Href  string `json:"href"` // /movie/<id> or /tv-series/<id>
	Title string `json:"title"`
	// tmdb: matched by TMDB id; title: by title, year and type.
	By string `json:"matched_by"`
}

// TMDBMatches says where else a TMDB title can be opened. Apps open the
// library copy first, then the ISP one, and stay on the TMDB page otherwise.
type TMDBMatches struct {
	Local *LibraryMatch       `json:"local"`
	ISP   *external.TMDBMatch `json:"isp"`
}

// tmdbMatches looks a TMDB title up in the library and the ISP catalog: by
// TMDB id first, then by title + year within the same type.
func tmdbMatches(c *gin.Context, db *gorm.DB, series bool, tmdb int, titles []string, year int) TMDBMatches {
	var out TMDBMatches
	if db != nil {
		out.Local = matchLibrary(db.WithContext(c.Request.Context()), series, tmdb, titles, year)
	}
	if external.MatchTMDB != nil {
		title := ""
		if len(titles) > 0 {
			title = titles[0]
		}
		out.ISP = external.MatchTMDB(c.Request.Context(), series, tmdb, title, year, external.IsTVClient(c))
		if out.ISP == nil && len(titles) > 1 && titles[1] != title {
			// The original-language title, for catalogs that list it that way.
			out.ISP = external.MatchTMDB(c.Request.Context(), series, tmdb, titles[1], year, external.IsTVClient(c))
		}
	}
	return out
}

func matchLibrary(db *gorm.DB, series bool, tmdb int, titles []string, year int) *LibraryMatch {
	if series {
		if tmdb > 0 {
			var s models.Series
			if db.Select("id", "title", "tmdb_id").Where("tmdb_id = ?", tmdb).Order("id").Limit(1).Find(&s).Error == nil && s.ID != 0 {
				return &LibraryMatch{ID: s.ID, Type: "series", Href: "/tv-series/" + strconv.FormatUint(uint64(s.ID), 10), Title: s.Title, By: "tmdb"}
			}
		}
		var rows []models.Series
		if !titleQuery(db, titles, year, &rows, "title") {
			return nil
		}
		for _, s := range rows {
			if (tmdb == 0 || s.TMDBID == 0 || s.TMDBID == tmdb) && sameTitle(titles, s.Title) {
				return &LibraryMatch{ID: s.ID, Type: "series", Href: "/tv-series/" + strconv.FormatUint(uint64(s.ID), 10), Title: s.Title, By: "title"}
			}
		}
		return nil
	}
	if tmdb > 0 {
		var m models.Media
		if db.Select("id", "title", "tmdb_id").Where("type = ? AND tmdb_id = ?", "movie", tmdb).Order("id").Limit(1).Find(&m).Error == nil && m.ID != 0 {
			return &LibraryMatch{ID: m.ID, Type: "movie", Href: "/movie/" + strconv.FormatUint(uint64(m.ID), 10), Title: m.Title, By: "tmdb"}
		}
	}
	var rows []models.Media
	if !titleQuery(db.Where("type = ?", "movie"), titles, year, &rows, "title", "original_title") {
		return nil
	}
	for _, m := range rows {
		if (tmdb == 0 || m.TMDBID == 0 || m.TMDBID == tmdb) && (sameTitle(titles, m.Title) || sameTitle(titles, m.OriginalTitle)) {
			return &LibraryMatch{ID: m.ID, Type: "movie", Href: "/movie/" + strconv.FormatUint(uint64(m.ID), 10), Title: m.Title, By: "title"}
		}
	}
	return nil
}

// titleQuery loads rows of the given year whose title columns contain the
// longest word of any of the titles; the caller compares whole titles.
func titleQuery(db *gorm.DB, titles []string, year int, dest any, columns ...string) bool {
	if year <= 0 {
		return false
	}
	var conds []string
	var args []any
	for _, t := range titles {
		w := longest(external.NormalTitle(t))
		if w == "" {
			continue
		}
		for _, col := range columns {
			conds = append(conds, "instr(lower(coalesce("+col+",'')), ?) > 0")
			args = append(args, w)
		}
	}
	if len(conds) == 0 {
		return false
	}
	return db.Where("year = ?", year).Where(strings.Join(conds, " OR "), args...).Order("id").Limit(100).Find(dest).Error == nil
}

func longest(normal string) string {
	best := ""
	for _, w := range strings.Fields(normal) {
		if len([]rune(w)) > len([]rune(best)) {
			best = w
		}
	}
	return best
}

func sameTitle(titles []string, candidate string) bool {
	c := external.NormalTitle(candidate)
	if c == "" {
		return false
	}
	for _, t := range titles {
		if external.NormalTitle(t) == c {
			return true
		}
	}
	return false
}

// tmdbTitleYear reads the titles and year of a TMDB details map: movies have
// title / original_title / release_date, series name / original_name /
// first_air_date.
func tmdbTitleYear(m map[string]interface{}, series bool) ([]string, int) {
	keys := []string{"title", "original_title", "release_date"}
	if series {
		keys = []string{"name", "original_name", "first_air_date"}
	}
	str := func(k string) string {
		v, _ := m[k].(string)
		return strings.TrimSpace(v)
	}
	var titles []string
	for _, k := range keys[:2] {
		if v := str(k); v != "" {
			titles = append(titles, v)
		}
	}
	year := 0
	if d := str(keys[2]); len(d) >= 4 {
		year, _ = strconv.Atoi(d[:4])
	}
	return titles, year
}
