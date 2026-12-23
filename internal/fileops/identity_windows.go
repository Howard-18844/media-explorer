package fileops

import (
	"io/fs"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// fileID is the number of the thing itself, 0 where there is none.
func fileID(d *dir, name string, _ fs.FileInfo) (dev, ino uint64) {
	p, err := windows.UTF16PtrFromString(long(filepath.Join(d.abs, name)))
	if err != nil {
		return 0, 0
	}
	h, err := windows.CreateFile(p, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return 0, 0
	}
	defer windows.CloseHandle(h)
	var i windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(h, &i) != nil {
		return 0, 0
	}
	return uint64(i.VolumeSerialNumber), uint64(i.FileIndexHigh)<<32 | uint64(i.FileIndexLow)
}
