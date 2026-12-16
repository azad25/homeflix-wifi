package external

import (
	"context"
	"encoding/json"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const relatedLimit = 18

// related lists ISP titles like one title for its "More Like This" grid:
// the same kind (films with films, series with series), scored by shared
// genres, cast, director and language, then closeness in year and rating.
// When few titles share anything, the best rated of the same kind fill up.
// The title itself and other copies of it are left out.
//
// :item is the catalog row or the virtual id the regular pages use.
func (s *service) related(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("item"), 10, 32)
	if err != nil || id == 0 {
		bad(c, "invalid item")
		return
	}
	if id >= TVBase {
		id = (id - TVBase) / 2
	}
	var item Item
	var src Source
	if s.db.First(&item, id).Error != nil || s.db.Where("enabled AND published AND coalesce(offline,0)=0").First(&src, item.SourceID).Error != nil {
		c.AbortWithStatus(404)
		return
	}
	key, err := s.pageKey("related:" + strconv.FormatUint(id, 10))
	if err != nil {
		failed(c)
		return
	}
	raw, err := s.pages.load(c.Request.Context(), key, 10*time.Minute, 2<<20, func() ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		items, err := s.relatedTo(ctx, item)
		if err != nil {
			return nil, err
		}
		return json.Marshal(catalogPage{Items: items})
	})
	var page catalogPage
	if err != nil || json.Unmarshal(raw, &page) != nil || s.overlayActivity(page.Items) != nil {
		failed(c)
		return
	}
	c.JSON(200, page)
}

func listOf(s string, max int) []string {
	out := []string{}
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '|' || r == '/' }) {
		if p := strings.ToLower(strings.TrimSpace(part)); p != "" && len(p) <= 80 {
			out = append(out, p)
			if len(out) == max {
				break
			}
		}
	}
	return out
}

func (s *service) relatedTo(ctx context.Context, item Item) ([]viewerItem, error) {
	views, err := s.presentItems([]Item{item})
	if err != nil || len(views) == 0 {
		return nil, err
	}
	self := views[0]
	genres := []string{}
	for _, g := range listOf(self.Genres, 4) {
		if c := canonicalGenre(g); c != "" {
			genres = append(genres, strings.ToLower(c))
		}
	}
	actors, directors := listOf(self.Actors, 6), listOf(self.Directors, 2)

	base := func() *gorm.DB {
		db := s.db.WithContext(ctx).Table("external_titles t").
			Joins("JOIN external_sources s ON s.id=t.source_id AND "+activeSources).Joins(autoJoin).
			Where(anyArt).Where("t.id != ?", item.ID)
		if item.Season != nil {
			db = db.Where("t.season IS NOT NULL")
		} else {
			db = db.Where("t.season IS NULL")
		}
		return db
	}
	group := "t.source_id, (t.season IS NULL), " + titleGroup
	pick := func(db *gorm.DB, limit int) ([]uint, error) {
		var ids []uint
		err := db.Group(group).Order("MAX("+ratingField+") DESC, MIN(t.id) DESC").Limit(limit).Pluck("MIN(t.id)", &ids).Error
		return ids, err
	}

	// Titles sharing a genre, an actor or the director.
	ors, args := []string{}, []any{}
	for _, g := range genres {
		w, a := genreMatch(g, genreField)
		ors, args = append(ors, w), append(args, a...)
	}
	for _, p := range append(append([]string{}, actors...), directors...) {
		ors, args = append(ors, "instr(lower(coalesce(d.actors,'')||','||coalesce(d.directors,'')),?)>0"), append(args, p)
	}
	ids := []uint{}
	if len(ors) > 0 {
		if ids, err = pick(base().Where("("+strings.Join(ors, " OR ")+")", args...), 300); err != nil {
			return nil, err
		}
	}
	// Few matches: the best rated of the same kind fill the grid.
	if len(ids) < relatedLimit*2 {
		more, err := pick(base(), 60)
		if err != nil {
			return nil, err
		}
		have := map[uint]bool{}
		for _, id := range ids {
			have[id] = true
		}
		for _, id := range more {
			if !have[id] {
				ids = append(ids, id)
			}
		}
	}
	var rows []Item
	if len(ids) > 0 {
		if err := s.db.WithContext(ctx).Where("id IN ?", ids).Find(&rows).Error; err != nil {
			return nil, err
		}
	}
	found, err := s.presentItems(rows)
	if err != nil {
		return nil, err
	}
	s.link(rows, found)

	selfTitle := normalizeTitle(self.Title)
	type scored struct {
		v     viewerItem
		score float64
	}
	list := []scored{}
	seen := map[string]bool{selfTitle: true}
	for _, v := range found {
		name := normalizeTitle(v.Title)
		if seen[name] || (self.TMDB > 0 && v.TMDB == self.TMDB) {
			continue
		}
		seen[name] = true
		score := 0.0
		theirs := map[string]bool{}
		for _, g := range listOf(v.Genres, 8) {
			theirs[strings.ToLower(canonicalGenre(g))] = true
		}
		for _, g := range genres {
			if theirs[g] {
				score += 3
			}
		}
		people := strings.ToLower(v.Actors + "," + v.Directors)
		for _, p := range actors {
			if strings.Contains(people, p) {
				score += 2
			}
		}
		for _, p := range directors {
			if strings.Contains(people, p) {
				score += 3
			}
		}
		if self.Language != "" && strings.EqualFold(v.Language, self.Language) {
			score++
		}
		if self.Year > 0 && v.Year > 0 {
			score += math.Max(0, 1.5-math.Abs(float64(self.Year-v.Year))/6)
		}
		score += v.Rating / 10
		list = append(list, scored{v, score})
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].score > list[j].score })
	out := []viewerItem{}
	for _, r := range list {
		if len(out) == relatedLimit {
			break
		}
		v := r.v
		v.Saved, v.Position, v.Duration, v.Played = false, 0, 0, 0
		out = append(out, v)
	}
	return out, nil
}

func normalizeTitle(t string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(t) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r > 127 {
			b.WriteRune(r)
		}
	}
	return b.String()
}
