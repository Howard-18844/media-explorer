package api

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/davidho/media-explorer/internal/index"
)

// openRow opens the file of a row for reading, never outside its root. On
// failure it returns an HTTP status and what to say.
func (s *server) openRow(row index.FileRow) (*os.File, os.FileInfo, int, string) {
	root, _, err := s.Roots.Split(row.Root)
	if err != nil {
		return nil, nil, http.StatusForbidden, "forbidden"
	}
	abs, err := s.Roots.Abs(root, row.Rel)
	if err != nil {
		return nil, nil, http.StatusForbidden, "forbidden"
	}
	// Open inside the evaluated root so a symlink swapped in after the
	// pathsafe check cannot escape it.
	evalRoot, err := filepath.EvalSymlinks(root.Path)
	if err != nil {
		return nil, nil, http.StatusNotFound, "not found"
	}
	rootFS, err := os.OpenRoot(evalRoot)
	if err != nil {
		return nil, nil, http.StatusNotFound, "not found"
	}
	defer rootFS.Close()
	// Open the symlink-resolved path relative to the root: in-root symlinks
	// (even absolute ones, which os.Root alone rejects) keep working, while a
	// symlink swapped in after this point still cannot escape the root.
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, nil, http.StatusNotFound, "not found"
	}
	relOS, err := filepath.Rel(evalRoot, resolved)
	if err != nil {
		return nil, nil, http.StatusForbidden, "forbidden"
	}
	f, err := rootFS.Open(relOS)
	if err != nil {
		if strings.Contains(err.Error(), "escapes") {
			return nil, nil, http.StatusForbidden, "forbidden"
		}
		return nil, nil, http.StatusNotFound, "not found"
	}
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		f.Close()
		return nil, nil, http.StatusNotFound, "not found"
	}
	return f, st, 0, ""
}
