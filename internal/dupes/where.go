package dupes

import (
	"path/filepath"
	"runtime"
	"strings"
)

// Roots may lie inside each other, so two copies are compared by where they are
// on the disk and not by root and path.

// at is the absolute path of rel below root, "" for a root there is none of.
func (s *Service) at(root, rel string) string {
	for _, r := range s.Roots.List() {
		if r.Name == root {
			return same(filepath.Join(r.Path, filepath.FromSlash(rel)))
		}
	}
	return ""
}

// same spells a path so that equal places are equal texts.
func same(p string) string {
	if a, err := filepath.Abs(p); err == nil {
		p = a
	}
	if runtime.GOOS == "windows" {
		p = strings.ToLower(p)
	}
	return p
}

// within reports whether p is dir or below it.
func within(p, dir string) bool {
	return p != "" && dir != "" && (p == dir || strings.HasPrefix(p, strings.TrimSuffix(dir, string(filepath.Separator))+string(filepath.Separator)))
}
