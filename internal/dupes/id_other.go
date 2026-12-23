//go:build !linux && !windows

package dupes

import (
	"io/fs"
	"os"
)

func diskID(*os.File, fs.FileInfo) string { return "" }
