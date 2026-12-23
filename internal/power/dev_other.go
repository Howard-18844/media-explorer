//go:build !linux

package power

// Elsewhere there is no /proc/diskstats: every drive counts as awake.
func device(string) (major, minor uint32, ok bool) { return 0, 0, false }
