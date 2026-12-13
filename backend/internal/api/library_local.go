package api

import (
	"gorm.io/gorm"
	"homeflix-backend/internal/external"
	"strings"
)

// Compare by TMDB identity or exact title and year when an ID is missing.
// Only return local playback IDs. The external service cannot write here.
func libraryLocalLookup(db *gorm.DB) external.LocalLookup {
	return func(e external.Entry) []external.LocalVersion {
		if e.TMDB <= 0 && e.Year <= 0 {
			return nil
		}
		var rows []external.LocalVersion
		q := db.Table("media AS m").Where("m.deleted_at IS NULL")
		prefix := "m"
		if e.Season == nil {
			q = q.Select("m.id").Where("m.type = 'movie'")
		} else {
			prefix = "s"
			q = q.Joins("JOIN series s ON s.id=m.series_id AND s.deleted_at IS NULL").Where("m.type='episode'").
				Select("m.id, coalesce(nullif(m.season_number,0),m.season,0) AS season, coalesce(nullif(m.episode_number,0),m.episode,0) AS episode")
		}
		match := prefix + ".tmdb_id"
		name := prefix + ".year=? AND lower(trim(" + prefix + ".title))=lower(trim(?))"
		if e.TMDB > 0 {
			q = q.Where("("+match+"=? OR (coalesce("+match+",0)=0 AND ?>0 AND "+name+"))", e.TMDB, e.Year, e.Year, e.Title)
		} else {
			q = q.Where(name, e.Year, e.Title)
		}
		if q.Order("m.id").Scan(&rows).Error != nil {
			return nil
		}
		return rows
	}
}

// A collision disables TV publication. Never shadow real local IDs.
func tvLocalCatalog(db *gorm.DB) external.TVCatalog {
	return external.TVCatalog{
		Occupied: func() (bool, error) {
			var occupied bool
			err := db.Raw("SELECT EXISTS(SELECT 1 FROM media WHERE id>=?) OR EXISTS(SELECT 1 FROM series WHERE id>=?)", external.TVBase, external.TVBase).Scan(&occupied).Error
			return occupied, err
		},
		Exists: func(id uint) (bool, error) {
			var exists bool
			err := db.Raw("SELECT EXISTS(SELECT 1 FROM media WHERE id=?) OR EXISTS(SELECT 1 FROM series WHERE id=?)", id, id).Scan(&exists).Error
			return exists, err
		},
		Movies: func(entries []external.Item) map[uint]uint {
			matches := map[uint]uint{}
			if len(entries) == 0 {
				return matches
			}
			var rows []struct {
				ID    uint
				Title string
				Year  int
				TMDB  int
			}
			ids := []int{}
			names := []string{}
			for _, e := range entries {
				if e.TMDB > 0 {
					ids = append(ids, e.TMDB)
				}
				if e.Year > 0 {
					names = append(names, strings.ToLower(strings.TrimSpace(e.Title)))
				}
			}
			if db.Table("media").Select("id,title,year,tmdb_id AS tmdb").Where("deleted_at IS NULL AND type='movie' AND (tmdb_id IN ? OR lower(trim(title)) IN ?)", ids, names).Order("id").Scan(&rows).Error != nil {
				return matches
			}
			for _, e := range entries {
				for _, r := range rows {
					if e.TMDB > 0 && r.TMDB > 0 {
						if e.TMDB == r.TMDB {
							matches[e.ID] = r.ID
							break
						}
					} else if e.Year > 0 && e.Year == r.Year && strings.EqualFold(strings.TrimSpace(e.Title), strings.TrimSpace(r.Title)) && matches[e.ID] == 0 {
						matches[e.ID] = r.ID
					}
				}
			}
			return matches
		},
	}
}
