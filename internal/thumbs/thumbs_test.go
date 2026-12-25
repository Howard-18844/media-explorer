package thumbs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/db"
	"github.com/davidho/media-explorer/internal/events"
	"github.com/davidho/media-explorer/internal/execx"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/jobs"
	"github.com/davidho/media-explorer/internal/media"
	"github.com/davidho/media-explorer/internal/pathsafe"
)

// writeOut makes a fake tool produce its output files: each arg (minus any
// [opts] suffix) that ends in .tmp.webp or .tmp.png is created.
func writeOut(args []string) {
	for _, a := range args {
		p := a
		if j := strings.Index(p, "["); j >= 0 {
			p = p[:j]
		}
		if !strings.Contains(p, " ") && (strings.HasSuffix(p, ".tmp.webp") || strings.HasSuffix(p, ".tmp.png")) {
			_ = os.WriteFile(p, []byte("webp"), 0o644)
		}
	}
}

type tenv struct {
	g     *Gen
	fake  *execx.Fake
	dir   string
	roots pathsafe.Roots
}

func setup(t *testing.T, respond func(string, []string) ([]byte, error)) *tenv {
	t.Helper()
	dir := t.TempDir()
	root := config.Root{Name: "media", Path: dir}
	roots := pathsafe.New([]config.Root{root})
	fake := &execx.Fake{}
	fake.Respond = func(name string, args []string) ([]byte, error) {
		if respond != nil {
			if out, err := respond(name, args); err != nil {
				return out, err
			}
		}
		if name == "exiftool" {
			return []byte("jpegdata"), nil
		}
		writeOut(args)
		return nil, nil
	}
	return &tenv{g: &Gen{R: fake, CacheDir: t.TempDir(), Roots: roots, Bus: events.NewBus()}, fake: fake, dir: dir, roots: roots}
}

func row(rel string, kind media.Kind) index.FileRow {
	name := rel[strings.LastIndex(rel, "/")+1:]
	return index.FileRow{ID: 1, Root: "media", Rel: rel, Name: name, Kind: kind, Size: 10, MTime: 1000}
}

