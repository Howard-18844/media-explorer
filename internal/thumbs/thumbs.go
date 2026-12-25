// Package thumbs generates the WebP thumbnails, hover sprites, embedded cover
// art and HEIC/RAW previews, all through external tools behind execx.Runner.
package thumbs

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/davidho/media-explorer/internal/events"
	"github.com/davidho/media-explorer/internal/execx"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/jobs"
	"github.com/davidho/media-explorer/internal/media"
	"github.com/davidho/media-explorer/internal/pathsafe"
)

// Variant names one generated artifact of a file.
type Variant string

const (
	V256   Variant = "256"
	V512   Variant = "512"
	V2048  Variant = "2048"
	Sprite Variant = "sprite"
	Art256 Variant = "art256"
	Art512 Variant = "art512"

	// Seek is the sheet of small pictures shown while dragging the seek bar.
	Seek Variant = "seek"

	jobKind = "thumb"
	quality = "[Q=80]"
	tmpExt  = ".tmp.webp"
	spriteN = 10

	// The seek sheet: one frame for about every seekEveryMs, seekAcross in a
	// row. seekRev is its layout, part of the cache name. The page works out
	// the same numbers (web/src/lib/seekSheet.ts).
	seekEveryMs = 10_000
	seekMin     = 10
	seekMax     = 100
	seekAcross  = 10
	seekWidth   = 160
	seekRev     = "1"
)

// SeekFrames is how many frames the seek sheet of a video this long holds.
// Frame i is taken at (i+0.5)/n of the length.
func SeekFrames(durationMs int64) int {
	return int(min(seekMax, max(seekMin, durationMs/seekEveryMs)))
}

// Ready is the payload of the "thumb" event.
type Ready struct {
	ID int64  `json:"id"`
	V  string `json:"v"`
}

// errInvalid marks a variant that cannot apply to the file; deterministic, so
// it never writes a failure marker.
var errInvalid = errors.New("invalid thumbnail variant")

// errNoInput marks a deterministic content failure found without a failing
// tool exit (no embedded RAW preview, a probed video without a duration). It
// counts like a tool failure for the marker decision.
var errNoInput = errors.New("no usable input")

// Key is the cache key: hex sha256(root\x00rel\x00size\x00mtime)[:32].
func Key(root, rel string, size, mtime int64) string {
	h := sha256.Sum256([]byte(root + "\x00" + rel + "\x00" + strconv.FormatInt(size, 10) + "\x00" + strconv.FormatInt(mtime, 10)))
	return hex.EncodeToString(h[:])[:32]
}

// Gen generates thumbnails into CacheDir. Roots resolves a row to its file on
// disk (used by both Generate and Handler). Live, when set, must report the
// file's volume online before a failure marker is written.
type Gen struct {
	R        execx.Runner
	Store    index.Store
	CacheDir string
	VAAPI    bool
	Bus      *events.Bus
	Roots    pathsafe.Roots
	Live     index.Liveness

	// readable checks the source before a marker; nil means sourceReadable.
	// A test hook.
	readable func(f index.FileRow, abs string) error
}

// sourceReadable reports whether the source of f can be read right now (its
// volume online and the file readable), so a failure on it is a verdict.
func (g *Gen) sourceReadable(f index.FileRow, abs string) error {
	if g.readable != nil {
		return g.readable(f, abs)
	}
	root, _, err := g.Roots.Split(f.Root)
	if err != nil {
		return err
	}
	return index.SourceReadable(g.Live, root, f.Rel, abs)
}

func (g *Gen) base(f index.FileRow, v Variant, ext string) string {
	k := Key(f.Root, f.Rel, f.Size, f.MTime)
	// Always absolute: vipsthumbnail resolves a relative -o against the
	// input image's directory, which would write into the media library.
	cache := g.CacheDir
	if abs, err := filepath.Abs(cache); err == nil {
		cache = abs
	}
	return filepath.Join(cache, k[:2], k+"_"+string(v)+ext)
}

