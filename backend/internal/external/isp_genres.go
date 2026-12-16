package external

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// canonicalGenres folds provider spellings into the names the library uses,
// so one genre button lists local and ISP titles together.
var canonicalGenres = map[string]string{
	"sci-fi": "Science Fiction", "sci fi": "Science Fiction", "scifi": "Science Fiction",
	"science-fiction": "Science Fiction", "documentaries": "Documentary", "romantic": "Romance",
	"animated": "Animation", "anime": "Animation", "comedies": "Comedy", "suspense": "Thriller",
	"kids": "Family", "children": "Family", "sport": "Sports",
	"tv movie": "TV Movie", "war & politics": "War", "action & adventure": "Action",
	"sci-fi & fantasy": "Science Fiction",
}

func canonicalGenre(raw string) string {
	g := strings.TrimSpace(raw)
	if g == "" || len(g) > 40 {
		return ""
	}
	if c, ok := canonicalGenres[strings.ToLower(g)]; ok {
		return c
	}
	words := strings.Fields(strings.ToLower(g))
	for i, w := range words {
		if w != "&" && w != "and" && w != "of" {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(words, " ")
}

type genreCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type genreList struct {
	Genres []genreCount `json:"genres"`
	// Titles in the grids (one card per title, movies and series).
	Total int `json:"total"`
}

// genres lists the genres of the published ISP titles with how many titles
// each has, so the web library can offer them as categories beside its own.
// The counts are per title card, as in the library grid; a title with several
// genres counts once in each.
func (s *service) genres(c *gin.Context) {
	key, err := s.pageKey("isp-genres")
	if err != nil {
		failed(c)
		return
	}
	raw, err := s.pages.load(c.Request.Context(), key, 10*time.Minute, 1<<20, func() ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		list, err := s.genreCounts(ctx)
		if err != nil {
			return nil, err
		}
		return json.Marshal(list)
	})
	if err != nil {
		failed(c)
		return
	}
	c.Data(200, "application/json; charset=utf-8", raw)
}

func (s *service) genreCounts(ctx context.Context) (genreList, error) {
	card := "t.source_id||':'||(t.season IS NULL)||':'||(" + titleGroup + ")"
	base := s.db.WithContext(ctx).Table("external_titles t").
		Joins("JOIN external_sources s ON s.id=t.source_id AND " + activeSources).Joins(autoJoin).Where(anyArt)
	var rows []struct {
		Genres string
		N      int
	}
	err := base.
		Select("coalesce(nullif(d.genres,''),t.genres,'') AS genres, count(DISTINCT " + card + ") AS n").
		Group("coalesce(nullif(d.genres,''),t.genres,'')").Scan(&rows).Error
	if err != nil {
		return genreList{}, err
	}
	var total int64
	if err := s.db.WithContext(ctx).Table("external_titles t").
		Joins("JOIN external_sources s ON s.id=t.source_id AND " + activeSources).Joins(autoJoin).Where(anyArt).
		Select("count(DISTINCT " + card + ")").Scan(&total).Error; err != nil {
		return genreList{}, err
	}
	counts := map[string]int{}
	for _, r := range rows {
		seen := map[string]bool{}
		for _, part := range strings.FieldsFunc(r.Genres, func(c rune) bool { return c == ',' || c == '|' || c == '/' }) {
			if g := canonicalGenre(part); g != "" && !seen[g] {
				seen[g] = true
				counts[g] += r.N
			}
		}
	}
	list := genreList{Genres: []genreCount{}, Total: int(total)}
	for name, n := range counts {
		list.Genres = append(list.Genres, genreCount{name, n})
	}
	sort.Slice(list.Genres, func(i, j int) bool {
		if list.Genres[i].Count != list.Genres[j].Count {
			return list.Genres[i].Count > list.Genres[j].Count
		}
		return list.Genres[i].Name < list.Genres[j].Name
	})
	return list, nil
}