// place writes the source file of f so that it matches the row (size and
// mtime), as the marker decision requires.
func (e *tenv) place(t *testing.T, f index.FileRow) string {
	t.Helper()
	p := filepath.Join(e.dir, filepath.FromSlash(f.Rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, make([]byte, f.Size), 0o644); err != nil {
		t.Fatal(err)
	}
	mt := time.UnixMilli(f.MTime)
	if err := os.Chtimes(p, mt, mt); err != nil {
		t.Fatal(err)
	}
	return p
}

func hasSeq(args []string, seq ...string) bool {
	for i := 0; i+len(seq) <= len(args); i++ {
		if slices.Equal(args[i:i+len(seq)], seq) {
			return true
		}
	}
	return false
}

func leftovers(g *Gen, f index.FileRow, v Variant) []string {
	m, _ := filepath.Glob(filepath.Join(filepath.Dir(g.Path(f, v)), "*.tmp*"))
	return m
}

func TestKey_StableAndSensitive(t *testing.T) {
	k := Key("media", "a/b.jpg", 10, 20)
	if len(k) != 32 || k != Key("media", "a/b.jpg", 10, 20) {
		t.Fatalf("unstable key %q", k)
	}
	for _, o := range []string{Key("media", "a/b.jpg", 11, 20), Key("media", "a/b.jpg", 10, 21), Key("media", "a/c.jpg", 10, 20), Key("other", "a/b.jpg", 10, 20)} {
		if o == k {
			t.Fatal("key insensitive")
		}
	}
}

func TestGenerate_ImageArgs(t *testing.T) {
	e := setup(t, nil)
	f := row("p.jpg", media.KindImage)
	if err := e.g.Generate(context.Background(), f, "512"); err != nil {
		t.Fatal(err)
	}
	c := e.fake.CallsSnapshot()
	if len(c) != 1 || c[0][0] != "vipsthumbnail" || !hasSeq(c[0], "--size", "512x512") || !hasSeq(c[0], "--export-profile", "srgb") {
		t.Fatalf("calls %v", c)
	}
	if !strings.HasSuffix(e.g.Path(f, "512"), "_512.webp") || !e.g.Exists(f, "512") {
		t.Fatalf("path %s exists=%v", e.g.Path(f, "512"), e.g.Exists(f, "512"))
	}
	if !strings.HasSuffix(c[0][len(c[0])-1], ".tmp.webp[Q=80]") {
		t.Fatalf("out %v", c[0])
	}
	if filepath.Base(filepath.Dir(e.g.Path(f, "512"))) != Key("media", "p.jpg", 10, 1000)[:2] {
		t.Fatal("bad shard dir")
	}
	if l := leftovers(e.g, f, "512"); len(l) != 0 {
		t.Fatalf("temp left: %v", l)
	}
}

func TestGenerate_RelativeCacheDirBecomesAbsolute(t *testing.T) {
	e := setup(t, nil)
	wd, _ := os.Getwd()
	rel, err := filepath.Rel(wd, e.g.CacheDir)
	if err != nil {
		t.Skip("no relative path to temp dir")
	}
	e.g.CacheDir = rel
	if err := e.g.Generate(context.Background(), row("p.jpg", media.KindImage), "256"); err != nil {
		t.Fatal(err)
	}
	c := e.fake.CallsSnapshot()[0]
	o := c[len(c)-1]
	if !filepath.IsAbs(strings.TrimSuffix(o, "[Q=80]")) {
		t.Fatalf("-o not absolute: %q", o)
	}
}

func TestGenerate_VideoLooksAtSeveralPoints(t *testing.T) {
	e := setup(t, nil)
	f := row("v.mp4", media.KindVideo)
	f.DurationMs = 60000
	if err := e.g.Generate(context.Background(), f, "256"); err != nil {
		t.Fatal(err)
	}
	calls := e.fake.CallsSnapshot()
	// One program for all of them, which decodes keyframes only.
	for _, ss := range []string{"9.000", "21.000", "33.000", "45.000"} {
		c := calls[0]
		if c[0] != "ffmpeg" || !hasSeq(c, "-noaccurate_seek", "-ss", ss, "-skip_frame", "nokey") ||
			!hasSeq(c, "-fps_mode", "passthrough", "-vf", "scale=256:256:force_original_aspect_ratio=decrease") {
			t.Fatalf("%s: %v", ss, c)
		}
	}
	if last := calls[len(calls)-1]; !hasSeq(last, "-c:v", "libwebp", "-quality", "80", "-y") {
		t.Fatalf("last call %v", last)
	}
	if !strings.HasSuffix(e.g.Path(f, "256"), "_256r2.webp") || len(leftovers(e.g, f, "256")) != 0 {
		t.Fatalf("path %s, left %v", e.g.Path(f, "256"), leftovers(e.g, f, "256"))
	}
}

func TestGenerate_CoverSeeksZero(t *testing.T) {
	e := setup(t, nil)
	f := row("Movie/Cover.MP4", media.KindVideo)
	f.DurationMs = 60000
	if err := e.g.Generate(context.Background(), f, "256"); err != nil {
		t.Fatal(err)
	}
	if c := e.fake.CallsSnapshot()[0]; !hasSeq(c, "-ss", "0") {
		t.Fatalf("call %v", c)
	}
}

// One damaged spot ends the program that looks at several: each is tried on
// its own then, and the others do.
func TestGenerate_DamagedSpot(t *testing.T) {
	e := setup(t, func(name string, args []string) ([]byte, error) {
		if slices.Contains(args, "5.500") {
			return nil, &execx.ExitError{Code: 1, Stderr: "damaged"}
		}
		return nil, nil
	})
	f := row("v.mp4", media.KindVideo)
	f.DurationMs = 10000
	if err := e.g.Generate(context.Background(), f, Sprite); err != nil {
		t.Fatal(err)
	}
	c := e.fake.CallsSnapshot()
	join := strings.Fields(c[len(c)-1][2])
	if len(join) != spriteN || join[5] != join[4] || join[6] == join[5] {
		t.Fatalf("joined %v", join)
	}
}

func TestGenerate_RAWUsesExiftool(t *testing.T) {
	e := setup(t, nil)
	f := row("raw/x.CR2", media.KindImage)
	if err := e.g.Generate(context.Background(), f, "256"); err != nil {
		t.Fatal(err)
	}
	c := e.fake.CallsSnapshot()
	if len(c) != 2 || c[0][0] != "exiftool" || !hasSeq(c[0], "-b", "-PreviewImage") || c[1][0] != "vipsthumbnail" {
		t.Fatalf("calls %v", c)
	}
	if strings.HasSuffix(strings.ToLower(c[1][1]), ".cr2") {
		t.Fatalf("vips should read the extracted jpg: %v", c[1])
	}
	if l := leftovers(e.g, f, "256"); len(l) != 0 {
		t.Fatalf("temp left: %v", l)
	}
}

func TestGenerate_EmbeddedArtMap(t *testing.T) {
	e := setup(t, nil)
	f := row("s.mp3", media.KindAudio)
	f.HasEmbeddedArt = true
	if err := e.g.Generate(context.Background(), f, "art256"); err != nil {
		t.Fatal(err)
	}
	c := e.fake.CallsSnapshot()[0]
	if c[0] != "ffmpeg" || !hasSeq(c, "-map", "0:v:0") || slices.Contains(c, "-ss") || !hasSeq(c, "-c:v", "libwebp", "-quality", "80", "-y") {
		t.Fatalf("call %v", c)
	}
}

func TestGenerate_Atomic(t *testing.T) {
	e := setup(t, func(name string, args []string) ([]byte, error) {
		writeOut(args) // partial output exists, then the tool dies
		return nil, &execx.ExitError{Code: 1, Stderr: "boom"}
	})
	f := row("p.jpg", media.KindImage)
	if err := e.g.Generate(context.Background(), f, "256"); err == nil {
		t.Fatal("want error")
	}
	if e.g.Exists(f, "256") {
		t.Fatal("final file present")
	}
	if l := leftovers(e.g, f, "256"); len(l) != 0 {
		t.Fatalf("temp left: %v", l)
	}
}

func TestGenerate_FailureMarker(t *testing.T) {
	e := setup(t, func(string, []string) ([]byte, error) {
		return nil, &execx.ExitError{Code: 1, Stderr: "bad image"}
	})
	f := row("p.jpg", media.KindImage)
	e.place(t, f)
	if e.g.Failed(f, "256") {
		t.Fatal("failed before run")
	}
	if err := e.g.Generate(context.Background(), f, "256"); err == nil {
		t.Fatal("want error")
	}
	if !e.g.Failed(f, "256") || e.g.Exists(f, "256") {
		t.Fatal("marker missing")
	}
	// A changed mtime is a new key: not failed.
	g := f
	g.MTime++
	if e.g.Failed(g, "256") {
		t.Fatal("new mtime must retry")
	}
	// Canceled context: no marker.
	ctx, cancel := context.WithCancel(context.Background())
	e2 := setup(t, func(string, []string) ([]byte, error) { cancel(); return nil, ctx.Err() })
	if err := e2.g.Generate(ctx, f, "256"); !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v", err)
	}
	if e2.g.Failed(f, "256") {
		t.Fatal("cancel wrote marker")
	}
}

