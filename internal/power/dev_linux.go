package power

import "golang.org/x/sys/unix"

// device is the major and minor number of the file system holding path.
func device(path string) (major, minor uint32, ok bool) {
	var st unix.Stat_t
	if unix.Stat(path, &st) != nil {
		return 0, 0, false
	}
	dev := uint64(st.Dev) //nolint:unconvert // 32 bits on some machines
	return unix.Major(dev), unix.Minor(dev), true
}
