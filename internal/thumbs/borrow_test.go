package thumbs

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/davidho/media-explorer/internal/media"
)

// greyOf is the grey of picture i.
func greyOf(i int) uint8 { return uint8(40 + i%200) }

func grey(img *image.Gray, r image.Rectangle, v uint8) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			img.SetGray(x, y, color.Gray{Y: v})
		}
	}
}

func jpg(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// jellyfin writes n pictures as Jellyfin does.
func jellyfin(t *testing.T, dir string, n int) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for s := 0; s*100 < n; s++ {
		img := image.NewGray(image.Rect(0, 0, 3200, 1800))
		for i := s * 100; i < min(n, s*100+100); i++ {
			grey(img, image.Rect(i%10*320, i%100/10*180, i%10*320+320, i%100/10*180+180), greyOf(i))
		}
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%d.jpg", s)), jpg(t, img), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestBorrowed(t *testing.T) {
	var sheet image.Image
	e := setup(t, func(name string, args []string) ([]byte, error) {
		if name == "vips" && args[0] == "copy" {
			b, err := os.ReadFile(args[1])
			if err != nil {
				t.Error(err)
			}
			if sheet, err = png.Decode(bytes.NewReader(b)); err != nil {
				t.Error(err)
			}
		}
		return nil, nil
	})
	f := row("Film.v1.mkv", media.KindVideo)
	f.DurationMs = 1_460_930
	// at is the picture that shows as number i of the sheet made last.
	at := func(i, across, w, h int) int {
		r, _, _, _ := sheet.At(i%across*w+w/2, i/across*h+h/2).RGBA()
		return int(r>>8) - 40
	}
	make := func(v Variant) (own bool) {
		t.Helper()
		sheet = nil
		if err := e.g.Generate(context.Background(), f, v); err != nil {
			t.Fatal(err)
		}
		return sheet == nil
	}
	near := func(got, want int) bool { return got >= want-1 && got <= want+1 }

	dir := filepath.Join(e.dir, "Film.v1.trickplay")
	jellyfin(t, filepath.Join(dir, "320 - 10x10"), 147)
	if make(Seek) || sheet.Bounds() != image.Rect(0, 0, 1600, 900) {
		t.Fatal("not taken from Jellyfin's")
	}
	for _, i := range []int{0, 37, 68, 69, 99} { // 100 pictures of 147
		if got, want := at(i, 10, 160, 90), int(float64(i)*1.46+0.73+0.5); !near(got, want) {
			t.Fatal(i, got, want)
		}
	}
	if make(Sprite) || sheet.Bounds() != image.Rect(0, 0, 2560, 144) || !near(at(9, 10, 256, 144), 139) {
		t.Fatal("hover pictures", sheet)
	}
	left, _ := filepath.Glob(filepath.Join(e.g.CacheDir, "*", "*.loan.png"))
	if len(left) != 0 {
		t.Fatal(left)
	}
	// Those of another cut are not of this video, nor are damaged ones.
	f.DurationMs = 3_600_000
	if !make(Seek) {
		t.Fatal("of a video of another length")
	}
	f.DurationMs = 1_460_930
	os.WriteFile(filepath.Join(dir, "320 - 10x10", "1.jpg"), []byte("no picture"), 0o644)
	if !make(Seek) {
		t.Fatal("damaged")
	}
	os.RemoveAll(dir)
	if !make(Seek) {
		t.Fatal("there are none")
	}

	// Emby's.
	var b, pics bytes.Buffer
	b.WriteString("\x89BIF\r\n\x1a\n")
	put := func(v ...uint32) {
		for _, x := range v {
			binary.Write(&b, binary.LittleEndian, x)
		}
	}
	put(0, 147, 1000)
	b.Write(bytes.Repeat([]byte{0}, 44))
	for i := range 147 {
		put(uint32(i*10), uint32(64+8*148+pics.Len()))
		img := image.NewGray(image.Rect(0, 0, 320, 180))
		grey(img, img.Bounds(), greyOf(i))
		pics.Write(jpg(t, img))
	}
	put(0xffffffff, uint32(64+8*148+pics.Len()))
	b.Write(pics.Bytes())
	name := filepath.Join(e.dir, "Film.v1-320-10.bif")
	if err := os.WriteFile(name, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if make(Seek) || !near(at(99, 10, 160, 90), 145) || !near(at(0, 10, 160, 90), 1) {
		t.Fatal("not taken from Emby's")
	}
	os.WriteFile(name, b.Bytes()[:300], 0o644)
	if !make(Seek) {
		t.Fatal("cut off")
	}
}

func TestSpacing(t *testing.T) {
	for _, c := range []struct {
		n    int
		ms   int64
		want int64
	}{{147, 1_460_930, 10_000}, {900, 9_000_000, 10_000}, {292, 1_460_000, 5000}, {3, 31_000, 10_000}, {870, 9_000_000, 10_000}, {100, 9_000_000, 0}} {
		if got := spacing(c.n, c.ms); got != c.want {
			t.Error(strings.TrimSpace(fmt.Sprint(c)), got)
		}
	}
}
