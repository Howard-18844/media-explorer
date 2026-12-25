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
	"sync"
	"time"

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
	Bus      *events.Bus
	Roots    pathsafe.Roots
	Live     index.Liveness

	// readable checks the source before a marker; nil means sourceReadable.
	// A test hook.
	readable func(f index.FileRow, abs string) error

	// Busy, when set, says that something somebody waits for is being made:
	// a seek sheet, which takes long, rests between two frames meanwhile.
	Busy func() bool

	mu     sync.Mutex
	making map[held]chan struct{} // what is being made
}

// held is a file and the kind of picture made of it: the sizes of one picture
// share their work, a sprite or a seek sheet has nothing to do with them.
type held struct {
	file int64
	of   Variant
}

// hold keeps others from making the same picture of the same file, in any
// size, until the function it returns is called.
func (g *Gen) hold(ctx context.Context, file int64, v Variant) (func(), error) {
	id := held{file, v}
	switch v {
	case V256, V512, Art256, Art512:
		id.of = ""
	}
	for {
		g.mu.Lock()
		busy, ok := g.making[id]
		if !ok {
			done := make(chan struct{})
			if g.making == nil {
				g.making = map[held]chan struct{}{}
			}
			g.making[id] = done
			g.mu.Unlock()
			return func() {
				g.mu.Lock()
				delete(g.making, id)
				g.mu.Unlock()
				close(done)
			}, nil
		}
		g.mu.Unlock()
		select {
		case <-busy:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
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

// larger is the size the small one can be made from ("": none).
func larger(v Variant) Variant {
	switch v {
	case V256:
		return V512
	case Art256:
		return Art512
	}
	return ""
}

// withLarger makes the larger picture along with the small one: getting at a
// frame costs far more than another size of it, and whoever looks at a tile is
// likely to choose it.
func (g *Gen) withLarger(ctx context.Context, f index.FileRow, v Variant, abs string) error {
	if big := larger(v); big != "" && !g.Exists(f, big) && !g.Failed(f, big) {
		if err := g.generate(ctx, f, big, abs); err != nil && !g.Failed(f, big) {
			return err
		}
		if g.Exists(f, big) {
			g.tell(f, big)
		}
	}
	return g.generate(ctx, f, v, abs)
}

// tell lets the pages know that a picture is there.
func (g *Gen) tell(f index.FileRow, v Variant) {
	if g.Bus != nil {
		g.Bus.Publish(events.Event{Type: "thumb", Data: Ready{ID: f.ID, V: string(v)}})
	}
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
	if big := larger(v); big != "" && g.Exists(f, big) {
		if g.shrink(ctx, g.Path(f, big), size(v), tmp) == nil {
			return nil
		}
		_ = os.Remove(tmp) // then from the file itself
	}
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
	return g.shrink(ctx, in, n, tmp)
}

func (g *Gen) shrink(ctx context.Context, in string, n int, tmp string) error {
	dim := fmt.Sprintf("%dx%d", n, n)
	if _, err := g.R.Run(ctx, "vipsthumbnail", in, "--size", dim, "--export-profile", "srgb", "-o", tmp+quality); err != nil {
		return fmt.Errorf("vipsthumbnail: %w", err)
	}
	return nil
}

// ffmpeg grabs the frame at ss exactly, decoding all that leads up to it.
func (g *Gen) ffmpeg(ctx context.Context, ss, in, vf string, outArgs []string, out string) error {
	args := append([]string{"-v", "error", "-threads", "2", "-ss", ss, "-i", in, "-frames:v", "1", "-vf", vf}, outArgs...)
	if _, err := g.R.Run(ctx, "ffmpeg", append(args, "-y", out)...); err != nil {
		return fmt.Errorf("ffmpeg: %w", err)
	}
	return nil
}

// grabAtOnce is how many spots of a video one ffmpeg opens together.
const grabAtOnce = 5

// keyFrames writes the keyframe before each spot of a video to the file of the
// same place in outs. Only those frames are decoded, so it costs little however
// far apart they are. A spot may give no file; the error is the last one.
func (g *Gen) keyFrames(ctx context.Context, in string, at []string, vf string, outs []string) (last error) {
	grab := func(at, outs []string) error {
		args := []string{"-v", "error"}
		for _, ss := range at {
			args = append(args, "-threads", "1", "-noaccurate_seek", "-ss", ss, "-skip_frame", "nokey", "-i", in)
		}
		for i, out := range outs {
			// passthrough: the keyframe lies before the spot asked for, and
			// ffmpeg drops such a frame when no keyframe follows it.
			args = append(args, "-map", strconv.Itoa(i)+":V:0", "-frames:v", "1", "-fps_mode", "passthrough", "-vf", vf, "-y", out)
		}
		_, err := g.R.Run(ctx, "ffmpeg", args...)
		return err
	}
	for from := 0; from < len(at); from += grabAtOnce {
		to := min(len(at), from+grabAtOnce)
		if grab(at[from:to], outs[from:to]) == nil {
			continue
		}
		// One damaged spot ends them all: each on its own.
		for i := from; i < to; i++ {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err := grab(at[i:i+1], outs[i:i+1]); err != nil {
				last = fmt.Errorf("ffmpeg: %w", err)
			}
		}
	}
	return last
}

// sprite takes 10 frames (at 5%, 15% ... 95%) and joins them into one WebP.
func (g *Gen) sprite(ctx context.Context, f index.FileRow, abs, dir, tmp string) error {
	if f.DurationMs <= 0 {
		return fmt.Errorf("sprite: %w: unknown duration", errNoInput)
	}
	if err := g.borrowed(ctx, f, abs, tmp, spriteN, spriteN, 256, func(i int) float64 {
		return float64(f.DurationMs) * (0.05 + 0.10*float64(i))
	}); err == nil || ctx.Err() != nil {
		return err
	}
	work, err := os.MkdirTemp(dir, "sprite.tmp.")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	at, frames := make([]string, spriteN), make([]string, spriteN)
	for i := range frames {
		frames[i] = filepath.Join(work, fmt.Sprintf("f%d.tmp.png", i))
		at[i] = fmt.Sprintf("%.3f", float64(f.DurationMs)/1000*(0.05+0.10*float64(i)))
	}
	err = g.keyFrames(ctx, abs, at, "scale=256:-2", frames)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if !fillGaps(frames) {
		if err != nil {
			return err
		}
		return fmt.Errorf("sprite: %w: no frames", errNoInput)
	}
	if _, err := g.R.Run(ctx, "vips", "arrayjoin", strings.Join(frames, " "), tmp+quality, "--across", strconv.Itoa(spriteN)); err != nil {
		return fmt.Errorf("vips arrayjoin: %w", err)
	}
	return nil
}

// fillGaps lets the frame before stand in for each that was not written (the
// first there is for those at the start). false: there is none.
func fillGaps(frames []string) bool {
	have := ""
	for i, p := range frames {
		if _, err := os.Stat(p); err == nil {
			if have == "" {
				for j := range i {
					frames[j] = p
				}
			}
			have = p
		}
		frames[i] = have
	}
	return have != ""
}

// seekSheet takes the pictures Jellyfin or Emby made (see borrowed), else it
// grabs SeekFrames keyframes evenly over the video, one at a time,
// and joins them into one WebP, seekAcross to a row. Only keyframes are
// decoded and no seek is made exact, so a long video on a slow disk stays
// cheap.
func (g *Gen) seekSheet(ctx context.Context, f index.FileRow, abs, dir, tmp string) error {
	if f.DurationMs <= 0 {
		return fmt.Errorf("seek sheet: %w: unknown duration", errNoInput)
	}
	n := SeekFrames(f.DurationMs)
	if err := g.borrowed(ctx, f, abs, tmp, n, seekAcross, seekWidth, func(i int) float64 {
		return float64(f.DurationMs) * (float64(i) + 0.5) / float64(n)
	}); err == nil || ctx.Err() != nil {
		return err
	}
	work, err := os.MkdirTemp(dir, "seek.tmp.")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	// The height follows the picture's shape, also with non-square pixels.
	scale := fmt.Sprintf("scale=%d:trunc(%d/dar/2)*2,setsar=1", seekWidth, seekWidth)
	frames := make([]string, n)
	for i := range frames {
		for g.Busy != nil && g.Busy() && ctx.Err() == nil {
			time.Sleep(100 * time.Millisecond)
		}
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
		frames[i] = out
	}
	if !fillGaps(frames) { // a damaged spot can give no frame
		return fmt.Errorf("seek sheet: %w: no frames", errNoInput)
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
	// Only the small tile. For what is on the screen the larger size is made
	// along with it (see Handler); hover sprites are 10 seeks into a video, so
	// they are made only when someone actually hovers the tile.
	switch {
	case f.Kind == media.KindImage, f.Kind == media.KindVideo:
		return q.Enqueue(jobKind, f.ID, string(V256), prio)
	case f.Kind == media.KindAudio && f.HasEmbeddedArt:
		return q.Enqueue(jobKind, f.ID, string(Art256), prio)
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
			release, err := g.hold(ctx, row.ID, v)
			if err != nil {
				return err
			}
			defer release()
		}
		if !g.Exists(row, v) { // still: another job may have made it meanwhile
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
			gen := g.generate
			if j.Priority >= jobs.PrioVisible || row.Kind == media.KindVideo {
				gen = g.withLarger
			}
			if err := gen(ctx, row, v, abs); err != nil {
				if ctx.Err() == nil && g.Failed(row, v) {
					return nil // deterministic tool failure: marked, do not retry
				}
				return err
			}
		}
		g.tell(row, v)
		return nil
	}
}