func TestGenerate_PreviewOnlyForHeicRaw(t *testing.T) {
	e := setup(t, nil)
	for _, n := range []string{"a.heic", "b.HEIF", "c.cr2", "d.nef", "e.arw", "f.dng"} {
		if err := e.g.Generate(context.Background(), row(n, media.KindImage), "2048"); err != nil {
			t.Fatalf("%s: %v", n, err)
		}
	}
	for _, f := range []index.FileRow{row("a.jpg", media.KindImage), row("a.png", media.KindImage), row("v.mp4", media.KindVideo), row("s.mp3", media.KindAudio)} {
		if err := e.g.Generate(context.Background(), f, "2048"); err == nil {
			t.Fatalf("%s: want error", f.Name)
		}
		if e.g.Failed(f, "2048") {
			t.Fatalf("%s: validation error must not write marker", f.Name)
		}
	}
	if err := e.g.Generate(context.Background(), row("a.jpg", media.KindImage), "bogus"); err == nil {
		t.Fatal("unknown variant must error")
	}
}

func TestGenerate_Sprite(t *testing.T) {
	e := setup(t, nil)
	f := row("v.mp4", media.KindVideo)
	f.DurationMs = 100000
	if err := e.g.Generate(context.Background(), f, "sprite"); err != nil {
		t.Fatal(err)
	}
	c := e.fake.CallsSnapshot()
	if len(c) != 3 { // five spots at a time, and joining them
		t.Fatalf("calls %d", len(c))
	}
	if !hasSeq(c[0], "-ss", "5.000") || !hasSeq(c[1], "-ss", "95.000") || !hasSeq(c[0], "-vf", "scale=256:-2") {
		t.Fatalf("frames %v ... %v", c[0], c[1])
	}
	last := c[2]
	if last[0] != "vips" || last[1] != "arrayjoin" || len(strings.Fields(last[2])) != 10 || !hasSeq(last, "--across", "10") ||
		!strings.HasSuffix(last[3], ".tmp.webp[Q=80]") {
		t.Fatalf("join %v", last)
	}
	if !e.g.Exists(f, "sprite") {
		t.Fatal("no sprite")
	}
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(e.g.Path(f, "sprite")), "*"))
	if len(left) != 1 {
		t.Fatalf("leftovers %v", left)
	}
}

