package thumbs

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"strings"
	"testing"

	"github.com/davidho/media-explorer/internal/media"
)

// shade paints a picture whose brightness runs from lo to hi.
func shade(lo, hi int) image.Image {
	m := image.NewGray(image.Rect(0, 0, 64, 64))
	for y := range 64 {
		for x := range 64 {
			m.SetGray(x, y, color.Gray{Y: uint8(lo + (hi-lo)*x/63)})
		}
	}
	return m
}

func TestPickFrame(t *testing.T) {
	black, white := statsOf(shade(0, 4)), statsOf(shade(250, 255))
	scene, scene2, odd := statsOf(shade(20, 200)), statsOf(shade(30, 210)), statsOf(shade(180, 255))
	cases := []struct {
		name string
		in   []frameStats
		want int
	}{
		{"none", nil, -1},
		{"skips black and white", []frameStats{black, white, scene}, 2},
		{"only flat ones: the least flat", []frameStats{white, black, statsOf(shade(0, 20))}, 2},
	}
	for _, c := range cases {
		if got := pickFrame(c.in); got != c.want {
			t.Errorf("%s: got %d, want %d", c.name, got, c.want)
		}
	}
	if got := pickFrame([]frameStats{odd, scene, scene2, black}); got != 1 && got != 2 {
		t.Errorf("picked the odd one out: %d", got)
	}
}

// The frame that is picked is the one that becomes the thumbnail.
func TestGenerate_VideoUsesPickedFrame(t *testing.T) {
	var used string
	e := setup(t, nil)
	e.fake.Respond = func(name string, args []string) ([]byte, error) {
		out := args[len(args)-1]
		if !strings.HasSuffix(out, ".tmp.png") {
			used = args[3]
			return nil, os.WriteFile(out, []byte("webp"), 0o644)
		}
		m := shade(0, 3) // black, except at the third point
		if hasSeq(args, "-ss", "33.000") {
			m = shade(10, 220)
		}
		var b bytes.Buffer
		if err := png.Encode(&b, m); err != nil {
			return nil, err
		}
		return nil, os.WriteFile(out, b.Bytes(), 0o644)
	}
	f := row("v.mp4", media.KindVideo)
	f.DurationMs = 60000
	old := e.g.base(f, V256, ".webp")
	if err := e.g.Generate(context.Background(), f, V256); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(used, "f2.tmp.png") {
		t.Fatalf("used %q", used)
	}
	// A picture from before the frame was picked is cleaned up.
	if err := os.WriteFile(old, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := e.g.Generate(context.Background(), f, V256); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); err == nil {
		t.Fatal("old thumbnail kept")
	}
}
