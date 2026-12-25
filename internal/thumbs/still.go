package thumbs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // what the frames looked at are written as
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ErrNoFrame says that a video has no picture at the time asked for.
var ErrNoFrame = errors.New("no picture there")

// Frame writes the picture of a video at a time (ms) to out as JPEG, exactly
// that one. width bounds it (0: as large as it is); hdr is filters put before,
// for a video of high dynamic range.
func (g *Gen) Frame(ctx context.Context, abs string, at int64, width int, hdr, out string) error {
	// Pictures have no pixels that are not square.
	vf := `scale=trunc(iw*sar/2)*2:ih,setsar=1`
	if width > 0 {
		vf += fmt.Sprintf(`,scale=min(%d\,iw):-2`, width)
	}
	if hdr != "" {
		vf = hdr + "," + vf
	}
	_, err := g.R.Run(ctx, "ffmpeg", "-v", "error", "-ss", strconv.FormatFloat(float64(at)/1000, 'f', 3, 64), "-i", abs,
		"-map", "0:V:0", "-frames:v", "1", "-vf", vf+",format=yuvj420p", "-q:v", "2", "-update", "1", "-y", out)
	if err != nil {
		return fmt.Errorf("ffmpeg: %w", err)
	}
	if st, err := os.Stat(out); err != nil || st.Size() == 0 {
		return ErrNoFrame
	}
	return nil
}

// bestSpots are where BestFrame looks, as parts of the length: not the titles
// at the start, nor the credits.
const bestSpots = 15

// BestFrame finds a time (ms) whose picture makes a good cover: clear, neither
// dark nor empty. Only keyframes are looked at, so it is quick.
func (g *Gen) BestFrame(ctx context.Context, abs string, durationMs int64) (int64, error) {
	if durationMs <= 0 {
		return g.bestEarly(ctx, abs)
	}
	dir, err := os.MkdirTemp("", "me-frame-")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(dir)
	at, outs := make([]string, bestSpots), make([]string, bestSpots)
	for i := range at {
		at[i] = strconv.FormatFloat(float64(durationMs)/1000*(0.06+0.80*float64(i)/(bestSpots-1)), 'f', 3, 64)
		outs[i] = filepath.Join(dir, strconv.Itoa(i)+".jpg")
	}
	err = g.keyFrames(ctx, abs, at, "scale=320:-2,format=yuvj420p", outs)
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	best, top, exact := -1, math.Inf(-1), int64(-1)
	for i, p := range outs {
		if s, ok := scoreFile(p); ok && s > top {
			best, top = i, s
		}
	}
	if top < 0 {
		// Only dark or empty ones, as of a clip with one keyframe: a few exact
		// spots, which takes longer.
		for i := 1; i < bestSpots; i += 3 {
			p := filepath.Join(dir, "x"+strconv.Itoa(i)+".jpg")
			ms := int64(float64(durationMs) * (0.06 + 0.80*float64(i)/(bestSpots-1)))
			if g.Frame(ctx, abs, ms, 320, "", p) != nil {
				continue
			}
			if s, ok := scoreFile(p); ok && s > top {
				best, top, exact = i, s, ms
			}
		}
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
	}
	if best < 0 {
		if err == nil {
			err = ErrNoFrame
		}
		return 0, err
	}
	if exact >= 0 {
		return exact, nil
	}
	spot, _ := strconv.ParseFloat(at[best], 64)
	return g.keyTime(ctx, abs, spot), nil
}

// bestEarly is BestFrame for a video that does not say how long it is.
func (g *Gen) bestEarly(ctx context.Context, abs string) (int64, error) {
	dir, err := os.MkdirTemp("", "me-frame-")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(dir)
	best, top := int64(0), math.Inf(-1)
	for _, ms := range []int64{0, 2_000, 8_000, 20_000, 45_000} {
		p := filepath.Join(dir, strconv.FormatInt(ms, 10)+".jpg")
		if g.Frame(ctx, abs, ms, 320, "", p) != nil {
			if ctx.Err() != nil {
				return 0, ctx.Err()
			}
			break // past its end
		}
		if s, ok := scoreFile(p); ok && s > top {
			best, top = ms, s
		}
	}
	return best, nil
}

// keyTime is when the keyframe that keyFrames shows for a spot (s) really is,
// in ms; the spot itself when that can't be told.
func (g *Gen) keyTime(ctx context.Context, abs string, spot float64) int64 {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	here := int64(spot * 1000)
	// Unlike a seek, an interval counts by the file's own clock, which need not start at 0.
	b, err := g.R.Run(ctx, "ffprobe", "-v", "error", "-show_entries", "format=start_time", "-of", "csv=p=0", abs)
	if err != nil {
		return here
	}
	start, _ := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
	b, err = g.R.Run(ctx, "ffprobe", "-v", "error", "-select_streams", "V:0", "-skip_frame", "nokey",
		"-read_intervals", strconv.FormatFloat(start+spot, 'f', 3, 64)+"%+#1", "-show_entries", "frame=pts_time", "-of", "json", abs)
	var out struct {
		Frames []struct {
			At string `json:"pts_time"`
		} `json:"frames"`
	}
	if err != nil || json.Unmarshal(b, &out) != nil || len(out.Frames) == 0 {
		return here
	}
	t, err := strconv.ParseFloat(out.Frames[0].At, 64)
	if err != nil {
		return here
	}
	// Rounded down: a frame counts from its time on.
	if ms := int64(math.Floor((t - start) * 1000)); ms >= 0 && ms <= here+1000 {
		return ms
	}
	return here
}

func scoreFile(p string) (float64, bool) {
	f, err := os.Open(p)
	if err != nil {
		return 0, false
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return 0, false
	}
	return score(img), true
}

// score says how good a cover a picture makes: detail and contrast and colour
// count for it, being near black or white against it.
func score(img image.Image) float64 {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 3 || h < 3 {
		return math.Inf(-1)
	}
	light := make([]float64, w*h)
	var sum, square, colour float64
	for y := range h {
		for x := range w {
			r, g, bl, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			rf, gf, bf := float64(r)/65535, float64(g)/65535, float64(bl)/65535
			l := 0.299*rf + 0.587*gf + 0.114*bf
			light[y*w+x] = l
			sum += l
			square += l * l
			colour += max(rf, gf, bf) - min(rf, gf, bf)
		}
	}
	n := float64(w * h)
	mean := sum / n
	contrast := math.Sqrt(max(0, square/n-mean*mean))
	var edges float64
	for y := 1; y < h-1; y++ {
		for x := 1; x < w-1; x++ {
			i := y*w + x
			edges += math.Abs(4*light[i] - light[i-1] - light[i+1] - light[i-w] - light[i+w])
		}
	}
	sharp := edges / float64((w-2)*(h-2))
	s := 2*min(contrast, 0.25)/0.25 + 1.5*min(sharp, 0.12)/0.12 + min(colour/n, 0.3)/0.3
	if mean < 0.2 { // a dark scene, down to a black one
		s -= 4 * (0.2 - mean) / 0.2
	}
	if mean > 0.85 {
		s -= 4 * (mean - 0.85) / 0.15
	}
	if contrast < 0.04 { // one colour all over
		s -= 4
	}
	return s
}
