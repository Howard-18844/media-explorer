package volumes

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/davidho/media-explorer/internal/config"
)

// A root set up inside a Delete folder is in Delete too.
func TestInTrash_RootInside(t *testing.T) {
	top := t.TempDir()
	in := filepath.Join(top, "Delete", "music")
	if err := os.MkdirAll(in, 0o755); err != nil {
		t.Fatal(err)
	}
	root := config.Root{Name: "In", Path: in}
	if InTrash(root, "a.mp3") {
		t.Fatal("a folder without the mark is the user's own")
	}
	if err := os.WriteFile(filepath.Join(top, "Delete", TrashMark), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"", "a.mp3", "x/a.mp3"} {
		if !InTrash(root, rel) {
			t.Errorf("%q is in Delete", rel)
		}
	}
	if InTrash(config.Root{Name: "Top", Path: top}, "a.mp3") {
		t.Error("beside it is not")
	}
}
