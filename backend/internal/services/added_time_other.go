//go:build !linux && !darwin

package services

import (
	"os"
	"time"
)

// fileChangedAt falls back to the modification time where the inode change
// time isn't available.
func fileChangedAt(info os.FileInfo) time.Time { return info.ModTime() }
