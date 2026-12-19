//go:build linux

package services

import (
	"os"
	"syscall"
	"time"
)

// fileChangedAt is the file's inode change time: when it was created, moved
// or renamed into place (reading or scanning it doesn't change it).
func fileChangedAt(info os.FileInfo) time.Time {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return time.Unix(st.Ctim.Sec, st.Ctim.Nsec)
	}
	return info.ModTime()
}
