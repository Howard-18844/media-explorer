//go:build linux

package volumes

import (
	"path/filepath"
	"syscall"
)

// isMount reports whether p is a mount point: its device differs from its parent's.
func isMount(p string) (bool, error) {
	var st, parent syscall.Stat_t
	if err := syscall.Stat(p, &st); err != nil {
		return false, err
	}
	if err := syscall.Stat(filepath.Dir(filepath.Clean(p)), &parent); err != nil {
		return false, err
	}
	return st.Dev != parent.Dev, nil
}

// usage returns free (to unprivileged users) and total bytes of the filesystem holding p.
func usage(p string) (free, total uint64) {
	var s syscall.Statfs_t
	if err := syscall.Statfs(p, &s); err != nil {
		return 0, 0
	}
	bs := uint64(s.Bsize)
	return uint64(s.Bavail) * bs, uint64(s.Blocks) * bs
}
