package pathsafe

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/davidho/media-explorer/internal/config"
)

func newRoots(t *testing.T) (Roots, config.Root) {
	t.Helper()
	dir := t.TempDir()
	root := config.Root{Name: "media", Path: dir}
	return New([]config.Root{root}), root
}

func TestSplit_Valid(t *testing.T) {
	r, _ := newRoots(t)
	root, rel, err := r.Split("media/a/b.jpg")
	if err != nil || root.Name != "media" || rel != "a/b.jpg" {
		t.Fatalf("got %v %q %v", root, rel, err)
	}
	_, rel, err = r.Split("media")
	if err != nil || rel != "" {
		t.Fatalf("got %q %v", rel, err)
	}
}

func TestSplit_RejectsTraversal(t *testing.T) {
	r, _ := newRoots(t)
	for _, p := range []string{"media/../etc", "media/a/../../x", "media/./../x", "/etc/passwd", "media/a\x00b"} {
		if _, _, err := r.Split(p); !errors.Is(err, ErrOutsideRoot) {
			t.Errorf("%q: got %v", p, err)
		}
	}
}

func TestSplit_WindowsRejectsBackslash(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("windows only")
	}
	r, root := newRoots(t)
	for _, p := range []string{`media\..\x`, `media/a\b.jpg`, `media/a\..\..\x`} {
		if _, _, err := r.Split(p); !errors.Is(err, ErrOutsideRoot) {
			t.Errorf("%q: got %v", p, err)
		}
	}
	if _, err := r.Abs(root, `a\b.jpg`); !errors.Is(err, ErrOutsideRoot) {
		t.Errorf("Abs: got %v", err)
	}
}

func TestBackslashNameAllowedOffWindows(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("non-windows only")
	}
	r, root := newRoots(t)
	_, rel, err := r.Split(`media/a\b.jpg`)
	if err != nil || rel != `a\b.jpg` {
		t.Fatalf("Split: %q %v", rel, err)
	}
	abs, err := r.Abs(root, rel)
	if err != nil || abs != filepath.Join(root.Path, `a\b.jpg`) {
		t.Fatalf("Abs: %q %v", abs, err)
	}
	if err := os.WriteFile(abs, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(abs); err != nil || string(b) != "x" {
		t.Fatalf("open: %q %v", b, err)
	}
	// A backslash is not a separator here: `a\..\..\x` is one literal name
	// that stays inside the root, while "/"-separated ".." is still refused.
	if _, rel, err := r.Split(`media/a\..\..\x`); err != nil || rel != `a\..\..\x` {
		t.Fatalf("literal name: %q %v", rel, err)
	}
	if abs, err := r.Abs(root, `a\..\..\x`); err != nil || filepath.Dir(abs) != filepath.Clean(root.Path) {
		t.Fatalf("literal Abs: %q %v", abs, err)
	}
	if _, _, err := r.Split(`media/a\b/../../x`); !errors.Is(err, ErrOutsideRoot) {
		t.Errorf("Split dotdot: got %v", err)
	}
	if _, err := r.Abs(root, `a\b/../../x`); !errors.Is(err, ErrOutsideRoot) {
		t.Errorf("Abs dotdot: got %v", err)
	}
}

func TestSplit_UnknownRoot(t *testing.T) {
	r, _ := newRoots(t)
	for _, p := range []string{"nope/x", ""} {
		if _, _, err := r.Split(p); !errors.Is(err, ErrUnknownRoot) {
			t.Errorf("%q: got %v", p, err)
		}
	}
}

func TestSplit_Unicode(t *testing.T) {
	r, _ := newRoots(t)
	_, rel, err := r.Split("media/日本 #1/写真 100%.jpg")
	if err != nil || rel != "日本 #1/写真 100%.jpg" {
		t.Fatalf("got %q %v", rel, err)
	}
}

func symlinkOrSkip(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
}

