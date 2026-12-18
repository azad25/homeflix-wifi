package services

import (
	"time"

	"homeflix-backend/internal/models"

	"gorm.io/gorm"
)

// MediaFileIndex lists every media entry's file path, size and last update,
// soft-deleted entries included (marked Deleted), in one light query so a
// scan can tell known, unchanged and removed files apart without loading
// whole media rows for each file.
func (s *MediaService) MediaFileIndex() ([]models.MediaFileRow, error) {
	var rows []models.MediaFileRow
	err := s.DBManager.WithReadOnly(func(db *gorm.DB) error {
		return db.Unscoped().Model(&models.Media{}).
			Select("id, file_path, file_size, updated_at, deleted_at IS NOT NULL AS deleted").
			Scan(&rows).Error
	})
	return rows, err
}

// ExternalSubtitleRows counts the stored rows (subtitle tracks and legacy
// subtitles) for the external subtitle file at path of the media entry.
func (s *MediaService) ExternalSubtitleRows(mediaID uint, path string) (tracks, legacy int64, err error) {
	err = s.DBManager.WithReadOnly(func(db *gorm.DB) error {
		if err := db.Model(&models.SubtitleTrack{}).
			Where("media_id = ? AND file_path = ? AND track_type = ?", mediaID, path, "external").
			Count(&tracks).Error; err != nil {
			return err
		}
		return db.Model(&models.Subtitle{}).
			Where("media_id = ? AND file_path = ?", mediaID, path).
			Count(&legacy).Error
	})
	return tracks, legacy, err
}

// DedupeExternalSubtitles removes repeated rows for the same external
// subtitle file of the same media entry, keeping the oldest. Scans used to
// add a fresh row for every subtitle file each time they ran. Rows are
// soft-deleted, like every other delete in the library.
func (s *MediaService) DedupeExternalSubtitles() (int64, error) {
	var total int64
	now := time.Now()
	err := s.DBManager.WithTx(func(tx *gorm.DB) error {
		r := tx.Exec(`UPDATE subtitle_tracks SET deleted_at = ?
			WHERE deleted_at IS NULL AND track_type = 'external' AND file_path <> ''
			AND id NOT IN (SELECT MIN(id) FROM subtitle_tracks
				WHERE deleted_at IS NULL AND track_type = 'external' AND file_path <> ''
				GROUP BY media_id, file_path)`, now)
		if r.Error != nil {
			return r.Error
		}
		total += r.RowsAffected
		r = tx.Exec(`UPDATE subtitles SET deleted_at = ?
			WHERE deleted_at IS NULL AND file_path <> ''
			AND id NOT IN (SELECT MIN(id) FROM subtitles
				WHERE deleted_at IS NULL AND file_path <> ''
				GROUP BY media_id, file_path)`, now)
		if r.Error != nil {
			return r.Error
		}
		total += r.RowsAffected
		return nil
	})
	return total, err
}
