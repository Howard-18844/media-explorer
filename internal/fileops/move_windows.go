package fileops

import (
	"errors"
	"io/fs"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// moveIn renames x in from to y in to and never replaces anything, nor copies
// to another drive. Only the call that takes paths can promise that here; the
// folders are open meanwhile.
func moveIn(from *dir, x string, to *dir, y string) error {
	a, err := windows.UTF16PtrFromString(long(filepath.Join(from.abs, x)))
	if err != nil {
		return err
	}
	b, err := windows.UTF16PtrFromString(long(filepath.Join(to.abs, y)))
	if err != nil {
		return err
	}
	err = windows.MoveFileEx(a, b, 0)
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) || errors.Is(err, windows.ERROR_FILE_EXISTS) {
		return errTaken
	}
	return err
}

// long lets a path go past 260 characters.
func long(p string) string {
	if len(p) < 240 || strings.HasPrefix(p, `\\`) {
		return p
	}
	return `\\?\` + filepath.Clean(p)
}

func respellIn(d *dir, a, b string) error { return moveIn(d, a, d, b) }

func syncDir(*dir) error { return nil }

// What is mounted in a folder shows as a kind of link here, which is never
// gone into, so there is nothing to look for.
func device(fs.FileInfo) uint64       { return 0 }
func links(fs.FileInfo) uint64        { return 1 }
func holdsMount(string) (bool, error) { return false, nil }

func inUse(err error) bool {
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_LOCK_VIOLATION)
}
func readOnly(err error) bool { return errors.Is(err, windows.ERROR_WRITE_PROTECT) }
func tooLong(err error) bool {
	return errors.Is(err, windows.ERROR_FILENAME_EXCED_RANGE) || errors.Is(err, windows.ERROR_INVALID_NAME)
}
func otherDrive(err error) bool { return errors.Is(err, windows.ERROR_NOT_SAME_DEVICE) }