func TestAbs_SymlinkEscape(t *testing.T) {
	r, root := newRoots(t)
	outside := t.TempDir()
	os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("x"), 0o644)
	os.Mkdir(filepath.Join(root.Path, "real"), 0o755)
	os.WriteFile(filepath.Join(root.Path, "real", "f.txt"), []byte("x"), 0o644)
	symlinkOrSkip(t, outside, filepath.Join(root.Path, "out"))
	symlinkOrSkip(t, filepath.Join(root.Path, "real"), filepath.Join(root.Path, "in"))

	if _, err := r.Abs(root, "out/secret.txt"); !errors.Is(err, ErrOutsideRoot) {
		t.Errorf("escape: got %v", err)
	}
	if _, err := r.Abs(root, "out"); !errors.Is(err, ErrOutsideRoot) {
		t.Errorf("escape dir: got %v", err)
	}
	if _, err := r.Abs(root, "in/f.txt"); err != nil {
		t.Errorf("inside link: %v", err)
	}
}

func TestAbs_NonExistentLeaf(t *testing.T) {
	r, root := newRoots(t)
	os.Mkdir(filepath.Join(root.Path, "dir"), 0o755)
	got, err := r.Abs(root, "dir/new.txt")
	if err != nil || got != filepath.Join(root.Path, "dir", "new.txt") {
		t.Fatalf("got %q %v", got, err)
	}
	if _, err := r.Abs(root, ""); err != nil {
		t.Errorf("root itself: %v", err)
	}
	outside := t.TempDir()
	symlinkOrSkip(t, outside, filepath.Join(root.Path, "out"))
	if _, err := r.Abs(root, "out/new.txt"); !errors.Is(err, ErrOutsideRoot) {
		t.Errorf("got %v", err)
	}
}

func TestAbs_SiblingPrefix(t *testing.T) {
	base := t.TempDir()
	os.Mkdir(filepath.Join(base, "media"), 0o755)
	os.Mkdir(filepath.Join(base, "media2"), 0o755)
	root := config.Root{Name: "media", Path: filepath.Join(base, "media")}
	r := New([]config.Root{root})
	symlinkOrSkip(t, filepath.Join(base, "media2"), filepath.Join(root.Path, "sib"))
	if _, err := r.Abs(root, "sib"); !errors.Is(err, ErrOutsideRoot) {
		t.Errorf("got %v", err)
	}
}

func TestAbs_DanglingSymlink(t *testing.T) {
	r, root := newRoots(t)
	outside := t.TempDir()
	symlinkOrSkip(t, filepath.Join(outside, "created_outside"), filepath.Join(root.Path, "dang"))
	for _, rel := range []string{"dang", "dang/x.jpg"} {
		if _, err := r.Abs(root, rel); !errors.Is(err, ErrOutsideRoot) {
			t.Errorf("%q: got %v", rel, err)
		}
	}
}

func TestAbs_WindowsAliases(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("windows only")
	}
	r, root := newRoots(t)
	for _, rel := range []string{"NUL", "CON", "COM1", "CONIN$", "a/nul.txt", "f.txt:ads", "f.txt.", "f.txt ", "dir./x"} {
		if _, err := r.Abs(root, rel); !errors.Is(err, ErrOutsideRoot) {
			t.Errorf("%q: got %v", rel, err)
		}
	}
}

func TestAbs_LinuxColonAllowed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("non-windows only")
	}
	r, root := newRoots(t)
	if _, err := r.Abs(root, "Movie: Part 1.mkv"); err != nil {
		t.Errorf("got %v", err)
	}
}

func TestList_ConfigOrder(t *testing.T) {
	in := []config.Root{{Name: "b", Path: "/b"}, {Name: "a", Path: "/a"}}
	got := New(in).List()
	if len(got) != 2 || got[0].Name != "b" || got[1].Name != "a" {
		t.Fatalf("got %v", got)
	}
}
