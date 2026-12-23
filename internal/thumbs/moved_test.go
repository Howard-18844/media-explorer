package thumbs

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/media"
)

func TestMoved(t *testing.T) {
	g := &Gen{CacheDir: t.TempDir()}
	was := index.FileRow{Root: "M", Rel: "a/v.mkv", Name: "v.mkv", Kind: media.KindVideo, Size: 5, MTime: 6}
	now := was
	now.Rel = "b/v.mkv"
	for _, p := range []string{g.Path(was, V256), g.failPath(was, Sprite)} {
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	g.Moved(now, was.Rel)
	if !g.Exists(now, V256) || !g.Failed(now, Sprite) || g.Exists(was, V256) || g.Exists(now, V512) {
		t.Fatal("the pictures did not come along")
	}
}
