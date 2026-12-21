package fileops

import (
	"errors"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// moveFile renames from to to and never replaces anything.
func moveFile(from, to string) error {
	err := unix.Renameat2(unix.AT_FDCWD, from, unix.AT_FDCWD, to, unix.RENAME_NOREPLACE)
	if errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EINVAL) || errors.Is(err, unix.EOPNOTSUPP) {
		// A file system (NTFS through FUSE, some network drives) that has no
		// such promise: look first. Another program making a file of that name
		// in the same instant is the one gap left.
		if _, lerr := os.Lstat(to); lerr == nil {
			return errTaken
		} else if !errors.Is(lerr, os.ErrNotExist) {
			return lerr
		}
		err = os.Rename(from, to)
	}
	if errors.Is(err, unix.EEXIST) || errors.Is(err, unix.ENOTEMPTY) {
		return errTaken
	}
	return err
}

// syncDir makes a rename in dir last through a power cut, where the file system
// can. It fails only when the drive does.
func syncDir(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := f.Sync(); errors.Is(err, unix.EIO) || errors.Is(err, unix.ENXIO) || errors.Is(err, unix.ENODEV) {
		return err
	}
	return nil
}

func inUse(err error) bool      { return errors.Is(err, syscall.EBUSY) }
func readOnly(err error) bool   { return errors.Is(err, syscall.EROFS) }
func tooLong(err error) bool    { return errors.Is(err, syscall.ENAMETOOLONG) }
func otherDrive(err error) bool { return errors.Is(err, syscall.EXDEV) }
