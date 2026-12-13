package api

import (
	"gorm.io/gorm"
	"homeflix-backend/internal/external"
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