// Path is where variant v of f lives: <cache>/<key[:2]>/<key>_<v>.webp.
// A video's thumbnails also carry the frame revision (see frameRev).
func (g *Gen) Path(f index.FileRow, v Variant) string {
	if v == Seek {
		return g.base(f, v, ".v"+seekRev+".webp")
	}
	if r := FrameRev(f); r != "" && (v == V256 || v == V512) {
		return g.base(f, v, "r"+r+".webp")
	}
	return g.base(f, v, ".webp")
}

// Earlier is a thumbnail made with an earlier frame revision, to show until
// the new one is made ("" when there is none).
func (g *Gen) Earlier(f index.FileRow, v Variant) string {
	old := g.base(f, v, ".webp")
	if old == g.Path(f, v) {
		return ""
	}
	if _, err := os.Stat(old); err != nil {
		return ""
	}
	return old
}

func (g *Gen) failPath(f index.FileRow, v Variant) string { return g.base(f, v, ".fail") }

// Exists reports whether the variant has been generated.
func (g *Gen) Exists(f index.FileRow, v Variant) bool {
	_, err := os.Stat(g.Path(f, v))
	return err == nil
}

// Failed reports whether generation previously failed for this file version.
func (g *Gen) Failed(f index.FileRow, v Variant) bool {
	_, err := os.Stat(g.failPath(f, v))
	return err == nil
}

func ext(name string) string {
	return strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
}

func isRaw(e string) bool {
	switch e {
	case "cr2", "nef", "arw", "dng":
		return true
	}
	return false
}

func isCover(name string) bool {
	return strings.EqualFold(strings.TrimSuffix(name, filepath.Ext(name)), "cover")
}

// size returns the long-edge pixel size for a variant.
func size(v Variant) int {
	switch v {
	case V256, Art256:
		return 256
	case V512, Art512:
		return 512
	case V2048:
		return 2048
	}
	return 0
}

func validate(f index.FileRow, v Variant) error {
	bad := func() error { return fmt.Errorf("%w: %q for %s (%s)", errInvalid, v, f.Name, f.Kind) }
	switch v {
	case V256, V512:
		if f.Kind != media.KindImage && f.Kind != media.KindVideo {
			return bad()
		}
	case V2048:
		e := ext(f.Name)
		if f.Kind != media.KindImage || !(e == "heic" || e == "heif" || isRaw(e)) {
			return bad()
		}
	case Sprite, Seek:
		if f.Kind != media.KindVideo {
			return bad()
		}
	case Art256, Art512:
		if f.Kind != media.KindAudio {
			return bad()
		}
	default:
		return fmt.Errorf("%w: unknown variant %q", errInvalid, v)
	}
	return nil
}

// Generate creates variant v of f if the inputs allow it. A deterministic
// failure of this file version leaves a .fail marker so it is not retried
// (see markable); every other failure is returned for the queue to retry.
func (g *Gen) Generate(ctx context.Context, f index.FileRow, v Variant) error {
	root, _, err := g.Roots.Split(f.Root)
	if err != nil {
		return err
	}
	abs, err := g.Roots.Abs(root, f.Rel)
	if err != nil {
		return err
	}
	return g.generate(ctx, f, v, abs)
}

func (g *Gen) generate(ctx context.Context, f index.FileRow, v Variant, abs string) error {
	if err := validate(f, v); err != nil {
		return err
	}
	final := g.Path(f, v)
	dir := filepath.Dir(final)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err // cache-side: retry, never mark
	}
	tmp := final + tmpExt
	if err := g.produce(ctx, f, v, abs, dir, tmp); err != nil {
		_ = os.Remove(tmp)
		if markable(ctx, f, abs, err) && g.sourceReadable(f, abs) == nil {
			_ = os.WriteFile(g.failPath(f, v), nil, 0o644)
		}
		return err
	}
	if err := os.Rename(tmp, final); err != nil {
		_ = os.Remove(tmp)
		return err // cache-side: retry, never mark
	}
	_ = os.Remove(g.failPath(f, v))
	if old := g.base(f, v, ".webp"); old != final {
		_ = os.Remove(old) // the picture of an earlier frame revision
	}
	return nil
}

