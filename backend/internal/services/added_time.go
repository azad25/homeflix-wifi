package services

import (
	"os"
	"strings"
	"time"
)

// AddedAt is when a library file really arrived: the earlier of the row's
// created_at and the time the file itself was last put in place (its inode
// change time, see fileChangedAt). A rescan, a rebuilt database or a
// metadata refresh can give an old file a new row, so created_at alone can
// call an old title "recently added"; the file keeps its own time. A file
// copied in keeps the time of the copy, so a new arrival stays new. When the
// file can't be read, created_at is used.
func AddedAt(path string, created time.Time) time.Time {
	path = strings.TrimSpace(path)
	if path == "" || strings.Contains(path, "://") {
		return created
	}
	info, err := os.Stat(path)
	if err != nil {
		return created
	}
	changed := fileChangedAt(info)
	if changed.IsZero() || changed.Year() < 1990 {
		return created
	}
	if created.IsZero() || changed.Before(created) {
		return changed
	}
	return created
}