func TestDetectVAAPI(t *testing.T) {
	ok := &execx.Fake{Respond: func(string, []string) ([]byte, error) { return []byte("VAProfileH264 : VAEntrypointVLD"), nil }}
	if !DetectVAAPI(context.Background(), ok) {
		t.Fatal("want true")
	}
	if c := ok.CallsSnapshot()[0]; !hasSeq(c, "--display", "drm", "--device", "/dev/dri/renderD128") {
		t.Fatalf("call %v", c)
	}
	none := &execx.Fake{Respond: func(string, []string) ([]byte, error) { return []byte("nothing"), nil }}
	if DetectVAAPI(context.Background(), none) {
		t.Fatal("no VLD must be false")
	}
	bad := &execx.Fake{Respond: func(string, []string) ([]byte, error) { return nil, &execx.ExitError{Code: 1} }}
	if DetectVAAPI(context.Background(), bad) {
		t.Fatal("error must be false")
	}
}

// --- queue-facing ---

func queueEnv(t *testing.T) (*jobs.Queue, func(wantPrio int) []string) {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	q := jobs.New(d, 1)
	return q, func(wantPrio int) []string {
		rows, err := d.Query(`SELECT arg, priority FROM jobs WHERE kind='thumb' ORDER BY arg`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var a string
			var p int
			if err := rows.Scan(&a, &p); err != nil {
				t.Fatal(err)
			}
			if p != wantPrio {
				t.Fatalf("prio %d want %d", p, wantPrio)
			}
			out = append(out, a)
		}
		return out
	}
}

func TestEnqueueFor_Variants(t *testing.T) {
	art := row("s.mp3", media.KindAudio)
	art.HasEmbeddedArt = true
	broken := row("b.jpg", media.KindImage)
	broken.Broken = "corrupt"
	cases := []struct {
		name string
		f    index.FileRow
		want []string
	}{
		// Background pre-generation makes only the small tile; larger sizes
		// and hover sprites are made on demand when a page asks for them.
		{"image", row("a.jpg", media.KindImage), []string{"256"}},
		{"video", row("v.mp4", media.KindVideo), []string{"256"}},
		{"cover", row("Movie/Cover.mp4", media.KindVideo), []string{"256"}},
		{"audio art", art, []string{"art256"}},
		{"audio no art", row("s.mp3", media.KindAudio), nil},
		{"broken", broken, nil},
		{"other", row("x.txt", media.KindOther), nil},
	}
	for _, c := range cases {
		q, got := queueEnv(t)
		if err := EnqueueFor(q, c.f, 0); err != nil {
			t.Fatal(err)
		}
		if g := got(jobs.PrioBackground); !slices.Equal(g, c.want) {
			t.Errorf("%s: got %v want %v", c.name, g, c.want)
		}
	}
}

