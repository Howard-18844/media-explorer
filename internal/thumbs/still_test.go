package thumbs

import (
	"context"
	"image"
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/davidho/media-explorer/internal/execx"
)

func TestScore(t *testing.T) {
	pic := func(at func(x, y int) color.Color) image.Image {
		m := image.NewRGBA(image.Rect(0, 0, 64, 48))
		for y := range 48 {
			for x := range 64 {
				m.Set(x, y, at(x, y))
			}
		}
		return m
	}
	one := func(c color.Color) image.Image { return pic(func(int, int) color.Color { return c }) }
	scene := pic(func(x, y int) color.Color { return color.RGBA{uint8(x * 4), uint8(y * 5), uint8((x*y)%7*30 + 20), 255} })
	dim := pic(func(x, y int) color.Color { return color.RGBA{uint8(x / 3), uint8(y / 3), 8, 255} })
	for name, bad := range map[string]image.Image{"black": one(color.Black), "white": one(color.White), "red": one(color.RGBA{200, 0, 0, 255}), "dim": dim} {
		if score(bad) >= score(scene) {
			t.Errorf("%s: %v, the scene %v", name, score(bad), score(scene))
		}
	}
}

// The picture offered is the one that is saved: its time is that of a keyframe.
func TestBestFrame_Real(t *testing.T) {
	for _, p := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(p); err != nil {
			t.Skip(p + " is not here")
		}
	}
	dir := t.TempDir()
	v := filepath.Join(dir, "v.mp4")
	// Black but for 8 to 12 s.
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=black:s=320x180:r=25:d=8", "-f", "lavfi", "-i", "testsrc2=s=320x180:r=25:d=4",
		"-f", "lavfi", "-i", "color=black:s=320x180:r=25:d=8", "-filter_complex", "[0][1][2]concat=n=3", "-c:v", "mpeg4", "-g", "25", "-y", v).CombinedOutput(); err != nil {
		t.Skipf("no test video: %s", out)
	}
	g := &Gen{R: execx.OS{}}
	ctx := context.Background()
	at, err := g.BestFrame(ctx, v, 20_000)
	if err != nil || at < 8000 || at >= 12000 || at%1000 > 1 && at%1000 < 999 {
		t.Fatal(at, err)
	}
	if early, err := g.BestFrame(ctx, v, 0); err != nil || early != 8000 {
		t.Fatal("length not known:", early, err)
	}
	// A clock that does not start at 0, and pixels that are not square.
	ts := filepath.Join(dir, "v.ts")
	if out, err := exec.Command("ffmpeg", "-v", "error", "-i", v, "-vf", "setsar=2", "-c:v", "mpeg4", "-g", "25", "-output_ts_offset", "1000", "-y", ts).CombinedOutput(); err != nil {
		t.Fatalf("%s", out)
	}
	if at, err := g.BestFrame(ctx, ts, 20_000); err != nil || at < 7900 || at >= 12000 {
		t.Fatal(at, err)
	}
	for width, want := range map[int]image.Point{0: {640, 180}, 320: {320, 90}} {
		p := filepath.Join(dir, "sar.jpg")
		if err := g.Frame(ctx, ts, 9000, width, "", p); err != nil {
			t.Fatal(err)
		}
		f, _ := os.Open(p)
		cfg, _, err := image.DecodeConfig(f)
		f.Close()
		if err != nil || cfg.Width != want.X || cfg.Height != want.Y {
			t.Fatal(width, cfg, err)
		}
	}
	pic := filepath.Join(dir, "a.jpg")
	if err := g.Frame(ctx, v, at, 0, "", pic); err != nil {
		t.Fatal(err)
	}
	if s, ok := scoreFile(pic); !ok || s < 1 {
		t.Fatal(s, ok)
	}
	if err := g.Frame(ctx, v, 3000, 160, "", pic); err != nil {
		t.Fatal(err)
	}
	if s, _ := scoreFile(pic); s > 0 {
		t.Fatal("not the black one", s)
	}
	if err := g.Frame(ctx, v, 60_000, 0, "", filepath.Join(dir, "b.jpg")); err == nil {
		t.Fatal("a picture after the end")
	}
}
