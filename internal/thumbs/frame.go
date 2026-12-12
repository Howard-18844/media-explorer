package thumbs

import (
	"context"
	"fmt"
	"image"
	_ "image/png" // frames are grabbed as PNG
	"math"
	"os"
	"path/filepath"

	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/media"
)

// frameRev is in the cache name (and URL) of video thumbnails. Raise it when
// the way a frame is picked changes, so old pictures are made again.
const frameRev = "2"

// FrameRev is the revision to put in the URL of f's thumbnail ("" when f is
// not a video whose frame is picked).
func FrameRev(f index.FileRow) string {
	if f.Kind != media.KindVideo || isCover(f.Name) {
		return ""
	}
	return frameRev
}

// frameAt are the points of a video looked at for its thumbnail. The start
// and end are left out: logos, warnings and credits.
var frameAt = []float64{0.15, 0.35, 0.55, 0.75}

const (
	lumaBins  = 16
	minSpread = 12 // a frame with less contrast (0-255) is black, white or a fade
)

// frameStats is what picking compares: how the brightness is spread.
type frameStats struct {
	hist   [lumaBins]float64
	spread float64 // standard deviation of the brightness, 0-255
}

func statsOf(img image.Image) frameStats {
	var s frameStats
	var sum, sq, n float64
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y += 2 {
		for x := b.Min.X; x < b.Max.X; x += 2 {
			r, g, bl, _ := img.At(x, y).RGBA()
			l := (299*float64(r) + 587*float64(g) + 114*float64(bl)) / 1000 / 257
			s.hist[min(lumaBins-1, int(l*lumaBins/256))]++
			sum += l
			sq += l * l
			n++
		}
	}
	if n == 0 {
		return s
	}
	for i := range s.hist {
		s.hist[i] /= n
	}
	s.spread = math.Sqrt(max(0, sq/n-(sum/n)*(sum/n)))
	return s
}

// pickFrame returns the index of the frame that stands best for the video:
// black and flat ones are out, and of the rest the one most like the average
// of them, with a small bonus for contrast. With only flat frames it is the
// least flat one; with none it is -1.
func pickFrame(fs []frameStats) int {
	var mean [lumaBins]float64
	good := 0
	for _, f := range fs {
		if f.spread >= minSpread {
			good++
			for i, v := range f.hist {
				mean[i] += v
			}
		}
	}
	best, bestScore := -1, math.Inf(-1)
	for i, f := range fs {
		score := f.spread
		if good > 0 {
			if f.spread < minSpread {
				continue
			}
			score = min(f.spread, 64) / 128
			for j, v := range f.hist {
				score -= math.Abs(v - mean[j]/float64(good))
			}
		}
		if score > bestScore {
			best, bestScore = i, score
		}
	}
	return best
}

// videoFrame writes the thumbnail of a video to tmp from its best frame.
func (g *Gen) videoFrame(ctx context.Context, f index.FileRow, abs string, n int, dir, tmp string) error {
	if f.DurationMs <= 0 || isCover(f.Name) {
		return g.ffmpeg(ctx, "0", abs, scaleExpr(n), webpOut, tmp)
	}
	work, err := os.MkdirTemp(dir, "frame.tmp.")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	var paths []string
	var stats []frameStats
	var lastErr error
	for i, at := range frameAt {
		p := filepath.Join(work, fmt.Sprintf("f%d.tmp.png", i))
		if err := g.ffmpeg(ctx, seekFor(f, at), abs, scaleExpr(n), nil, p); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			lastErr = err
			continue // a damaged spot: the others may do
		}
		file, err := os.Open(p)
		if err != nil {
			continue // past the last frame: ffmpeg succeeds but writes nothing
		}
		img, _, err := image.Decode(file)
		file.Close()
		if err != nil {
			continue
		}
		paths, stats = append(paths, p), append(stats, statsOf(img))
	}
	i := pickFrame(stats)
	if i < 0 {
		if lastErr != nil {
			return lastErr
		}
		return g.ffmpeg(ctx, "0", abs, scaleExpr(n), webpOut, tmp) // nothing usable: the first frame
	}
	args := append([]string{"-v", "error", "-i", paths[i], "-frames:v", "1"}, webpOut...)
	if _, err := g.R.Run(ctx, "ffmpeg", append(args, "-y", tmp)...); err != nil {
		return fmt.Errorf("ffmpeg: %w", err)
	}
	return nil
}
