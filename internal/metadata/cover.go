package metadata

import (
	"bytes"
	"context"
	"errors"
	"image"
	_ "image/gif" // pictures a folder may have
	_ "image/jpeg"
	_ "image/png"
	"math/bits"
	"regexp"
	"sort"
)

// A cover hash is 64 bits taken from a picture shrunk to 9x8 grey dots:
// whether each dot is brighter than the one to its right. The same picture
// at another size or quality gives (nearly) the same bits.
const (
	sameCover  = 10 // at most this many bits apart: the same picture
	closeCover = 16 // apart, for a work a picture search found already
	maxPixels  = 40_000_000
)

// CoverHash hashes a picture.
func CoverHash(b []byte) (uint64, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return 0, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > maxPixels {
		return 0, errors.New("picture too large")
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return 0, err
	}
	r := img.Bounds()
	w, h := r.Dx(), r.Dy()
	var grey [8][9]float64
	for y := 0; y < 8; y++ {
		for x := 0; x < 9; x++ {
			// The average of up to 8x8 points spread over the cell.
			x0, x1 := r.Min.X+x*w/9, r.Min.X+(x+1)*w/9
			y0, y1 := r.Min.Y+y*h/8, r.Min.Y+(y+1)*h/8
			if x1 <= x0 {
				x1 = x0 + 1
			}
			if y1 <= y0 {
				y1 = y0 + 1
			}
			var sum float64
			var n int
			for i := 0; i < 8; i++ {
				py := y0 + (y1-y0)*i/8
				for j := 0; j < 8; j++ {
					px := x0 + (x1-x0)*j/8
					cr, cg, cb, _ := img.At(px, py).RGBA()
					sum += 0.299*float64(cr) + 0.587*float64(cg) + 0.114*float64(cb)
					n++
				}
			}
			grey[y][x] = sum / float64(n)
		}
	}
	var hash uint64
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			hash <<= 1
			if grey[y][x] > grey[y][x+1] {
				hash |= 1
			}
		}
	}
	return hash, nil
}

// Apart is how many bits two cover hashes differ in.
func Apart(a, b uint64) int { return bits.OnesCount64(a ^ b) }

// mainRe is a search result's small cover; the full one has the same name
// without the size, under /modpub/.
var mainRe = regexp.MustCompile(`^/resize/(.+)_\d+x\d+\.(?:jpg|webp)$`)

// fullCover is the path of the full-size cover of a result's small one.
func fullCover(p string) string {
	if m := mainRe.FindStringSubmatch(p); m != nil {
		return "/modpub/" + m[1] + ".jpg"
	}
	return p
}

// Scored is a result with how far its cover is from the picture (-1: its
// cover could not be compared).
type Scored struct {
	Found
	Apart int `json:"apart"`
}

// maxCompared is how many results' covers are loaded for one picture.
const maxCompared = 8

// CompareCovers loads the covers of the first results and sorts them by how
// close each is to the picture, closest first; the others keep their order
// after them. A site that refuses stops it with ErrRefused.
func (c *Client) CompareCovers(ctx context.Context, pic uint64, list []Found) ([]Scored, error) {
	out := make([]Scored, len(list))
	for i, f := range list {
		out[i] = Scored{f, -1}
		if i >= maxCompared || f.Cover == "" {
			continue
		}
		b, _, err := c.Cover(ctx, fullCover(f.Cover))
		if errors.Is(err, ErrNotFound) && fullCover(f.Cover) != f.Cover {
			b, _, err = c.Cover(ctx, f.Cover)
		}
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if errors.Is(err, ErrRefused) {
				return nil, err
			}
			continue
		}
		if h, err := CoverHash(b); err == nil {
			out[i].Apart = Apart(pic, h)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].Apart, out[j].Apart
		if (a < 0) != (b < 0) {
			return b < 0
		}
		return a >= 0 && a < b
	})
	return out, nil
}
