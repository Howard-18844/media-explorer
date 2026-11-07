// Package pathsafe turns client-supplied paths into filesystem paths and
// guarantees nothing outside the configured media roots is reachable.
package pathsafe

import (
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/davidho/media-explorer/internal/config"
)

var (
	ErrOutsideRoot = errors.New("path escapes media root")
	ErrUnknownRoot = errors.New("unknown media root")
)

// Roots resolves client paths against configured roots by name.
type Roots struct {
	byName map[string]config.Root
}

func New(roots []config.Root) Roots {
	m := make(map[string]config.Root, len(roots))
	for _, r := range roots {
		m[r.Name] = r
	}
	return Roots{byName: m}
}

// Split parses "<root>" or "<root>/<rel>" lexically (no filesystem access).
func (r Roots) Split(clientPath string) (config.Root, string, error) {
	if clientPath == "" {
		return config.Root{}, "", ErrUnknownRoot
	}
	if strings.ContainsAny(clientPath, "\\\x00") || strings.HasPrefix(clientPath, "/") {
		return config.Root{}, "", ErrOutsideRoot
	}
	name, rest, _ := strings.Cut(clientPath, "/")
	if name == ".." {
		return config.Root{}, "", ErrOutsideRoot
	}
	root, ok := r.byName[name]
	if !ok {
		return config.Root{}, "", ErrUnknownRoot
	}
	if rest == "" {
		return root, "", nil
	}
	clean := path.Clean(rest)
	if clean == ".." || strings.HasPrefix(clean, "../") || path.IsAbs(clean) {
		return config.Root{}, "", ErrOutsideRoot
	}
	if clean == "." {
		clean = ""
	}
	return root, clean, nil
}

// Abs returns the absolute OS path for rel under root, rejecting any result
// whose symlink-resolved location is outside the resolved root.
func (r Roots) Abs(root config.Root, rel string) (string, error) {
	if strings.ContainsRune(rel, 0) || strings.Contains(rel, "\\") {
		return "", ErrOutsideRoot
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == ".." {
			return "", ErrOutsideRoot
		}
	}
	evalRoot, err := filepath.EvalSymlinks(root.Path)
	if err != nil {
		return "", err
	}
	joined := filepath.Join(root.Path, filepath.FromSlash(rel))

	// Resolve the nearest existing ancestor (the target itself if present).
	probe := joined
	for {
		evaled, err := filepath.EvalSymlinks(probe)
		if err == nil {
			if !within(evalRoot, evaled) {
				return "", ErrOutsideRoot
			}
			return joined, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			return "", ErrOutsideRoot
		}
		probe = parent
	}
}

func within(root, p string) bool {
	if p == root {
		return true
	}
	prefix := root
	if !strings.HasSuffix(prefix, string(filepath.Separator)) {
		prefix += string(filepath.Separator)
	}
	return strings.HasPrefix(p, prefix)
}