// markable reports whether a failure is a deterministic verdict on this exact
// file version, worth a .fail marker: a tool that exited normally with an
// error (not killed by a signal, not canceled) or a content failure, while the
// source is still the regular file the row describes. A missing or changed
// source, a killed tool or a cache-side error (temp files, rename) is
// transient and left to the queue's retry. The caller also requires the
// source to be readable (sourceReadable): a just-pulled drive can still stat.
func markable(ctx context.Context, f index.FileRow, abs string, err error) bool {
	if ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var ee *execx.ExitError
	switch {
	case errors.As(err, &ee):
		if ee.Signaled || ee.Code < 0 {
			return false
		}
	case errors.Is(err, errNoInput):
	default:
		return false
	}
	st, serr := os.Stat(abs)
	return serr == nil && st.Mode().IsRegular() && st.Size() == f.Size && st.ModTime().UnixMilli() == f.MTime
}

// produce runs the tools that write variant v of f to tmp.
func (g *Gen) produce(ctx context.Context, f index.FileRow, v Variant, abs, dir, tmp string) (err error) {
	switch {
	case v == Sprite:
		err = g.sprite(ctx, f, abs, dir, tmp)
	case v == Seek:
		err = g.seekSheet(ctx, f, abs, dir, tmp)
	case v == Art256 || v == Art512:
		_, err = g.R.Run(ctx, "ffmpeg", "-v", "error", "-i", abs, "-map", "0:v:0", "-frames:v", "1",
			"-vf", scaleExpr(size(v)), "-c:v", "libwebp", "-quality", "80", "-y", tmp)
	case f.Kind == media.KindVideo:
		err = g.videoFrame(ctx, f, abs, size(v), dir, tmp)
	default:
		err = g.image(ctx, f, abs, size(v), tmp)
	}
	return err
}

// webpOut selects the still-image libwebp encoder (not libwebp_anim) at Q80.
var webpOut = []string{"-c:v", "libwebp", "-quality", "80"}

func scaleExpr(n int) string {
	return fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease", n, n)
}

// seekFor returns the -ss value: frac of the duration, or 0 for covers and
// files with unknown duration.
func seekFor(f index.FileRow, frac float64) string {
	if f.DurationMs <= 0 || isCover(f.Name) {
		return "0"
	}
	return fmt.Sprintf("%.3f", float64(f.DurationMs)/1000*frac)
}

// image makes a thumbnail of an image; RAW goes through its embedded preview.
func (g *Gen) image(ctx context.Context, f index.FileRow, abs string, n int, tmp string) error {
	in := abs
	if isRaw(ext(f.Name)) {
		jpg := strings.TrimSuffix(tmp, ".webp") + ".jpg"
		out, err := g.R.Run(ctx, "exiftool", "-b", "-PreviewImage", abs)
		if err != nil {
			return fmt.Errorf("exiftool: %w", err)
		}
		if len(out) == 0 {
			return fmt.Errorf("exiftool: %w: no embedded preview", errNoInput)
		}
		if err := os.WriteFile(jpg, out, 0o644); err != nil {
			return err
		}
		defer os.Remove(jpg)
		in = jpg
	}
	dim := fmt.Sprintf("%dx%d", n, n)
	if _, err := g.R.Run(ctx, "vipsthumbnail", in, "--size", dim, "--export-profile", "srgb", "-o", tmp+quality); err != nil {
		return fmt.Errorf("vipsthumbnail: %w", err)
	}
	return nil
}

