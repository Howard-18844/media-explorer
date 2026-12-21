package dupes

import (
	"fmt"
	"io/fs"
	"os"

	"golang.org/x/sys/windows"
)

// diskID names the file itself: two paths with the same one are one file.
func diskID(f *os.File, _ fs.FileInfo) string {
	var i windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &i); err != nil {
		return ""
	}
	return fmt.Sprintf("%d:%d:%d", i.VolumeSerialNumber, i.FileIndexHigh, i.FileIndexLow)
}
