//go:build !windows

package fileops

import (
	"io/fs"
	"syscall"
)

// fileID is the number of the thing itself, 0 where there is none.
func fileID(_ *dir, _ string, fi fs.FileInfo) (dev, ino uint64) {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Dev), uint64(st.Ino)
	}
	return 0, 0
}