// ffmpeg grabs one frame at ss, trying VAAPI first when enabled and retrying
// once in software if that fails (unless the context was canceled).
func (g *Gen) ffmpeg(ctx context.Context, ss, in, vf string, outArgs []string, out string) error {
	args := func(hw bool) []string {
		a := []string{"-v", "error"}
		if hw {
			a = append(a, "-hwaccel", "vaapi", "-hwaccel_device", vaapiDevice)
		}
		a = append(a, "-ss", ss, "-i", in, "-frames:v", "1", "-vf", vf)
		a = append(a, outArgs...)
		return append(a, "-y", out)
	}
	if g.VAAPI {
		_, err := g.R.Run(ctx, "ffmpeg", args(true)...)
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		_ = os.Remove(out)
	}
	if _, err := g.R.Run(ctx, "ffmpeg", args(false)...); err != nil {
		return fmt.Errorf("ffmpeg: %w", err)
	}
	return nil
}

// sprite grabs 10 frames (5%, 15% ... 95%) and joins them into one WebP.
func (g *Gen) sprite(ctx context.Context, f index.FileRow, abs, dir, tmp string) error {
	if f.DurationMs <= 0 {
		return fmt.Errorf("sprite: %w: unknown duration", errNoInput)
	}
	work, err := os.MkdirTemp(dir, "sprite.tmp.")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	frames := make([]string, spriteN)
	for i := range frames {
		frames[i] = filepath.Join(work, fmt.Sprintf("f%d.tmp.png", i))
		ss := fmt.Sprintf("%.3f", float64(f.DurationMs)/1000*(0.05+0.10*float64(i)))
		if err := g.ffmpeg(ctx, ss, abs, "scale=256:-2", nil, frames[i]); err != nil {
			return err
		}
	}
	if _, err := g.R.Run(ctx, "vips", "arrayjoin", strings.Join(frames, " "), tmp+quality, "--across", strconv.Itoa(spriteN)); err != nil {
		return fmt.Errorf("vips arrayjoin: %w", err)
	}
	return nil
}

