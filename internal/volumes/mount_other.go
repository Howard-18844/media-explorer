//go:build !linux

package volumes

// isMount cannot be determined portably off Linux; assume a mount.
func isMount(string) (bool, error) { return true, nil }

// usage is unknown off Linux.
func usage(string) (free, total uint64) { return 0, 0 }
