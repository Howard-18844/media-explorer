package covers

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIsPV(t *testing.T) {
	for name, want := range map[string]bool{
		"PV.mp4": true, "RJ1_pv2.mp4": true, "【PV】耳かき.mp4": true, "予告編.mp4": true, "PV/a.mp4": true, "Trailer 1.mkv": true, "サンプル動画.mp4": true, "sample.mp4": true, "预告.mp4": true,
		"mpv.mp4": false, "本編.mp4": false, "samples_rate.mp4": true, "resample.mp4": false, "episode.pv": false, "CMYK.mp4": false,
	} {
		if IsPV(name) != want {
			t.Errorf("IsPV(%q) = %v", name, !want)
		}
	}
}

func TestFileName(t *testing.T) {
	for in, want := range map[string]string{
		"a.jpg": "a.jpg", "a.JPEG": "a.jpeg", "../../a.png": "a.jpg", `C:\x\b.jpg`: "b.jpg", ".hidden.jpg": "hidden.jpg", "": "cover.jpg", "a?b:c.jpg": "a_b_c.jpg",
		"con.jpg": "_con.jpg", "x. .jpg": "x.jpg", strings.Repeat("絵", 100) + ".jpg": strings.Repeat("絵", 60) + ".jpg",
	} {
		b, e := fileName(in, []string{"jpg", "jpeg"})
		if b+"."+e != want {
			t.Errorf("%q: %q, want %q", in, b+"."+e, want)
		}
	}
}

func TestSaveIn_NamingFails(t *testing.T) {
	dir := t.TempDir()
	png := "\x89PNG\r\n\x1a\nrest"
	if _, err := SaveIn(dir, "a.png", strings.NewReader(png), func(string) error { return errors.New("no") }); err == nil {
		t.Fatal("no error")
	}
	if l, _ := os.ReadDir(dir); len(l) != 0 {
		t.Fatalf("left behind: %v", l)
	}
	for i, want := range []string{"a.png", "a (2).png", "a (3).png"} {
		if got, err := SaveIn(dir, "a.png", strings.NewReader(png), nil); err != nil || got != want {
			t.Fatalf("%d: %q %v", i, got, err)
		}
	}
	if _, err := SaveIn(filepath.Join(dir, "gone"), "a.png", strings.NewReader(png), nil); err == nil {
		t.Fatal("no error for a missing folder")
	}
}

func TestSet_For(t *testing.T) {
	k := func(rel string) Key { return Key{"m", rel} }
	s := &Set{Chosen: map[Key]Choice{k("a"): {Folder: k("a"), Below: true}, k("a/b"): {Folder: k("a/b")}}}
	yes := func(Choice) bool { return true }
	for rel, want := range map[string]string{"a": "a", "a/b": "a/b", "a/b/c": "a", "a/x": "a", "z": ""} {
		if c, _ := s.For("m", rel, yes); c.Folder.Rel != want {
			t.Errorf("%s: %q", rel, c.Folder.Rel)
		}
	}
	if c, _ := s.For("m", "a/b", func(c Choice) bool { return c.Folder.Rel != "a/b" }); c.Folder.Rel != "a" {
		t.Errorf("a missing file: %q", c.Folder.Rel)
	}
}
