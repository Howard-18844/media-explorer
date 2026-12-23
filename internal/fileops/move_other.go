//go:build !linux && !windows

package fileops

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

func moveIn(from *dir, a string, to *dir, b string) error {
	fi, err := from.Lstat(a)
	if err != nil {
		return err
	}
	x, y := filepath.Join(from.abs, a), filepath.Join(to.abs, b)
	return moveCarefully(fi.IsDir(), calls{
		link:    func() error { return os.Link(x, y) },
		mkdir:   func() error { return os.Mkdir(y, 0o777) },
		rename:  func() error { return syscall.Rename(x, y) },
		dropOld: func() error { return from.Remove(a) },
		dropNew: func() error { return to.Remove(b) },
		seeOld:  func() (fs.FileInfo, error) { return from.Lstat(a) },
		seeNew:  func() (fs.FileInfo, error) { return to.Lstat(b) },
	})
}

func respellIn(d *dir, a, b string) error { return d.Rename(a, b) }

func syncDir(*dir) error { return nil }

func device(fi fs.FileInfo) uint64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Dev)
	}
	return 0
}

func links(fi fs.FileInfo) uint64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Nlink)
	}
	return 1
}

// holdsMount: mounts of other drives are noticed by device alone here.
func holdsMount(string) (bool, error) { return false, nil }

func inUse(err error) bool      { return errors.Is(err, syscall.EBUSY) }
func readOnly(err error) bool   { return errors.Is(err, syscall.EROFS) }
func tooLong(err error) bool    { return errors.Is(err, syscall.ENAMETOOLONG) }
func otherDrive(err error) bool { return errors.Is(err, syscall.EXDEV) }
