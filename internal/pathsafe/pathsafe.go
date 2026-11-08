// Package pathsafe turns client-supplied paths into filesystem paths and
// guarantees nothing outside the configured media roots is reachable.
package pathsafe

import (
	"errors"
	"os"
	"path"
	"path/filepath"
	"runtime"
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
	order  []config.Root
}

func New(roots []config.Root) Roots {
	m := make(map[string]config.Root, len(roots))
	for _, r := range roots {
		m[r.Name] = r
	}
	return Roots{byName: m, order: append([]config.Root(nil), roots...)}
}

// List returns the configured roots in configuration order.
func (r Roots) List() []config.Root {
	return append([]config.Root(nil), r.order...)
}

// badChars returns the characters rejected anywhere in a path. A backslash is
// a separator only on Windows; elsewhere it is a legal filename character.
func badChars() string {
	if runtime.GOOS == "windows" {
		return "\\\x00"
	}
	return "\x00"
}

// Split parses "<root>" or "<root>/<rel>" lexically (no filesystem access).
// Only "/" separates segments.
func (r Roots) Split(clientPath string) (config.Root, string, error) {
	if clientPath == "" {
		return config.Root{}, "", ErrUnknownRoot
	}
	if strings.ContainsAny(clientPath, badChars()) || strings.HasPrefix(clientPath, "/") {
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
	if strings.ContainsAny(rel, badChars()) {
		return "", ErrOutsideRoot
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == ".." {
			return "", ErrOutsideRoot
		}
	}
	if rel != "" && !filepath.IsLocal(filepath.FromSlash(rel)) {
		return "", ErrOutsideRoot
	}
	if runtime.GOOS == "windows" {
		for _, seg := range strings.Split(rel, "/") {
			if seg == "" || seg == "." {
				continue
			}
			if strings.Contains(seg, ":") || strings.HasSuffix(seg, ".") || strings.HasSuffix(seg, " ") || reservedWin(seg) {
				return "", ErrOutsideRoot
			}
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
		// Only walk up when the component truly does not exist. A dangling
		// symlink exists (Lstat succeeds) and must not be traversed.
		if _, lerr := os.Lstat(probe); !errors.Is(lerr, os.ErrNotExist) {
			return "", ErrOutsideRoot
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

// reservedWin reports whether seg names a Windows device (CON, NUL.txt, ...).
func reservedWin(seg string) bool {
	base, _, _ := strings.Cut(seg, ".")
	switch u := strings.ToUpper(strings.TrimRight(base, " ")); u {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return true
	default:
		return len(u) == 4 && (strings.HasPrefix(u, "COM") || strings.HasPrefix(u, "LPT")) && u[3] >= '1' && u[3] <= '9'
	}
}
