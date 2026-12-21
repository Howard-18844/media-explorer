package fileops

import (
	"errors"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// moveFile renames from to to and never replaces anything, nor copies to
// another drive.
func moveFile(from, to string) error {
	a, err := windows.UTF16PtrFromString(long(from))
	if err != nil {
		return err
	}
	b, err := windows.UTF16PtrFromString(long(to))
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

func syncDir(string) error { return nil }

func inUse(err error) bool {
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_LOCK_VIOLATION)
}
func readOnly(err error) bool { return errors.Is(err, windows.ERROR_WRITE_PROTECT) }
func tooLong(err error) bool {
	return errors.Is(err, windows.ERROR_FILENAME_EXCED_RANGE) || errors.Is(err, windows.ERROR_INVALID_NAME)
}
func otherDrive(err error) bool { return errors.Is(err, windows.ERROR_NOT_SAME_DEVICE) }
