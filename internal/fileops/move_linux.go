package fileops

import (
	"bufio"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// moveIn renames a in from to b in to and never replaces anything.
func moveIn(from *dir, a string, to *dir, b string) error {
	return withFds(from, to, func(x, y int) error {
		err := unix.Renameat2(x, a, y, b, unix.RENAME_NOREPLACE)
		if errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EINVAL) || errors.Is(err, unix.EOPNOTSUPP) {
			fi, lerr := from.Lstat(a)
			if lerr != nil {
				return lerr
			}
			c := linuxCalls(x, a, y, b, fi.IsDir())
			c.seeOld = func() (fs.FileInfo, error) { return from.Lstat(a) }
			c.seeNew = func() (fs.FileInfo, error) { return to.Lstat(b) }
			return moveCarefully(fi.IsDir(), c)
		}
		if errors.Is(err, unix.EEXIST) || errors.Is(err, unix.ENOTEMPTY) {
			return errTaken
		}
		return err
	})
}

func linuxCalls(x int, a string, y int, b string, isDir bool) calls {
	flag := 0
	if isDir {
		flag = unix.AT_REMOVEDIR
	}
	return calls{
		link:    func() error { return unix.Linkat(x, a, y, b, 0) }, // of a link: the link itself
		mkdir:   func() error { return unix.Mkdirat(y, b, 0o777) },
		rename:  func() error { return unix.Renameat(x, a, y, b) },
		dropOld: func() error { return unix.Unlinkat(x, a, flag) },
		dropNew: func() error { return unix.Unlinkat(y, b, flag) },
	}
}

func withFds(from, to *dir, fn func(x, y int) error) error {
	f, err := from.Open(".")
	if err != nil {
		return err
	}
	defer f.Close()
	t, err := to.Open(".")
	if err != nil {
		return err
	}
	defer t.Close()
	return fn(int(f.Fd()), int(t.Fd()))
}

// respellIn renames where only the spelling of one name changes.
func respellIn(d *dir, a, b string) error {
	return withFds(d, d, func(x, y int) error { return unix.Renameat(x, a, y, b) })
}

// syncDir makes a rename in d last through a power cut, where the file system
// can. It fails only when the drive does.
func syncDir(d *dir) error {
	f, err := d.Open(".")
	if err != nil {
		return err
	}
	defer f.Close()
	if err := f.Sync(); errors.Is(err, unix.EIO) || errors.Is(err, unix.ENXIO) || errors.Is(err, unix.ENODEV) {
		return err
	}
	return nil
}

// device is the drive an entry is on.
func device(fi fs.FileInfo) uint64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Dev)
	}
	return 0
}

// links is how many names a file has.
func links(fi fs.FileInfo) uint64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Nlink)
	}
	return 1
}

var mountTable = "/proc/self/mountinfo"

// holdsMount reports whether something is mounted at abs or below it, also
// from the same drive (a bind mount).
func holdsMount(abs string) (bool, error) {
	if e, err := filepath.EvalSymlinks(abs); err == nil {
		abs = e
	}
	f, err := os.Open(mountTable)
	if err != nil {
		return false, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 5 {
			continue
		}
		if p := unescape(fields[4]); p == abs || strings.HasPrefix(p, strings.TrimSuffix(abs, "/")+"/") {
			return true, nil
		}
	}
	return false, sc.Err()
}

// unescape undoes the \040 the table writes for a space.
func unescape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func inUse(err error) bool      { return errors.Is(err, syscall.EBUSY) }
func readOnly(err error) bool   { return errors.Is(err, syscall.EROFS) }
func tooLong(err error) bool    { return errors.Is(err, syscall.ENAMETOOLONG) }
func otherDrive(err error) bool { return errors.Is(err, syscall.EXDEV) }
