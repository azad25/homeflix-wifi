package models

import "time"

// MediaFileRow is the little a library scan needs to know about a file it
// has seen before: one row per media entry, soft-deleted ones included.
type MediaFileRow struct {
	ID        uint
	FilePath  string
	FileSize  int64
	UpdatedAt time.Time
	Deleted   bool
}
