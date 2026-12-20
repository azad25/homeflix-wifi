package external

import (
	"strings"

	"github.com/gin-gonic/gin"
)

// Only this projection crosses into the recommendation engine.
type Suggestion struct {
	Trailer                                       string
	TrailerMatch                                  int
	ID                                            uint
	Type, Title, Href, Poster, Backdrop, Language string
	Logo, Date                                    string
	Year, TMDB                                    int
	Rating                                        float64
	Genres, Actors, Directors                     []string
	Added, Played                                 int64
	Position, Duration                            int
	Saved, HistoryOnly                            bool
}
type Suggestions func(*gin.Context) []Suggestion

func names(s string) []string {
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '·' || r == '|' })
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

func (b tvBridge) suggestions(c *gin.Context) []Suggestion {
	tv := tvClient(c)
	if b.service == nil || (!tv && c.Query("isp") != "1") {
		return nil
	}
	if b.localCatalog.Occupied != nil {
		if occupied, err := b.localCatalog.Occupied(); occupied || err != nil {
			return nil
		}
	}
	active := activeSources + " AND s.recommendations"
	if tv {
		active += " AND s.tv"
	} else {
		active += " AND s.home"
	}
	var count int64
	if b.db.Table("external_sources s").Where(active).Count(&count).Error != nil || count == 0 {
		return nil
	}
	var candidates []uint
	seen := map[uint]bool{}
	for _, series := range []bool{false, true} {
		if series && c.Query("kind") == "movie" || !series && c.Query("kind") == "series" {
			continue
		}
		db := b.db.WithContext(c.Request.Context()).Table("external_titles t").Joins("JOIN external_sources s ON s.id=t.source_id AND "+active).Joins(autoJoin).Where("t.id<=? AND "+artReady, tvMaxItem)
		pick, limit := tvBestID, 1200
		if series {
			db = db.Where("t.season IS NOT NULL")
			pick = "MIN(t.id)"
		} else {
			db = db.Where("t.season IS NULL")
			if tv {
				limit = 220
				if c.Query("kind") == "movie" && c.Query("unique") == "1" {
					for _, id := range tvArrivalIDs(db) {
						seen[id] = true
						candidates = append(candidates, id)
					}
				}
			}
		}
		order := releaseField + " DESC,t.id DESC"
		if series {
			order = "MAX(t.id) DESC"
		}
		var ids []uint
		if db.Group("t.source_id,"+titleGroup).Order(order).Limit(limit).Pluck(pick, &ids).Error != nil {
			return nil
		}
		for _, id := range ids {
			if seen[id] {
				continue
			}
			seen[id] = true
			candidates = append(candidates, id)
		}
	}
	// A watched title outside the current native feed can still seed a row.
	var history []uint
	if b.db.Table("external_activity a").Joins("JOIN external_sources s ON s.id=a.source_id AND "+active).Where("(a.played>0 OR a.saved) AND a.item_id<=?", tvMaxItem).Order("a.played DESC").Limit(200).Pluck("a.item_id", &history).Error != nil {
		return nil
	}
	for _, id := range history {
		if !seen[id] {
			candidates = append(candidates, id)
		}
	}
	var out []Suggestion
	for len(candidates) > 0 {
		n := min(len(candidates), 400)
		var items []Item
		if b.db.Where("id IN ?", candidates[:n]).Find(&items).Error != nil {
			return nil
		}
		candidates = candidates[n:]
		// Another film's TMDB match must not lend its art, name or trailer.
		views, err := b.presentItems(b.trustMatches(items))
		if err != nil {
			return nil
		}
		for _, v := range views {
			id, kind, page := tvID(v.ID), "movie", "/movie/"
			if v.Season != nil {
				kind, page = "series", "/tv-series/"
				id++
			}
			// Open the regular HomeFlix page through the virtual ID.
			out = append(out, Suggestion{Trailer: v.Trailer, TrailerMatch: v.TrailerMatch, ID: id, Type: kind, Title: v.Title, Href: page + decimal(id), Poster: v.Poster, Backdrop: v.Banner, Logo: v.Logo, Date: v.Date, Language: v.Language, Year: v.Year, TMDB: v.TMDB, Rating: v.Rating, Genres: names(v.Genres), Actors: names(v.Actors), Directors: names(v.Directors), Added: v.Added, Played: v.Played, Position: v.Position, Duration: v.Duration, Saved: v.Saved, HistoryOnly: !seen[v.ID]})
		}
	}
	return out
}
