package thumbs

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/davidho/media-explorer/internal/index"
)

// Jellyfin and Emby may have put pictures for their own seek bar beside a
// video: Jellyfin sheets of them in "Film.trickplay/320 - 10x10/0.jpg", Emby
// one "Film-320-10.bif". Taking ours from those costs no seek into the video.

// errNoLoan: there are none beside the video, or they are not of it.
var errNoLoan = errors.New("no pictures of another program")

const (
	loanFile   = 256 << 20 // bytes, of one file at most
	loanSheet  = 64 << 20
	loanPixels = 80_000_000
)

// loan is the pictures of another program: n of them, one every `every` ms,
// the first at 0.
type loan struct {
	n     int
	every int64
	// frame gives picture i and where in it that is.
	frame func(i int) (image.Image, image.Rectangle, error)
	done  func()
}

// borrowed writes a sheet of n pictures, `across` in a row and width wide,
// where at tells the time (ms) of each.
func (g *Gen) borrowed(ctx context.Context, f index.FileRow, abs, tmp string, n, across, width int, at func(i int) float64) error {
	if f.DurationMs <= 0 {
		return errNoLoan
	}
	stem := strings.TrimSuffix(abs, filepath.Ext(abs))
	l, err := tiles(stem+".trickplay", width, f.DurationMs)
	if err != nil {
		if l, err = bif(stem, width, f.DurationMs); err != nil {
			return errNoLoan
		}
	}
	defer l.done()
	var out *image.RGBA
	height := 0
	for i := range n {
		if err := ctx.Err(); err != nil {
			return err
		}
		k := min(l.n-1, max(0, int(math.Round(at(i)/float64(l.every)))))
		img, from, err := l.frame(k)
		if err != nil {
			return err
		}
		if out == nil {
			if from.Dx() < 2 || from.Dy() < 2 || from.Dy() > 8*from.Dx() {
				return errNoLoan
			}
			height = max(2, int(math.Round(float64(width)*float64(from.Dy())/float64(from.Dx())/2))*2)
			out = image.NewRGBA(image.Rect(0, 0, width*min(n, across), height*((n+across-1)/across)))
		}
		x, y := i%across*width, i/across*height
		shrinkInto(out, image.Rect(x, y, x+width, y+height), img, from)
	}
	sheet := strings.TrimSuffix(tmp, tmpExt) + ".loan.png"
	defer os.Remove(sheet)
	w, err := os.Create(sheet)
	if err != nil {
		return err
	}
	err = (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(w, out)
	if cerr := w.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	_, err = g.R.Run(ctx, "vips", "copy", sheet, tmp+quality)
	return err
}

// shrinkInto draws part `from` of src into part `to` of dst, each pixel the
// mean of those it stands for.
func shrinkInto(dst *image.RGBA, to image.Rectangle, src image.Image, from image.Rectangle) {
	for y := range to.Dy() {
		y0 := from.Min.Y + y*from.Dy()/to.Dy()
		y1 := max(y0+1, from.Min.Y+(y+1)*from.Dy()/to.Dy())
		for x := range to.Dx() {
			x0 := from.Min.X + x*from.Dx()/to.Dx()
			x1 := max(x0+1, from.Min.X+(x+1)*from.Dx()/to.Dx())
			var r, g, b, n uint32
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					cr, cg, cb, _ := src.At(sx, sy).RGBA()
					r, g, b, n = r+cr>>8, g+cg>>8, b+cb>>8, n+1
				}
			}
			i := dst.PixOffset(to.Min.X+x, to.Min.Y+y)
			dst.Pix[i], dst.Pix[i+1], dst.Pix[i+2], dst.Pix[i+3] = uint8(r/n), uint8(g/n), uint8(b/n), 255
		}
	}
}

// readPlain reads a plain file: no link leads elsewhere.
func readPlain(path string, most int64) ([]byte, error) {
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() > most {
		return nil, errNoLoan
	}
	return os.ReadFile(path)
}

func decodeJPEG(b []byte) (image.Image, error) {
	c, err := jpeg.DecodeConfig(bytes.NewReader(b))
	if err != nil || c.Width*c.Height > loanPixels {
		return nil, errNoLoan
	}
	return jpeg.Decode(bytes.NewReader(b))
}

// ---- Jellyfin ----

var tilesRe = regexp.MustCompile(`^(\d{2,4}) - (\d{1,2})x(\d{1,2})$`)

// better: which of two widths is of more use, the smallest that is large enough.
func better(have, now, want int) bool {
	if have < want {
		return now > have
	}
	return now >= want && now < have
}

