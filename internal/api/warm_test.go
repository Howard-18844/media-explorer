package api

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWarmSpans(t *testing.T) {
	const size = 1 << 30
	for _, part := range []float64{0, 0.5, 0.9999, 1, 3} {
		for _, p := range warmSpans(size, part) {
			if p.off < 0 || p.n <= 0 || p.off+p.n > size {
				t.Errorf("part %v: %+v leaves the file", part, p)
			}
		}
	}
	if got := warmSpans(size, 0.5); len(got) != 3 || got[2].off != size/2 {
		t.Errorf("middle: %+v", got)
	}
	if got := warmSpans(100, 0.5); len(got) != 1 || got[0] != (span{0, 100}) {
		t.Errorf("small file: %+v", got)
	}
	if warmSpans(0, 0) != nil {
		t.Error("an empty file has nothing to read")
	}
}

func TestWarmFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.mkv")
	if err := os.WriteFile(p, make([]byte, 12<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := warmFile(p, 0.5); err != nil {
		t.Fatal(err)
	}
	if warmFile(p+"x", 0) == nil {
		t.Error("a missing file should fail")
	}
}
