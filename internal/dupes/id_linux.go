package dupes

import (
	"fmt"
	"io/fs"
	"os"
	"syscall"
)

// diskID names the file itself: two paths with the same one are one file.
func diskID(_ *os.File, fi fs.FileInfo) string {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return fmt.Sprintf("%d:%d", st.Dev, st.Ino)
	}
	return ""
}
