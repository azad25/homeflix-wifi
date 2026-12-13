package external

import (
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Metadata is kept separately from provider data. A refresh never overwrites
// the imported title or touches HomeFlix's own artwork files.
type Metadata struct {
	MatchID   int     `json:"match_id,omitempty"`
	Actors    string  `json:"actors,omitempty"`
	Directors string  `json:"directors,omitempty"`
	SourceID  uint    `json:"-" gorm:"primaryKey;autoIncrement:false"`
	Identity  string  `json:"-" gorm:"primaryKey"`
	Name      string  `json:"name"`
	Overview  string  `json:"overview"`
	Poster    string  `json:"poster"`
	Backdrop  string  `json:"backdrop"`
	Still     string  `json:"still"`
	Rating    float64 `json:"rating"`
	Runtime   int     `json:"runtime"`
	Genres    string  `json:"genres"`
	Language  string  `json:"language"`
	Date      string  `json:"date"`
	// TMDB title logo path, or "-" when TMDB has none. Filled in the background.
	Logo string `json:"-"`
	// YouTube key of the TMDB trailer, from automatic matches.
	Trailer string `json:"trailer,omitempty"`
	// Cast and directors with TMDB profile images, as the JSON that
	// /media/:id/cast-images returns for local titles.
	People string `json:"-"`
	// TMDB episodes for a matched series. Saved as their own auto:ep rows.
	Episodes []EpisodeInfo `json:"-" gorm:"-"`
}

// EpisodeInfo is one TMDB episode of a matched series.
type EpisodeInfo struct {
	Season, Episode int
	Name, Overview  string
	Still, Date     string
	Runtime         int
	Rating          float64
}

func episodeKey(match, season, episode int) string {
	return fmt.Sprintf("auto:ep:%d:%d:%d", match, season, episode)
}

func (Metadata) TableName() string { return "external_metadata" }

type Enrich func(Entry) (Metadata, error)

func identity(i Item) string {
	if i.TMDB <= 0 {
		return fmt.Sprintf("item:%d", i.ID)
	}
	if i.Season != nil {
		return fmt.Sprintf("tv:%d:%d:%d", i.TMDB, *i.Season, *i.Episode)
	}
	return fmt.Sprintf("movie:%d", i.TMDB)
}

type Card struct {
	Key      string    `json:"key"`
	Versions []Item    `json:"versions"`
	Metadata *Metadata `json:"metadata,omitempty"`
	Local    bool      `json:"local"`
}
type Page struct {
	Summary Overview `json:"summary"`
	Source  Source   `json:"source"`
	Cards   []Card   `json:"cards"`
	Total   int      `json:"total"`
	Page    int      `json:"page"`
	Pages   int      `json:"pages"`
}

const pageSize = 24

// Use the mapped column name so existing catalogs keep their original schema.
func groupSQL(db *gorm.DB) (string, error) {
	stmt := &gorm.Statement{DB: db}
	if err := stmt.Parse(&Item{}); err != nil {
		return "", err
	}
	col := stmt.Schema.LookUpField("TMDB").DBName
	return strings.ReplaceAll(`CASE WHEN t.TMDB > 0 AND t.season IS NULL THEN 'movie:'||t.TMDB
 WHEN t.TMDB > 0 THEN 'tv:'||t.TMDB||':'||t.season||':'||t.episode
 ELSE 'item:'||t.id END`, "TMDB", col), nil
}

func (s *service) browse(c *gin.Context) {
	src, ok := s.source(c, false)
	if !ok {
		return
	}
	page, err := strconv.Atoi(c.DefaultQuery("page", "1"))
	q := strings.TrimSpace(c.Query("q"))
	kind := c.Query("kind")
	if err != nil || page < 1 || page > 1000000 || len(q) > 256 || (kind != "" && kind != "movie" && kind != "episode") {
		bad(c, "invalid page or filter")
		return
	}
	result := Page{Source: src, Page: page, Cards: []Card{}}
	err = s.db.WithContext(c.Request.Context()).Transaction(func(db *gorm.DB) error {
		key, err := groupSQL(db)
		if err != nil {
			return err
		}
		if err := db.Raw(overview(key), src.Preference, src.ID).Scan(&result.Summary).Error; err != nil {
			return err
		}
		matches := db.Table("external_titles AS t").Where("t.source_id = ?", src.ID)
		if kind == "movie" {
			matches = matches.Where("t.season IS NULL")
		} else if kind == "episode" {
			matches = matches.Where("t.season IS NOT NULL")
		}
		if q != "" && src.Preference == "isp_only" {
			matches = matches.Where("instr(lower(t.title),lower(?))>0", q)
		} else if q != "" {
			matches = matches.Joins("LEFT JOIN external_metadata AS m ON m.source_id=t.source_id AND m.identity IN (("+key+"),t.auto_key)").
				Where("(instr(lower(t.title),lower(?))>0 OR instr(lower(m.name),lower(?))>0)", q, q)
		}
		groups := matches.Select(key + " AS identity, MAX(t.year) AS release_year, MAX(t.id) AS newest").Group(key)
		var count int64
		if err := db.Table("(?) AS grouped", groups).Count(&count).Error; err != nil {
			return err
		}
		result.Total = int(count)
		result.Pages = (result.Total + pageSize - 1) / pageSize
		var keys []string
		if err := db.Table("(?) AS grouped", groups).Order("release_year DESC, newest DESC").Offset((page-1)*pageSize).Limit(pageSize).Pluck("identity", &keys).Error; err != nil {
			return err
		}
		if len(keys) == 0 {
			return nil
		}
		positions := map[string]int{}
		for _, k := range keys {
			positions[k] = len(result.Cards)
			result.Cards = append(result.Cards, Card{Key: k})
		}
		var versions []Item
		if err := db.Table("external_titles AS t").Where("t.source_id=? AND ("+key+") IN ?", src.ID, keys).Order("t.id DESC").Find(&versions).Error; err != nil {
			return err
		}
		for _, v := range versions {
			n, exists := positions[identity(v)]
			if !exists {
				return fmt.Errorf("invalid catalog identity")
			}
			result.Cards[n].Versions = append(result.Cards[n].Versions, v)
		}
		if src.Preference == "isp_only" {
			return nil
		}
		for _, card := range result.Cards {
			if k := card.Versions[0].AutoKey; k != "" {
				keys = append(keys, k)
			}
		}
		var art []Metadata
		if err := db.Where("source_id = ? AND identity IN ?", src.ID, keys).Find(&art).Error; err != nil {
			return err
		}
		byKey := map[string]*Metadata{}
		for i := range art {
			byKey[art[i].Identity] = &art[i]
		}
		for i, card := range result.Cards {
			m := byKey[card.Key]
			if m == nil {
				m = byKey[card.Versions[0].AutoKey]
			}
			result.Cards[i].Metadata = m
		}
		return nil
	})
	if err != nil {
		failed(c)
		return
	}
	ids := []int{}
	for _, card := range result.Cards {
		v := card.Versions[0]
		if v.TMDB == 0 && card.Metadata != nil {
			v.TMDB = card.Metadata.MatchID
		}
		if v.Season == nil && v.TMDB > 0 {
			ids = append(ids, v.TMDB)
		}
	}
	if len(ids) > 0 && s.lookup != nil {
		local, err := s.lookup(ids)
		if err != nil {
			failed(c)
			return
		}
		for i, card := range result.Cards {
			for _, id := range local {
				if card.Key == fmt.Sprintf("movie:%d", id) || (card.Versions[0].Season == nil && card.Metadata != nil && card.Metadata.MatchID == id) {
					result.Cards[i].Local = true
					break
				}
			}
		}
	}
	c.JSON(http.StatusOK, result)
}

var imagePath = regexp.MustCompile(`^/[A-Za-z0-9_-]+\.(jpg|png|webp)$`)

func artwork(path string) string {
	if imagePath.MatchString(path) {
		return path
	}
	return ""
}

func (s *service) refresh(c *gin.Context) {
	src, item, ok := s.item(c)
	if !ok {
		return
	}
	if src.Preference == "isp_only" {
		bad(c, "TMDB is disabled for this source")
		return
	}
	if item.TMDB <= 0 || s.enrich == nil {
		bad(c, "a TMDB ID and configured metadata provider are required")
		return
	}
	// No database locks during a provider request.
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		c.Status(429)
		return
	}
	meta, err := s.enrich(item.Entry)
	if err != nil || meta.Name == "" {
		c.JSON(502, gin.H{"error": "TMDB details unavailable. Check the title ID and server configuration."})
		return
	}
	meta.SourceID, meta.Identity = src.ID, identity(item)
	meta.Poster, meta.Backdrop, meta.Still = artwork(meta.Poster), artwork(meta.Backdrop), artwork(meta.Still)
	s.mu.Lock()
	defer s.mu.Unlock()
	if current, ok := s.source(c, true); !ok {
		return
	} else if current.Preference == "isp_only" {
		c.Status(409)
		return
	}
	if s.db.Save(&meta).Error != nil {
		failed(c)
		return
	}
	c.JSON(200, meta)
}
