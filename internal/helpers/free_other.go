//go:build !linux && !windows

package helpers

import "math"

// DiskFree is not known here, so only the size limit holds.
func DiskFree(string) (int64, error) { return math.MaxInt64, nil }