// seekSheet grabs SeekFrames keyframes evenly over the video, one at a time,
// and joins them into one WebP, seekAcross to a row. Only keyframes are
// decoded and no seek is made exact, so a long video on a slow disk stays
// cheap.
func (g *Gen) seekSheet(ctx context.Context, f index.FileRow, abs, dir, tmp string) error {
	if f.DurationMs <= 0 {
		return fmt.Errorf("seek sheet: %w: unknown duration", errNoInput)
	}
	work, err := os.MkdirTemp(dir, "seek.tmp.")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	// The height follows the picture's shape, also with non-square pixels.
	scale := fmt.Sprintf("scale=%d:trunc(%d/dar/2)*2,setsar=1", seekWidth, seekWidth)
	n := SeekFrames(f.DurationMs)
	frames := make([]string, n)
	first := ""
	for i := range frames {
		out := filepath.Join(work, fmt.Sprintf("f%03d.tmp.png", i))
		// passthrough: the keyframe lies before the spot asked for, and ffmpeg
		// drops such a frame when no keyframe follows it.
		ss := fmt.Sprintf("%.3f", float64(f.DurationMs)/1000*(float64(i)+0.5)/float64(n))
		if _, err := g.R.Run(ctx, "ffmpeg", "-v", "error", "-threads", "1", "-noaccurate_seek", "-ss", ss,
			"-skip_frame", "nokey", "-i", abs, "-map", "0:V:0", "-frames:v", "1", "-fps_mode", "passthrough", "-vf", scale, "-y", out); err != nil {
			return fmt.Errorf("ffmpeg: %w", err)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		// A damaged spot can give no frame: the one before stands in.
		if _, err := os.Stat(out); err == nil {
			frames[i] = out
			if first == "" {
				first = out
			}
		} else if i > 0 {
			frames[i] = frames[i-1]
		}
	}
	if first == "" {
		return fmt.Errorf("seek sheet: %w: no frames", errNoInput)
	}
	for i := 0; frames[i] == ""; i++ {
		frames[i] = first
	}
	if _, err := g.R.Run(ctx, "vips", "arrayjoin", strings.Join(frames, " "), tmp+quality, "--across", strconv.Itoa(seekAcross)); err != nil {
		return fmt.Errorf("vips arrayjoin: %w", err)
	}
	return nil
}

// NeedsProbe reports whether variant v of f must wait for the probe: video
// frames are picked from the duration, so a video thumbnail or sprite made
// before the probe would be taken at the wrong time (or fail) and stick in the
// cache. Item-folder covers always use frame 0 and are exempt.
func NeedsProbe(f index.FileRow, v Variant) bool {
	if f.Kind != media.KindVideo || f.Probed || isCover(f.Name) {
		return false
	}
	switch v {
	case V256, V512, Sprite, Seek:
		return true
	}
	return false
}

// errNotProbed is returned by the handler for a video variant whose probe has
// not landed yet; it is retryable and never writes a failure marker.
var errNotProbed = errors.New("thumbs: video not probed yet")

// EnqueueFor queues the post-probe thumbnail variants for f at prio, but never
// below background priority (a probe run for a visible tile hands its priority
// on so the thumbnail follows immediately). Broken and other kinds queue
// nothing.
func EnqueueFor(q *jobs.Queue, f index.FileRow, prio int) error {
	prio = max(jobs.PrioBackground, prio)
	if f.Broken != "" || f.IsDir {
		return nil
	}
	if prio <= jobs.PrioBackground {
		// Background pre-generation over whole drives makes only the small
		// tile. Larger sizes and hover sprites are made on demand, when a
		// page asks for them, so idle indexing stays cheap.
		switch {
		case f.Kind == media.KindImage, f.Kind == media.KindVideo:
			return q.Enqueue(jobKind, f.ID, string(V256), prio)
		case f.Kind == media.KindAudio && f.HasEmbeddedArt:
			return q.Enqueue(jobKind, f.ID, string(Art256), prio)
		}
		return nil
	}
	var vs []Variant
	switch f.Kind {
	case media.KindImage:
		vs = []Variant{V256, V512}
	case media.KindVideo:
		// No hover sprite here: it is 10 seeks into the video, so it is
		// made only when someone actually hovers the tile.
		vs = []Variant{V256, V512}
	case media.KindAudio:
		if f.HasEmbeddedArt {
			vs = []Variant{Art256, Art512}
		}
	}
	for _, v := range vs {
		if err := q.Enqueue(jobKind, f.ID, string(v), prio); err != nil {
			return err
		}
	}
	return nil
}

// Handler returns the queue handler for "thumb" jobs (Job.Arg = variant).
func Handler(g *Gen) jobs.Handler {
	return func(ctx context.Context, j jobs.Job) error {
		v := Variant(j.Arg)
		row, err := g.Store.Get(j.TargetID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil // deleted since queued
		}
		if err != nil {
			return err
		}
		if err := validate(row, v); err != nil {
			return err
		}
		if !g.Exists(row, v) && NeedsProbe(row, v) {
			return errNotProbed // retried with backoff; no marker
		}
		if !g.Exists(row, v) {
			if g.Failed(row, v) {
				return nil
			}
			root, _, err := g.Roots.Split(row.Root)
			if err != nil {
				return err
			}
			abs, err := g.Roots.Abs(root, row.Rel)
			if err != nil {
				return err
			}
			if err := g.generate(ctx, row, v, abs); err != nil {
				if ctx.Err() == nil && g.Failed(row, v) {
					return nil // deterministic tool failure: marked, do not retry
				}
				return err
			}
		}
		if g.Bus != nil {
			g.Bus.Publish(events.Event{Type: "thumb", Data: Ready{ID: row.ID, V: string(v)}})
		}
		return nil
	}
}
