//go:build integration

package thumbs

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/execx"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/media"
	"github.com/davidho/media-explorer/internal/pathsafe"
	"github.com/davidho/media-explorer/internal/probe"
)

// Fixtures are read from ME_FIXTURES (default /fixtures): sample.jpg,
// sample.heic, sample4k.mp4 (4K hevc), art.mp3 (with embedded cover art).
func TestIntegration_RealThumbs(t *testing.T) {
	fx := os.Getenv("ME_FIXTURES")
	if fx == "" {
		fx = "/fixtures"
	}
	r := execx.OS{}
	roots := pathsafe.New([]config.Root{{Name: "fx", Path: fx}})
	g := &Gen{R: r, CacheDir: t.TempDir(), Roots: roots}
	g.VAAPI = DetectVAAPI(context.Background(), r)

	cases := []struct {
		rel   string
		kind  media.Kind
		v     Variant
		width int // 0 = long edge must be <= 256
	}{
		{"sample.jpg", media.KindImage, V256, 0},
		{"sample.heic", media.KindImage, V256, 0},
		{"sample4k.mp4", media.KindVideo, V256, 0},
		{"art.mp3", media.KindAudio, Art256, 0},
		{"sample4k.mp4", media.KindVideo, Sprite, 2560},
	}
	for _, c := range cases {
		t.Run(c.rel+"_"+string(c.v), func(t *testing.T) {
			abs := filepath.Join(fx, c.rel)
			st, err := os.Stat(abs)
			if err != nil {
				if os.Getenv("ME_FIXTURES_OPTIONAL") == "1" {
					t.Skipf("fixture missing: %v", err)
				}
				t.Fatalf("fixture missing (set ME_FIXTURES_OPTIONAL=1 to skip): %v", err)
			}
			f := index.FileRow{ID: 1, Root: "fx", Rel: c.rel, Name: c.rel, Kind: c.kind, Size: st.Size(), MTime: st.ModTime().UnixMilli()}
			if c.kind == media.KindVideo {
				res := probe.Probe(context.Background(), r, abs)
				f.DurationMs = res.DurationMs
			}
			if err := g.Generate(context.Background(), f, c.v); err != nil {
				t.Fatal(err)
			}
			out, err := r.Run(context.Background(), "vipsheader", "-a", g.Path(f, c.v))
			if err != nil {
				t.Fatalf("vipsheader: %v", err)
			}
			ld, err := r.Run(context.Background(), "vipsheader", "-f", "vips-loader", g.Path(f, c.v))
			if err != nil || !strings.Contains(string(ld), "webpload") {
				t.Fatalf("loader %q err %v, want webpload", ld, err)
			}
			w, h := dim(string(out), "width"), dim(string(out), "height")
			if c.width > 0 {
				if w != c.width {
					t.Fatalf("sprite width %d, want %d", w, c.width)
				}
				return
			}
			if w > 256 || h > 256 || w == 0 || h == 0 {
				t.Fatalf("size %dx%d exceeds 256", w, h)
			}
		})
	}
}

// dim extracts "<key>: <n>" from `vipsheader -a` output.
func dim(out, key string) int {
	for _, line := range strings.Split(out, "\n") {
		k, v, ok := strings.Cut(line, ":")
		if ok && strings.TrimSpace(k) == key {
			n, _ := strconv.Atoi(strings.TrimSpace(v))
			return n
		}
	}
	return 0
}
