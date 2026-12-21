//go:build !linux && !windows

package fileops

import (
	"errors"
	"os"
	"syscall"
)

func moveFile(from, to string) error {
	if _, err := os.Lstat(to); err == nil {
		return errTaken
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Rename(from, to)
}

func syncDir(string) error { return nil }

func inUse(err error) bool      { return errors.Is(err, syscall.EBUSY) }
func readOnly(err error) bool   { return errors.Is(err, syscall.EROFS) }
func tooLong(err error) bool    { return errors.Is(err, syscall.ENAMETOOLONG) }
func otherDrive(err error) bool { return errors.Is(err, syscall.EXDEV) }
