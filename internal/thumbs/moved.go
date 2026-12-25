package thumbs

import (
	"os"
	"path/filepath"

	"github.com/davidho/media-explorer/internal/index"
)

// Moved keeps the pictures of a file that was renamed or moved: they are
// stored by its path. What can't be kept is made again when it is needed.
func (g *Gen) Moved(f index.FileRow, oldRel string) {
	old := f
	old.Rel, old.Name = oldRel, baseName(oldRel)
	for _, v := range []Variant{V256, V512, V2048, Sprite, Seek, Art256, Art512} {
		for _, p := range [][2]string{{g.Path(old, v), g.Path(f, v)}, {g.failPath(old, v), g.failPath(f, v)}} {
			if _, err := os.Stat(p[0]); err != nil {
				continue
			}
			if err := os.MkdirAll(filepath.Dir(p[1]), 0o755); err == nil {
				_ = os.Rename(p[0], p[1])
			}
		}
	}
}

func baseName(rel string) string { return filepath.Base(filepath.FromSlash(rel)) }