func TestEnqueueFor_InheritsPriority(t *testing.T) {
	q, got := queueEnv(t)
	if err := EnqueueFor(q, row("v.mp4", media.KindVideo), jobs.PrioVisible); err != nil {
		t.Fatal(err)
	}
	if g := got(jobs.PrioVisible); !slices.Equal(g, []string{"256"}) { // the larger one is made along with it
		t.Fatalf("got %v", g)
	}
	q2, got2 := queueEnv(t)
	if err := EnqueueFor(q2, row("a.jpg", media.KindImage), 1); err != nil {
		t.Fatal(err)
	}
	if g := got2(jobs.PrioBackground); len(g) != 1 {
		t.Fatalf("got %v", g)
	}
}

func handlerEnv(t *testing.T, respond func(string, []string) ([]byte, error)) (*tenv, index.FileRow) {
	t.Helper()
	e := setup(t, respond)
	d, err := db.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	store := index.Store{DB: d}
	e.g.Store = store
	if err := os.WriteFile(filepath.Join(e.dir, "p.jpg"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	sc := &index.Scanner{Store: store, Roots: e.roots, Q: jobs.New(d, 1), Bus: e.g.Bus}
	if err := sc.ScanAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	r, err := store.Lookup("media", "p.jpg")
	if err != nil {
		t.Fatal(err)
	}
	return e, r
}

func TestHandler_PublishesReady(t *testing.T) {
	e, r := handlerEnv(t, nil)
	ch, unsub := e.g.Bus.Subscribe()
	defer unsub()
	if err := Handler(e.g)(context.Background(), jobs.Job{Kind: "thumb", TargetID: r.ID, Arg: "256"}); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-ch:
		rd, ok := ev.Data.(Ready)
		if ev.Type != "thumb" || !ok || rd.ID != r.ID || rd.V != "256" {
			t.Fatalf("event %+v", ev)
		}
	default:
		t.Fatal("no event")
	}
	if !e.g.Exists(r, "256") {
		t.Fatal("no output")
	}
}

// For somebody who looks, the larger size comes along; the small one is made
// from it. Ahead of time only the small one of a picture is made.
func TestHandler_LargerComesAlong(t *testing.T) {
	for _, c := range []struct {
		prio int
		both bool
	}{{jobs.PrioVisible, true}, {jobs.PrioBackground, false}} {
		e, r := handlerEnv(t, nil)
		if err := Handler(e.g)(context.Background(), jobs.Job{Kind: "thumb", TargetID: r.ID, Arg: "256", Priority: c.prio}); err != nil {
			t.Fatal(err)
		}
		if !e.g.Exists(r, V256) || e.g.Exists(r, V512) != c.both {
			t.Fatalf("%d: small %v, large %v", c.prio, e.g.Exists(r, V256), e.g.Exists(r, V512))
		}
		calls := e.fake.CallsSnapshot()
		if last := calls[len(calls)-1]; c.both && last[1] != e.g.Path(r, V512) {
			t.Fatalf("made from %v", last)
		}
	}
}

// Two jobs for the same file at once do the work once.
func TestHandler_SameFileOnce(t *testing.T) {
	e, r := handlerEnv(t, func(string, []string) ([]byte, error) {
		time.Sleep(30 * time.Millisecond)
		return nil, nil
	})
	var wg sync.WaitGroup
	for _, v := range []string{"256", "512", "256", "512"} {
		wg.Go(func() {
			if err := Handler(e.g)(context.Background(), jobs.Job{Kind: "thumb", TargetID: r.ID, Arg: v, Priority: jobs.PrioVisible}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n := len(e.fake.CallsSnapshot()); n != 2 {
		t.Fatalf("%d programs", n)
	}
}

func TestHandler_FailureNoRetryNoEvent(t *testing.T) {
	e, r := handlerEnv(t, func(string, []string) ([]byte, error) {
		return nil, &execx.ExitError{Code: 1, Stderr: "bad"}
	})
	ch, unsub := e.g.Bus.Subscribe()
	defer unsub()
	if err := Handler(e.g)(context.Background(), jobs.Job{TargetID: r.ID, Arg: "256"}); err != nil {
		t.Fatalf("want nil after marker, got %v", err)
	}
	if !e.g.Failed(r, "256") {
		t.Fatal("no marker")
	}
	select {
	case ev := <-ch:
		t.Fatalf("unexpected event %+v", ev)
	default:
	}
	if err := Handler(e.g)(context.Background(), jobs.Job{TargetID: r.ID, Arg: "nope"}); err == nil {
		t.Fatal("unknown variant must error")
	}
}

func TestHandler_MissingRowNoError(t *testing.T) {
	e, _ := handlerEnv(t, nil)
	if err := Handler(e.g)(context.Background(), jobs.Job{TargetID: 9999, Arg: "256"}); err != nil {
		t.Fatal(err)
	}
}

// videoHandlerEnv indexes a video at rel (unprobed) for handler tests.
func videoHandlerEnv(t *testing.T, rel string) (*tenv, index.FileRow, *index.Store) {
	t.Helper()
	e := setup(t, nil)
	d, err := db.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	store := index.Store{DB: d}
	e.g.Store = store
	p := filepath.Join(e.dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	sc := &index.Scanner{Store: store, Roots: e.roots, Q: jobs.New(d, 1), Bus: e.g.Bus}
	if err := sc.ScanAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	r, err := store.Lookup("media", rel)
	if err != nil {
		t.Fatal(err)
	}
	return e, r, &store
}

func TestHandler_UnprobedVideoRetriesWithoutMarker(t *testing.T) {
	e, r, _ := videoHandlerEnv(t, "v.mp4")
	if r.Probed {
		t.Fatal("setup: row already probed")
	}
	for _, v := range []Variant{V256, V512, Sprite} {
		if err := Handler(e.g)(context.Background(), jobs.Job{TargetID: r.ID, Arg: string(v)}); !errors.Is(err, errNotProbed) {
			t.Fatalf("%s: want errNotProbed, got %v", v, err)
		}
		if e.g.Failed(r, v) || e.g.Exists(r, v) {
			t.Fatalf("%s: marker or output written for an unprobed video", v)
		}
	}
	if c := e.fake.CallsSnapshot(); len(c) != 0 {
		t.Fatalf("tools ran: %v", c)
	}
}

func TestHandler_UnprobedCoverIsExempt(t *testing.T) {
	e, r, _ := videoHandlerEnv(t, "Movie/cover.mp4")
	if err := Handler(e.g)(context.Background(), jobs.Job{TargetID: r.ID, Arg: "256"}); err != nil {
		t.Fatal(err)
	}
	if !e.g.Exists(r, "256") {
		t.Fatal("cover thumbnail not generated")
	}
	if c := e.fake.CallsSnapshot(); len(c) != 2 || !hasSeq(c[0], "-ss", "0") {
		t.Fatalf("calls %v", c)
	}
}

func TestHandler_ProbedVideoSeeksByDuration(t *testing.T) {
	e, r, store := videoHandlerEnv(t, "v.mp4")
	if _, err := store.DB.Exec(`UPDATE files SET duration_ms=40000, probed_mtime=mtime WHERE id=?`, r.ID); err != nil {
		t.Fatal(err)
	}
	if err := Handler(e.g)(context.Background(), jobs.Job{TargetID: r.ID, Arg: "256"}); err != nil {
		t.Fatal(err)
	}
	if c := e.fake.CallsSnapshot(); len(c) == 0 || !hasSeq(c[0], "-ss", "6.000") {
		t.Fatalf("calls %v", c)
	}
}

func failWith(err error) func(string, []string) ([]byte, error) {
	return func(string, []string) ([]byte, error) { return nil, err }
}

func TestGenerate_NoMarkerWhenSourceMissing(t *testing.T) {
	e := setup(t, failWith(&execx.ExitError{Code: 1, Stderr: "No such file"}))
	f := row("gone.jpg", media.KindImage)
	if err := e.g.Generate(context.Background(), f, "256"); err == nil {
		t.Fatal("want error")
	}
	if e.g.Failed(f, "256") {
		t.Fatal("marker written for a missing source")
	}
}

func TestGenerate_NoMarkerWhenSourceChanged(t *testing.T) {
	for _, c := range []struct {
		name string
		mut  func(*index.FileRow)
	}{
		{"size", func(f *index.FileRow) { f.Size++ }},
		{"mtime", func(f *index.FileRow) { f.MTime += 1000 }},
	} {
		e := setup(t, failWith(&execx.ExitError{Code: 1, Stderr: "truncated"}))
		f := row("p.jpg", media.KindImage)
		e.place(t, f)
		c.mut(&f) // the row no longer describes the file on disk
		if err := e.g.Generate(context.Background(), f, "256"); err == nil {
			t.Fatalf("%s: want error", c.name)
		}
		if e.g.Failed(f, "256") {
			t.Fatalf("%s: marker written for a changed source", c.name)
		}
	}
}

func TestGenerate_NoMarkerWhenToolSignaled(t *testing.T) {
	e := setup(t, failWith(&execx.ExitError{Code: -1, Signaled: true}))
	f := row("p.jpg", media.KindImage)
	e.place(t, f)
	if err := e.g.Generate(context.Background(), f, "256"); err == nil {
		t.Fatal("want error")
	}
	if e.g.Failed(f, "256") {
		t.Fatal("marker written for a signal-killed tool")
	}
}

func TestGenerate_NoMarkerForNonToolErrors(t *testing.T) {
	e := setup(t, failWith(errors.New("exec: ffmpeg not found")))
	f := row("p.jpg", media.KindImage)
	e.place(t, f)
	if err := e.g.Generate(context.Background(), f, "256"); err == nil {
		t.Fatal("want error")
	}
	if e.g.Failed(f, "256") {
		t.Fatal("marker written for a non-tool error")
	}
}

func TestGenerate_NoMarkerWhenCacheUnwritable(t *testing.T) {
	e := setup(t, nil)
	f := row("p.jpg", media.KindImage)
	e.place(t, f)
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	e.g.CacheDir = blocker // MkdirAll under a regular file fails
	if err := e.g.Generate(context.Background(), f, "256"); err == nil {
		t.Fatal("want error")
	}
	if e.g.Failed(f, "256") {
		t.Fatal("marker written for a cache-side error")
	}
}

func TestGenerate_MarkerForNormalExitOnMatchingFile(t *testing.T) {
	e := setup(t, failWith(&execx.ExitError{Code: 1, Stderr: "corrupt"}))
	f := row("p.jpg", media.KindImage)
	e.place(t, f)
	if err := e.g.Generate(context.Background(), f, "256"); err == nil {
		t.Fatal("want error")
	}
	if !e.g.Failed(f, "256") {
		t.Fatal("no marker for a deterministic tool failure")
	}
}

func TestGenerate_MarkerForMissingRawPreview(t *testing.T) {
	e := setup(t, nil)
	// exiftool succeeds with empty output: a content failure, marked.
	e.fake.Respond = func(string, []string) ([]byte, error) { return nil, nil }
	f := row("x.cr2", media.KindImage)
	e.place(t, f)
	if err := e.g.Generate(context.Background(), f, "256"); err == nil {
		t.Fatal("want error")
	}
	if !e.g.Failed(f, "256") {
		t.Fatal("no marker for a RAW without an embedded preview")
	}
}

func TestHandler_TransientFailureIsRetried(t *testing.T) {
	e, r := handlerEnv(t, failWith(&execx.ExitError{Code: -1, Signaled: true}))
	if err := Handler(e.g)(context.Background(), jobs.Job{TargetID: r.ID, Arg: "256"}); err == nil {
		t.Fatal("want a retryable error")
	}
	if e.g.Failed(r, "256") {
		t.Fatal("marker written")
	}
}

// offlineGate reports every volume offline, like a drive pulled while the
// tool ran.
type offlineGate struct{}

func (offlineGate) Online(string, string) bool { return false }

func TestGenerate_NoMarkerWhenVolumeOffline(t *testing.T) {
	e := setup(t, failWith(&execx.ExitError{Code: 1, Stderr: "Input/output error"}))
	e.g.Live = offlineGate{}
	f := row("p.jpg", media.KindImage)
	e.place(t, f) // stat still matches the row
	if err := e.g.Generate(context.Background(), f, "256"); err == nil {
		t.Fatal("want error")
	}
	if e.g.Failed(f, "256") {
		t.Fatal("marker written while the volume is offline")
	}
}

func TestGenerate_NoMarkerWhenSourceUnreadable(t *testing.T) {
	e := setup(t, failWith(&execx.ExitError{Code: 1, Stderr: "Input/output error"}))
	e.g.readable = func(index.FileRow, string) error { return index.ErrSourceUnavailable }
	f := row("p.jpg", media.KindImage)
	e.place(t, f)
	if err := e.g.Generate(context.Background(), f, "256"); err == nil {
		t.Fatal("want error")
	}
	if e.g.Failed(f, "256") {
		t.Fatal("marker written for a source that cannot be read")
	}
}

func TestHandler_OfflineVolumeFailureIsRetried(t *testing.T) {
	e, r := handlerEnv(t, failWith(&execx.ExitError{Code: 1, Stderr: "Input/output error"}))
	e.g.Live = offlineGate{}
	if err := Handler(e.g)(context.Background(), jobs.Job{TargetID: r.ID, Arg: "256"}); err == nil {
		t.Fatal("want a retryable error")
	}
	if e.g.Failed(r, "256") {
		t.Fatal("marker written")
	}
}

// The same numbers as web/src/lib/seekSheet.test.ts.
func TestSeekFrames(t *testing.T) {
	for ms, want := range map[int64]int{1: 10, 60_000: 10, 109_999: 10, 110_000: 11, 180_000: 18, 999_999: 99, 1_000_000: 100, 7_200_000: 100} {
		if got := SeekFrames(ms); got != want {
			t.Errorf("SeekFrames(%d) = %d, want %d", ms, got, want)
		}
	}
}

func TestGenerate_Seek(t *testing.T) {
	e := setup(t, nil)
	f := row("v.mp4", media.KindVideo)
	f.DurationMs = 180000
	if err := e.g.Generate(context.Background(), f, Seek); err != nil {
		t.Fatal(err)
	}
	c := e.fake.CallsSnapshot()
	if len(c) != 19 {
		t.Fatalf("calls %d", len(c))
	}
	if !hasSeq(c[0], "-ss", "5.000") || !hasSeq(c[17], "-ss", "175.000") || !hasSeq(c[0], "-skip_frame", "nokey") ||
		!hasSeq(c[0], "-fps_mode", "passthrough") { // without it the last seconds have no picture
		t.Fatalf("frames %v ... %v", c[0], c[17])
	}
	join := c[18]
	if join[1] != "arrayjoin" || len(strings.Fields(join[2])) != 18 || !hasSeq(join, "--across", "10") {
		t.Fatalf("join %v", join)
	}
	if !strings.HasSuffix(e.g.Path(f, Seek), "_seek.v1.webp") || !e.g.Exists(f, Seek) {
		t.Fatal("no sheet")
	}
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(e.g.Path(f, Seek)), "*"))
	if len(left) != 1 {
		t.Fatalf("leftovers %v", left)
	}
}