func tiles(dir string, width int, durationMs int64) (*loan, error) {
	st, err := os.Lstat(dir)
	if err != nil || !st.IsDir() {
		return nil, errNoLoan
	}
	kids, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	name, wide, cols, rows := "", 0, 0, 0
	for _, k := range kids {
		m := tilesRe.FindStringSubmatch(k.Name())
		if m == nil || !k.IsDir() {
			continue
		}
		w, _ := strconv.Atoi(m[1])
		c, _ := strconv.Atoi(m[2])
		r, _ := strconv.Atoi(m[3])
		if c > 0 && r > 0 && better(wide, w, width) {
			name, wide, cols, rows = k.Name(), w, c, r
		}
	}
	if name == "" {
		return nil, errNoLoan
	}
	sheets := 0
	for ; ; sheets++ {
		if st, err := os.Lstat(filepath.Join(dir, name, strconv.Itoa(sheets)+".jpg")); err != nil || !st.Mode().IsRegular() {
			break
		}
	}
	if sheets == 0 {
		return nil, errNoLoan
	}
	var img image.Image
	open := -1
	per := cols * rows
	l := &loan{done: func() {}}
	l.frame = func(i int) (image.Image, image.Rectangle, error) {
		if at := i / per; at != open {
			b, err := readPlain(filepath.Join(dir, name, strconv.Itoa(at)+".jpg"), loanSheet)
			if err != nil {
				return nil, image.Rectangle{}, err
			}
			if img, err = decodeJPEG(b); err != nil {
				open = -1
				return nil, image.Rectangle{}, err
			}
			open = at
		}
		w, h := img.Bounds().Dx()/cols, img.Bounds().Dy()/rows
		p := img.Bounds().Min.Add(image.Pt(i%per%cols*w, i%per/cols*h))
		return img, image.Rectangle{Min: p, Max: p.Add(image.Pt(w, h))}, nil
	}
	// Nothing says how far apart they are: how many there are does. What is
	// left empty of the last sheet is black.
	last := per - 1
	for ; last > 0; last-- {
		img, r, err := l.frame((sheets-1)*per + last)
		if err != nil {
			return nil, err
		}
		if !black(img, r) {
			break
		}
	}
	l.n = (sheets-1)*per + last + 1
	if l.every = spacing(l.n, durationMs); l.every == 0 {
		return nil, errNoLoan
	}
	return l, nil
}

// spacing is the time (ms) between n pictures that go over a whole video; 0
// when they can't be of it. Ten seconds is what Jellyfin does unless told
// otherwise. A video may end in black, which counts as empty.
func spacing(n int, durationMs int64) int64 {
	best, off := int64(0), math.Inf(1)
	for _, every := range []int64{10_000, 1000, 2000, 3000, 4000, 5000, 6000, 8000, 12_000, 15_000, 20_000, 30_000, 60_000} {
		want := float64(durationMs) / float64(every)
		if d := math.Abs(want - float64(n)); d <= max(2, want*0.05) && (best == 0 || d < off && best != 10_000) {
			best, off = every, d
		}
	}
	return best
}

func black(img image.Image, r image.Rectangle) bool {
	for y := r.Min.Y + 1; y < r.Max.Y; y += max(1, r.Dy()/16) {
		for x := r.Min.X + 1; x < r.Max.X; x += max(1, r.Dx()/16) {
			if cr, cg, cb, _ := img.At(x, y).RGBA(); max(cr, cg, cb)>>8 > 12 {
				return false
			}
		}
	}
	return true
}

// ---- Emby ----

var bifMagic = []byte("\x89BIF\r\n\x1a\n")

func bif(stem string, width int, durationMs int64) (*loan, error) {
	dir, base := filepath.Split(stem)
	kids, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	path, wide := "", 0
	for _, k := range kids {
		rest, ok := strings.CutPrefix(k.Name(), base+"-")
		if rest, ok = cutFold(rest, ".bif", ok); !ok || !k.Type().IsRegular() {
			continue
		}
		size, _, _ := strings.Cut(rest, "-") // "320-10": the width, and the seconds between two
		if w, err := strconv.Atoi(size); err == nil && w > 0 && better(wide, w, width) {
			path, wide = filepath.Join(dir, k.Name()), w
		}
	}
	if path == "" {
		return nil, errNoLoan
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	l, err := readBIF(f, durationMs)
	if err != nil {
		f.Close()
		return nil, err
	}
	l.done = func() { f.Close() }
	return l, nil
}

func cutFold(s, suffix string, ok bool) (string, bool) {
	if !ok || len(s) < len(suffix) || !strings.EqualFold(s[len(s)-len(suffix):], suffix) {
		return s, false
	}
	return s[:len(s)-len(suffix)], true
}

func readBIF(f *os.File, durationMs int64) (*loan, error) {
	st, err := f.Stat()
	if err != nil || st.Size() > loanFile {
		return nil, errNoLoan
	}
	head := make([]byte, 64)
	if _, err := io.ReadFull(f, head); err != nil || !bytes.HasPrefix(head, bifMagic) {
		return nil, errNoLoan
	}
	n, unit := int(binary.LittleEndian.Uint32(head[12:])), int64(binary.LittleEndian.Uint32(head[16:]))
	if unit == 0 {
		unit = 1000
	}
	if n < 2 || n > 100_000 {
		return nil, errNoLoan
	}
	list := make([]byte, 8*(n+1))
	if _, err := io.ReadFull(f, list); err != nil {
		return nil, errNoLoan
	}
	at := func(i, part int) int64 { return int64(binary.LittleEndian.Uint32(list[8*i+4*part:])) }
	l := &loan{n: n, every: (at(n-1, 0) - at(0, 0)) * unit / int64(n-1)}
	if l.every <= 0 || math.Abs(float64(l.every*int64(n)-durationMs)) > max(2*float64(l.every), float64(durationMs)*0.05) {
		return nil, errNoLoan
	}
	l.frame = func(i int) (image.Image, image.Rectangle, error) {
		from, to := at(i, 1), at(i+1, 1)
		if from < 64 || to <= from || to-from > loanSheet || to > st.Size() {
			return nil, image.Rectangle{}, errNoLoan
		}
		b := make([]byte, to-from)
		if _, err := f.ReadAt(b, from); err != nil {
			return nil, image.Rectangle{}, err
		}
		img, err := decodeJPEG(b)
		if err != nil {
			return nil, image.Rectangle{}, err
		}
		return img, img.Bounds(), nil
	}
	return l, nil
}
