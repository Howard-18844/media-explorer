package index

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/db"
	"github.com/davidho/media-explorer/internal/events"
	"github.com/davidho/media-explorer/internal/execx"
	"github.com/davidho/media-explorer/internal/jobs"
	"github.com/davidho/media-explorer/internal/media"
	"github.com/davidho/media-explorer/internal/pathsafe"
)

type env struct {
	dir  string
	root config.Root
	d    *sql.DB
	sc   *Scanner
	bus  *events.Bus
}

func setup(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	d, err := db.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	root := config.Root{Name: "media", Path: dir}
	bus := events.NewBus()
	return &env{dir: dir, root: root, d: d, bus: bus, sc: &Scanner{
		Store: Store{DB: d}, Roots: pathsafe.New([]config.Root{root}),
		Q: jobs.New(d, 1), Bus: bus,
	}}
}

func (e *env) write(t *testing.T, rel string, data string) string {
	t.Helper()
	p := filepath.Join(e.dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func (e *env) scan(t *testing.T) {
	t.Helper()
	if err := e.sc.ScanAll(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func (e *env) count(t *testing.T, q string, args ...any) int {
	t.Helper()
	var n int
	if err := e.d.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (e *env) probeJobs(t *testing.T) int {
	return e.count(t, `SELECT count(*) FROM jobs WHERE kind='probe'`)
}

func (e *env) rel(t *testing.T, rel string) FileRow {
	t.Helper()
	r, err := e.sc.Store.Lookup("media", rel)
	if err != nil {
		t.Fatalf("lookup %q: %v", rel, err)
	}
	return r
}

func TestScan_IndexesTree(t *testing.T) {
	e := setup(t)
	e.write(t, "a/b/pic.jpg", "x")
	e.write(t, "a/song.mp3", "xx")
	e.write(t, "a/sub.srt", "xxx")
	e.write(t, "top.mp4", "xxxx")
	e.scan(t)

	if e.count(t, `SELECT count(*) FROM files WHERE rel=''`) != 0 {
		t.Fatal("root must have no row")
	}
	want := map[string]struct {
		kind   media.Kind
		parent string
		dir    bool
	}{
		"a":           {"dir", "", true},
		"a/b":         {"dir", "a", true},
		"a/b/pic.jpg": {"image", "a/b", false},
		"a/song.mp3":  {"audio", "a", false},
		"a/sub.srt":   {"subtitle", "a", false},
		"top.mp4":     {"video", "", false},
	}
	if n := e.count(t, `SELECT count(*) FROM files`); n != len(want) {
		t.Fatalf("rows = %d", n)
	}
	for rel, w := range want {
		r := e.rel(t, rel)
		if r.Kind != w.kind || r.ParentRel != w.parent || r.IsDir != w.dir || r.Root != "media" {
			t.Errorf("%s: %+v", rel, r)
		}
	}
	if r := e.rel(t, "a/song.mp3"); r.Size != 2 || r.MTime == 0 || r.Name != "song.mp3" {
		t.Errorf("song: %+v", r)
	}
	if r := e.rel(t, "a"); r.Size != 0 {
		t.Errorf("dir size = %d", r.Size)
	}
	kids, err := e.sc.Store.Children("media", "")
	if err != nil || len(kids) != 2 || kids[0].Name != "a" || kids[1].Name != "top.mp4" {
		t.Fatalf("children %v %v", kids, err)
	}
	// image, audio, video probed; subtitle not.
	if n := e.probeJobs(t); n != 3 {
		t.Fatalf("probe jobs = %d", n)
	}
	g, err := e.sc.Store.Get(kids[1].ID)
	if err != nil || g.Rel != "top.mp4" {
		t.Fatalf("get %v %v", g, err)
	}
	if _, err := e.sc.Store.Lookup("media", "nope"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("lookup missing: %v", err)
	}
}

func TestScan_Unchanged_NoNewJobs(t *testing.T) {
	e := setup(t)
	e.write(t, "a/x.mp4", "x")
	e.scan(t)
	e.d.Exec(`UPDATE files SET probed_mtime=mtime`) // as if the probe job had run
	e.d.Exec(`DELETE FROM jobs`)
	e.scan(t)
	if n := e.probeJobs(t); n != 0 {
		t.Fatalf("jobs = %d", n)
	}
}

func TestScan_ChangedFile_Reprobes(t *testing.T) {
	e := setup(t)
	p := e.write(t, "x.mp4", "x")
	e.scan(t)
	e.d.Exec(`DELETE FROM jobs`)
	nt := time.Now().Add(-time.Hour)
	if err := os.Chtimes(p, nt, nt); err != nil {
		t.Fatal(err)
	}
	e.scan(t)
	if n := e.probeJobs(t); n != 1 {
		t.Fatalf("jobs = %d", n)
	}
	if r := e.rel(t, "x.mp4"); r.MTime != nt.UnixMilli() {
		t.Fatalf("mtime %d want %d", r.MTime, nt.UnixMilli())
	}
}

func TestScan_RemovesVanished(t *testing.T) {
	e := setup(t)
	e.write(t, "a/b/c.jpg", "x")
	e.write(t, "a/d.mp3", "x")
	e.write(t, "keep.mp4", "x")
	e.scan(t)
	if err := os.RemoveAll(filepath.Join(e.dir, "a")); err != nil {
		t.Fatal(err)
	}
	e.scan(t)
	if n := e.count(t, `SELECT count(*) FROM files`); n != 1 {
		t.Fatalf("rows = %d", n)
	}
	e.write(t, "z.jpg", "x")
	e.scan(t)
	if err := os.Remove(filepath.Join(e.dir, "z.jpg")); err != nil {
		t.Fatal(err)
	}
	e.scan(t)
	if n := e.count(t, `SELECT count(*) FROM files`); n != 1 {
		t.Fatalf("rows = %d", n)
	}
}

func TestScan_VanishedDirLikeEscaping(t *testing.T) {
	e := setup(t)
	e.write(t, "a_b/f.jpg", "x")
	e.write(t, "axb/f.jpg", "x")
	e.write(t, "a%/f.jpg", "x")
	e.scan(t)
	if err := os.RemoveAll(filepath.Join(e.dir, "a_b")); err != nil {
		t.Fatal(err)
	}
	e.scan(t)
	e.rel(t, "axb")
	e.rel(t, "axb/f.jpg")
	e.rel(t, "a%/f.jpg")
	if _, err := e.sc.Store.Lookup("media", "a_b/f.jpg"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("a_b/f.jpg should be gone: %v", err)
	}
	if err := os.RemoveAll(filepath.Join(e.dir, "a%")); err != nil {
		t.Fatal(err)
	}
	e.scan(t)
	e.rel(t, "axb/f.jpg")
	if n := e.count(t, `SELECT count(*) FROM files`); n != 2 {
		t.Fatalf("rows = %d", n)
	}
}

func TestScan_ItemFolder(t *testing.T) {
	e := setup(t)
	e.write(t, "item/folder.jpg", "x")
	e.write(t, "item/cover.mp4", "x")
	e.write(t, "item/video.mp4", "x")
	e.write(t, "plain/pic.jpg", "x")
	e.scan(t)
	dir := e.rel(t, "item")
	it, ok, err := e.sc.Store.Item(dir.ID)
	if err != nil || !ok {
		t.Fatalf("item %v %v", ok, err)
	}
	want := media.Item{
		FolderImg: e.rel(t, "item/folder.jpg").ID, CoverVideo: e.rel(t, "item/cover.mp4").ID,
		Main: []int64{e.rel(t, "item/video.mp4").ID},
	}
	if !reflect.DeepEqual(it, want) {
		t.Fatalf("got %+v want %+v", it, want)
	}
	var ci sql.NullInt64
	e.d.QueryRow(`SELECT cover_image_id FROM item_folders WHERE dir_id=?`, dir.ID).Scan(&ci)
	if ci.Valid {
		t.Fatal("cover_image_id should be NULL")
	}
	if _, ok, _ := e.sc.Store.Item(e.rel(t, "plain").ID); ok {
		t.Fatal("plain is not an item")
	}
	// Removing the main file drops the item row.
	os.Remove(filepath.Join(e.dir, "item", "video.mp4"))
	e.scan(t)
	if _, ok, _ := e.sc.Store.Item(dir.ID); ok {
		t.Fatal("item row should be removed")
	}
}

func TestScan_SkipsHidden(t *testing.T) {
	e := setup(t)
	e.write(t, ".trash/x.jpg", "x")
	e.write(t, "ok.jpg", "x")
	e.scan(t)
	if n := e.count(t, `SELECT count(*) FROM files`); n != 1 {
		t.Fatalf("rows = %d", n)
	}
	e.sc.ShowHidden = true
	e.scan(t)
	e.rel(t, ".trash/x.jpg")
}

func TestScan_ReprobesBrokenWhenMtimeChanges(t *testing.T) {
	e := setup(t)
	p := e.write(t, "x.mp4", "x")
	nt := time.UnixMilli(200_000)
	os.Chtimes(p, nt, nt)
	e.scan(t)
	id := e.rel(t, "x.mp4").ID
	e.d.Exec(`UPDATE files SET broken='bad', probed_mtime=100 WHERE id=?`, id)
	e.d.Exec(`DELETE FROM jobs`)
	e.scan(t)
	if n := e.probeJobs(t); n != 1 {
		t.Fatalf("mtime differs: jobs = %d", n)
	}
	e.d.Exec(`UPDATE files SET probed_mtime=200000 WHERE id=?`, id)
	e.d.Exec(`DELETE FROM jobs`)
	e.scan(t)
	if n := e.probeJobs(t); n != 0 {
		t.Fatalf("mtime same: jobs = %d", n)
	}
}

func drain(ch <-chan events.Event) []events.Event {
	var out []events.Event
	for {
		select {
		case e := <-ch:
			out = append(out, e)
		default:
			return out
		}
	}
}

func TestScan_PublishesDirEvent(t *testing.T) {
	e := setup(t)
	e.write(t, "a/x.jpg", "x")
	e.write(t, "b/y.jpg", "x")
	e.scan(t)
	ch, unsub := e.bus.Subscribe()
	defer unsub()
	e.scan(t)
	if got := drain(ch); len(got) != 0 {
		t.Fatalf("unchanged scan published %v", got)
	}
	e.write(t, "a/new.jpg", "x")
	e.scan(t)
	got := drain(ch)
	if len(got) != 1 || got[0].Type != "dir" || got[0].Data != "media/a" {
		t.Fatalf("events %v", got)
	}
	e.write(t, "top.jpg", "x")
	e.scan(t)
	got = drain(ch)
	if len(got) != 1 || got[0].Data != "media" {
		t.Fatalf("root events %v", got)
	}
}

func TestScan_NonRecursive(t *testing.T) {
	e := setup(t)
	e.write(t, "a/b/c.jpg", "x")
	if err := e.sc.ScanDir(context.Background(), e.root, "", false); err != nil {
		t.Fatal(err)
	}
	e.rel(t, "a")
	if _, err := e.sc.Store.Lookup("media", "a/b"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("should not descend: %v", err)
	}
}

func TestScan_SymlinkDirNotFollowed(t *testing.T) {
	e := setup(t)
	e.write(t, "real/f.jpg", "x")
	if err := os.Symlink(filepath.Join(e.dir, "real"), filepath.Join(e.dir, "link")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	outside := t.TempDir()
	os.WriteFile(filepath.Join(outside, "o.jpg"), []byte("x"), 0o644)
	os.Symlink(filepath.Join(outside, "o.jpg"), filepath.Join(e.dir, "esc.jpg"))
	e.scan(t)
	e.rel(t, "real/f.jpg")
	if n := e.count(t, `SELECT count(*) FROM files WHERE rel LIKE 'link%' OR rel='esc.jpg'`); n != 0 {
		t.Fatalf("symlinked entries indexed: %d", n)
	}
}

func jpegJSON() []byte {
	return []byte(`{"streams":[{"codec_type":"video","codec_name":"mjpeg","width":640,"height":480}],"format":{"duration":"0"}}`)
}

func TestProbeHandler_PersistsAndCallsBack(t *testing.T) {
	e := setup(t)
	e.write(t, "x.jpg", "x")
	e.scan(t)
	row := e.rel(t, "x.jpg")
	fake := &execx.Fake{Respond: func(string, []string) ([]byte, error) { return jpegJSON(), nil }}
	var got FileRow
	gotPrio := -1
	h := ProbeHandler(e.sc.Store, e.sc.Roots, nil, fake, nil, func(r FileRow, prio int) { got, gotPrio = r, prio })
	if row.Probed {
		t.Fatal("row probed before the probe ran")
	}
	if err := h(context.Background(), jobs.Job{Kind: "probe", TargetID: row.ID, Priority: jobs.PrioVisible}); err != nil {
		t.Fatal(err)
	}
	if got.ID != row.ID || got.Width != 640 || got.Height != 480 || !got.Probed {
		t.Fatalf("callback row %+v", got)
	}
	if gotPrio != jobs.PrioVisible {
		t.Fatalf("callback priority %d want %d", gotPrio, jobs.PrioVisible)
	}
	if !e.rel(t, "x.jpg").Probed {
		t.Fatal("Lookup does not report Probed")
	}
	var codecs string
	var pm int64
	e.d.QueryRow(`SELECT codecs, probed_mtime FROM files WHERE id=?`, row.ID).Scan(&codecs, &pm)
	var c map[string]string
	if err := json.Unmarshal([]byte(codecs), &c); err != nil || c["video"] != "mjpeg" {
		t.Fatalf("codecs %q %v", codecs, err)
	}
	if pm != row.MTime {
		t.Fatalf("probed_mtime %d want %d", pm, row.MTime)
	}
	// Missing row is not an error; nil callback is allowed.
	if err := ProbeHandler(e.sc.Store, e.sc.Roots, nil, fake, nil, nil)(context.Background(), jobs.Job{TargetID: 9999}); err != nil {
		t.Fatal(err)
	}
	if err := ProbeHandler(e.sc.Store, e.sc.Roots, nil, fake, nil, nil)(context.Background(), jobs.Job{TargetID: row.ID}); err != nil {
		t.Fatal(err)
	}
}

func TestProbeHandler_CanceledNotPersisted(t *testing.T) {
	e := setup(t)
	e.write(t, "x.jpg", "x")
	e.scan(t)
	row := e.rel(t, "x.jpg")
	ctx, cancel := context.WithCancel(context.Background())
	fake := &execx.Fake{Respond: func(string, []string) ([]byte, error) {
		cancel()
		return nil, ctx.Err()
	}}
	called := false
	h := ProbeHandler(e.sc.Store, e.sc.Roots, nil, fake, nil, func(FileRow, int) { called = true })
	err := h(ctx, jobs.Job{Kind: "probe", TargetID: row.ID})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if called {
		t.Fatal("callback must not run")
	}
	var pm, w sql.NullInt64
	e.d.QueryRow(`SELECT probed_mtime, width FROM files WHERE id=?`, row.ID).Scan(&pm, &w)
	if pm.Valid || w.Valid {
		t.Fatal("canceled probe was persisted")
	}
}

func TestScan_CaseSensitiveSiblingDelete(t *testing.T) {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		t.Skip("needs a case-sensitive filesystem")
	}
	e := setup(t)
	e.write(t, "Foo/x.jpg", "x")
	e.write(t, "foo/y.jpg", "x")
	e.scan(t)
	id := e.rel(t, "foo/y.jpg").ID
	if err := os.RemoveAll(filepath.Join(e.dir, "Foo")); err != nil {
		t.Fatal(err)
	}
	e.scan(t)
	if got := e.rel(t, "foo/y.jpg").ID; got != id {
		t.Fatalf("foo/y.jpg id changed %d -> %d", id, got)
	}
	if _, err := e.sc.Store.Lookup("media", "Foo/x.jpg"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("Foo/x.jpg should be gone: %v", err)
	}
}

func TestScan_UnprobedRowGetsEnqueued(t *testing.T) {
	e := setup(t)
	e.write(t, "x.mp4", "x")
	e.scan(t)
	e.d.Exec(`DELETE FROM jobs`)
	if n := e.count(t, `SELECT count(*) FROM files WHERE probed_mtime IS NULL`); n != 1 {
		t.Fatalf("setup: %d", n)
	}
	e.scan(t)
	if n := e.probeJobs(t); n != 1 {
		t.Fatalf("jobs = %d", n)
	}
}

func TestScan_ScanDirOnVanishedDir(t *testing.T) {
	e := setup(t)
	e.write(t, "a/b/x.jpg", "x")
	e.scan(t)
	if err := os.RemoveAll(filepath.Join(e.dir, "a", "b")); err != nil {
		t.Fatal(err)
	}
	ch, unsub := e.bus.Subscribe()
	defer unsub()
	if err := e.sc.ScanDir(context.Background(), e.root, "a/b", false); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"a/b", "a/b/x.jpg"} {
		if _, err := e.sc.Store.Lookup("media", rel); !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("%s should be gone: %v", rel, err)
		}
	}
	e.rel(t, "a")
	got := drain(ch)
	if len(got) != 1 || got[0].Type != "dir" || got[0].Data != "media/a" {
		t.Fatalf("events %v", got)
	}
}

func TestFileRow_ProbedTracksMTime(t *testing.T) {
	e := setup(t)
	p := e.write(t, "v.mp4", "x")
	e.scan(t)
	row := e.rel(t, "v.mp4")
	if row.Probed {
		t.Fatal("new row must be unprobed")
	}
	e.d.Exec(`UPDATE files SET probed_mtime=mtime WHERE id=?`, row.ID)
	if !e.rel(t, "v.mp4").Probed {
		t.Fatal("probed_mtime=mtime must be Probed")
	}
	kids, err := e.sc.Store.Children("media", "")
	if err != nil || len(kids) != 1 || !kids[0].Probed {
		t.Fatalf("Children %+v %v", kids, err)
	}
	if g, err := e.sc.Store.Get(row.ID); err != nil || !g.Probed {
		t.Fatalf("Get %+v %v", g, err)
	}
	later := time.UnixMilli(row.MTime).Add(5 * time.Second)
	if err := os.Chtimes(p, later, later); err != nil {
		t.Fatal(err)
	}
	e.scan(t)
	if e.rel(t, "v.mp4").Probed {
		t.Fatal("changed file must be unprobed again")
	}
}

func TestProbeHandler_PublishesCoalescedParentDirEvent(t *testing.T) {
	old := probeEventWindow
	probeEventWindow = 100 * time.Millisecond
	t.Cleanup(func() { probeEventWindow = old })
	e := setup(t)
	for _, n := range []string{"a/x.jpg", "a/y.jpg", "a/z.jpg", "top.jpg"} {
		e.write(t, n, "x")
	}
	e.scan(t)
	fake := &execx.Fake{Respond: func(string, []string) ([]byte, error) { return jpegJSON(), nil }}
	ch, unsub := e.bus.Subscribe()
	defer unsub()
	h := ProbeHandler(e.sc.Store, e.sc.Roots, nil, fake, e.bus, nil)
	for _, n := range []string{"a/x.jpg", "a/y.jpg", "a/z.jpg", "top.jpg"} {
		if err := h(context.Background(), jobs.Job{Kind: "probe", TargetID: e.rel(t, n).ID}); err != nil {
			t.Fatal(err)
		}
	}
	got := map[string]int{}
	deadline := time.After(time.Second)
collect:
	for {
		select {
		case ev := <-ch:
			if ev.Type != "dir" {
				t.Fatalf("event %+v", ev)
			}
			got[ev.Data.(string)]++
		case <-deadline:
			break collect
		}
	}
	if !reflect.DeepEqual(got, map[string]int{"media/a": 1, "media": 1}) {
		t.Fatalf("events %v", got)
	}
	// After the window a new probe publishes again.
	if err := h(context.Background(), jobs.Job{Kind: "probe", TargetID: e.rel(t, "a/x.jpg").ID}); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-ch:
		if ev.Type != "dir" || ev.Data != "media/a" {
			t.Fatalf("event %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("no event after the window")
	}
}

// fakeGate records MarkOffline calls. It never changes state on its own (the
// real Monitor may flip a volume back online), so repeated scans exercise the
// guards again.
type fakeGate struct {
	mu      sync.Mutex
	offline map[string]bool // "root/name"
	marks   []string        // "root/name/reason"
}

func (g *fakeGate) Online(root, name string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return !g.offline[root+"/"+name]
}

func (g *fakeGate) MarkOffline(root, name, reason string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.marks = append(g.marks, root+"/"+name+"/"+reason)
}

func (g *fakeGate) set(root, name string, online bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.offline == nil {
		g.offline = map[string]bool{}
	}
	g.offline[root+"/"+name] = !online
}

func (g *fakeGate) marked() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.marks...)
}

func withGate(e *env) *fakeGate {
	g := &fakeGate{}
	e.sc.Gate = g
	return g
}

func removable(e *env) {
	e.root.Removable = true
	e.sc.Roots = pathsafe.New([]config.Root{e.root})
}

func (e *env) rows(t *testing.T) int {
	return e.count(t, `SELECT count(*) FROM files`)
}

func TestScan_EmptyVolumeMarksOffline(t *testing.T) {
	e := setup(t)
	g := withGate(e)
	for _, n := range []string{"a.mp4", "b.mp4", "c.jpg", "d.mp3", "e.jpg"} {
		e.write(t, n, "x")
	}
	e.scan(t)
	if n := e.rows(t); n != 5 {
		t.Fatalf("rows = %d", n)
	}
	ents, _ := os.ReadDir(e.dir)
	for _, ent := range ents {
		if err := os.Remove(filepath.Join(e.dir, ent.Name())); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 2; i++ { // idempotent: a repeat deletes nothing and does not error
		e.scan(t)
		if n := e.rows(t); n != 5 {
			t.Fatalf("pass %d: rows = %d, want 5", i, n)
		}
	}
	if m := g.marked(); len(m) != 2 || m[0] != "media//empty" || m[1] != "media//empty" {
		t.Fatalf("marks %v", m)
	}
}

func TestScan_MissingRootMarksOffline(t *testing.T) {
	e := setup(t)
	g := withGate(e)
	e.write(t, "a.mp4", "x")
	e.scan(t)
	if err := os.RemoveAll(e.dir); err != nil {
		t.Fatal(err)
	}
	e.scan(t)
	e.rel(t, "a.mp4")
	if m := g.marked(); len(m) != 1 || m[0] != "media//missing" {
		t.Fatalf("marks %v", m)
	}
}

func TestScan_RemovableLabelVanishedKeepsRows(t *testing.T) {
	e := setup(t)
	removable(e)
	g := withGate(e)
	e.write(t, "USB1/Films/Item B/b.mp4", "x")
	e.write(t, "USB2/c.mp4", "x")
	e.scan(t)
	usb1 := `SELECT count(*) FROM files WHERE rel='USB1' OR rel LIKE 'USB1/%'`
	before := e.count(t, usb1)
	if before != 4 {
		t.Fatalf("USB1 rows = %d", before)
	}
	if err := os.Rename(filepath.Join(e.dir, "USB1"), filepath.Join(e.dir, ".away")); err != nil {
		t.Fatal(err)
	}
	e.scan(t)
	if n := e.count(t, usb1); n != before {
		t.Fatalf("USB1 rows after = %d, want %d", n, before)
	}
	if m := g.marked(); len(m) != 1 || m[0] != "media/USB1/missing" {
		t.Fatalf("marks %v", m)
	}
	e.rel(t, "USB2/c.mp4")
}

func TestScan_RemovableLabelMissingOnDirectScan(t *testing.T) {
	e := setup(t)
	removable(e)
	g := withGate(e)
	e.write(t, "USB1/Films/b.mp4", "x")
	e.scan(t)
	if err := os.RemoveAll(filepath.Join(e.dir, "USB1")); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"USB1", "USB1/Films"} {
		if err := e.sc.ScanDir(context.Background(), e.root, rel, true); err != nil {
			t.Fatal(err)
		}
	}
	if n := e.rows(t); n != 3 {
		t.Fatalf("rows = %d, want 3", n)
	}
	if m := g.marked(); len(m) != 2 || m[0] != "media/USB1/missing" || m[1] != "media/USB1/missing" {
		t.Fatalf("marks %v", m)
	}
}

func TestScan_OfflineVolumeSkipped(t *testing.T) {
	e := setup(t)
	removable(e)
	g := withGate(e)
	p := e.write(t, "USB1/Films/a.mp4", "x")
	e.write(t, "USB1/Films/b.mp4", "x")
	e.scan(t)
	g.set("media", "USB1", false)
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"USB1", "USB1/Films"} {
		if err := e.sc.ScanDir(context.Background(), e.root, rel, true); err != nil {
			t.Fatal(err)
		}
	}
	e.rel(t, "USB1/Films/a.mp4")
	if m := g.marked(); len(m) != 0 {
		t.Fatalf("marks %v", m)
	}
}

func TestScan_RealDeleteInsideOnlineVolumeStillWorks(t *testing.T) {
	e := setup(t)
	removable(e)
	g := withGate(e)
	e.write(t, "USB1/Films/Item A/a.mp4", "x")
	e.write(t, "USB1/Films/Item B/b.mp4", "x")
	e.scan(t)
	if err := os.RemoveAll(filepath.Join(e.dir, "USB1", "Films", "Item B")); err != nil {
		t.Fatal(err)
	}
	e.scan(t)
	for _, rel := range []string{"USB1/Films/Item B", "USB1/Films/Item B/b.mp4"} {
		if _, err := e.sc.Store.Lookup("media", rel); !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("%s should be gone: %v", rel, err)
		}
	}
	e.rel(t, "USB1/Films/Item A/a.mp4")
	// A direct rescan of a vanished folder also deletes, since the drive is there.
	e.write(t, "USB1/Films/Item C/c.mp4", "x")
	e.scan(t)
	if err := os.RemoveAll(filepath.Join(e.dir, "USB1", "Films", "Item C")); err != nil {
		t.Fatal(err)
	}
	if err := e.sc.ScanDir(context.Background(), e.root, "USB1/Films/Item C", true); err != nil {
		t.Fatal(err)
	}
	if _, err := e.sc.Store.Lookup("media", "USB1/Films/Item C"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("Item C should be gone: %v", err)
	}
	if m := g.marked(); len(m) != 0 {
		t.Fatalf("marks %v", m)
	}
}

func TestScan_VanishedDirOnEmptiedVolumeKept(t *testing.T) {
	e := setup(t)
	removable(e)
	g := withGate(e)
	e.write(t, "USB1/Films/Item A/a.mp4", "x")
	e.scan(t)
	// The drive is pulled: its mount point stays behind, empty.
	if err := os.RemoveAll(filepath.Join(e.dir, "USB1", "Films")); err != nil {
		t.Fatal(err)
	}
	if err := e.sc.ScanDir(context.Background(), e.root, "USB1/Films/Item A", true); err != nil {
		t.Fatal(err)
	}
	if n := e.rows(t); n != 4 {
		t.Fatalf("rows = %d, want 4", n)
	}
	if m := g.marked(); len(m) != 1 || m[0] != "media/USB1/empty" {
		t.Fatalf("marks %v", m)
	}
}

func TestScan_DrivePulledMidScanKeepsRows(t *testing.T) {
	e := setup(t)
	removable(e)
	g := withGate(e)
	a := e.write(t, "USB1/Films/a.mp4", "x")
	e.write(t, "USB1/Films/b.mp4", "x")
	e.scan(t)
	if err := os.Remove(a); err != nil {
		t.Fatal(err)
	}
	// The drive goes after Films was listed but before its deletions apply.
	e.sc.beforeDeletes = func() {
		if err := os.RemoveAll(filepath.Join(e.dir, "USB1", "Films")); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.sc.ScanDir(context.Background(), e.root, "USB1/Films", false); err != nil {
		t.Fatal(err)
	}
	e.rel(t, "USB1/Films/a.mp4")
	if m := g.marked(); len(m) != 1 || m[0] != "media/USB1/empty" {
		t.Fatalf("marks %v", m)
	}
}

func TestScan_UnreadableEntryKeepsRow(t *testing.T) {
	e := setup(t)
	for _, n := range []string{"a.mp4", "b.mp4", "c.mp4"} {
		e.write(t, n, "x")
	}
	e.scan(t)
	e.sc.entryInfo = func(ent fs.DirEntry) (fs.FileInfo, error) {
		switch ent.Name() {
		case "b.mp4":
			return nil, syscall.EIO
		case "c.mp4":
			return nil, fs.ErrNotExist // vanished mid-scan
		}
		return ent.Info()
	}
	e.scan(t)
	e.rel(t, "a.mp4")
	e.rel(t, "b.mp4")
	if _, err := e.sc.Store.Lookup("media", "c.mp4"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("c.mp4 should be gone: %v", err)
	}
}

func TestScan_VolumeTopWithOnlyLinkNotEmpty(t *testing.T) {
	e := setup(t)
	removable(e)
	g := withGate(e)
	e.write(t, "USB1/Films/a.mp4", "x")
	e.scan(t)
	if err := os.RemoveAll(filepath.Join(e.dir, "USB1", "Films")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(e.dir, "nowhere"), filepath.Join(e.dir, "USB1", "link")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := e.sc.ScanDir(context.Background(), e.root, "USB1", true); err != nil {
		t.Fatal(err)
	}
	// The Monitor sees one visible entry, so the scanner must not force "empty";
	// the drive is online and Films really went.
	if m := g.marked(); len(m) != 0 {
		t.Fatalf("marks %v", m)
	}
	if _, err := e.sc.Store.Lookup("media", "USB1/Films"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("USB1/Films should be gone: %v", err)
	}
}

func TestScan_OfflineWarnsOnlyOnTransition(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	e := setup(t)
	g := withGate(e)
	e.write(t, "a.mp4", "x")
	e.scan(t)
	if err := os.Remove(filepath.Join(e.dir, "a.mp4")); err != nil {
		t.Fatal(err)
	}
	e.scan(t) // online -> offline: warn
	g.set("media", "", false)
	e.sc.markOffline(e.root, "", "empty") // already offline: debug
	out := buf.String()
	if strings.Count(out, "level=WARN msg=\"index: volume offline") != 1 ||
		strings.Count(out, "level=DEBUG msg=\"index: volume offline") != 1 {
		t.Fatalf("log:\n%s", out)
	}
}

func TestScan_ReconnectKeepsIDsNoProbe(t *testing.T) {
	e := setup(t)
	removable(e)
	g := withGate(e)
	e.write(t, "USB1/Films/a.mp4", "x")
	e.write(t, "USB1/Films/b.jpg", "x")
	e.scan(t)
	for _, q := range []string{`UPDATE files SET probed_mtime=mtime WHERE is_dir=0`, `DELETE FROM jobs`} {
		if _, err := e.d.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	type snap struct {
		id     int64
		probed sql.NullInt64
	}
	read := func() map[string]snap {
		rows, err := e.d.Query(`SELECT rel, id, probed_mtime FROM files`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		out := map[string]snap{}
		for rows.Next() {
			var rel string
			var s snap
			if err := rows.Scan(&rel, &s.id, &s.probed); err != nil {
				t.Fatal(err)
			}
			out[rel] = s
		}
		return out
	}
	before := read()
	usb, away := filepath.Join(e.dir, "USB1"), filepath.Join(e.dir, ".away")
	if err := os.Rename(usb, away); err != nil {
		t.Fatal(err)
	}
	e.scan(t)
	g.set("media", "USB1", false)
	e.scan(t)
	if err := os.Rename(away, usb); err != nil { // same files, same mtimes
		t.Fatal(err)
	}
	g.set("media", "USB1", true)
	if err := e.sc.ScanDir(context.Background(), e.root, "USB1", true); err != nil {
		t.Fatal(err)
	}
	e.scan(t)
	if after := read(); !reflect.DeepEqual(before, after) {
		t.Fatalf("rows changed:\nbefore %v\nafter  %v", before, after)
	}
	if n := e.probeJobs(t); n != 0 {
		t.Fatalf("probe jobs = %d, want 0", n)
	}
}

func TestScan_AddedAtSetOnInsertOnly(t *testing.T) {
	e := setup(t)
	p := e.write(t, "a.mp4", "x")
	lo := time.Now().UnixMilli()
	e.scan(t)
	hi := time.Now().UnixMilli()
	r := e.rel(t, "a.mp4")
	if r.AddedAt < lo || r.AddedAt > hi {
		t.Fatalf("added_at %d not in [%d,%d]", r.AddedAt, lo, hi)
	}
	nt := time.Now().Add(-time.Hour)
	if err := os.Chtimes(p, nt, nt); err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)
	e.scan(t)
	r2 := e.rel(t, "a.mp4")
	if r2.MTime != nt.UnixMilli() {
		t.Fatalf("mtime not updated: %d", r2.MTime)
	}
	if r2.AddedAt != r.AddedAt {
		t.Fatalf("added_at changed %d -> %d", r.AddedAt, r2.AddedAt)
	}
	kids, err := e.sc.Store.Children("media", "")
	if err != nil || len(kids) != 1 || kids[0].AddedAt != r.AddedAt {
		t.Fatalf("children %v %v", kids, err)
	}
}

// A probe whose source is gone (drive unplugged, file removed) is retried
// later; it must not be recorded as broken for the current file version.
func TestProbeHandler_MissingSourceNotPersisted(t *testing.T) {
	e := setup(t)
	p := e.write(t, "gone.mp4", "x")
	e.write(t, "vanish.mp4", "x")
	e.scan(t)
	gone, vanish := e.rel(t, "gone.mp4"), e.rel(t, "vanish.mp4")
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	calls := 0
	fake := &execx.Fake{Respond: func(_ string, args []string) ([]byte, error) {
		calls++
		// The file disappears while ffprobe runs, which then fails.
		os.Remove(args[len(args)-1])
		return nil, &execx.ExitError{Code: 1, Stderr: "No such file or directory"}
	}}
	called := false
	h := ProbeHandler(e.sc.Store, e.sc.Roots, nil, fake, nil, func(FileRow, int) { called = true })
	for _, row := range []FileRow{gone, vanish} {
		if err := h(context.Background(), jobs.Job{Kind: "probe", TargetID: row.ID}); err == nil {
			t.Fatalf("%s: want a retryable error", row.Rel)
		}
		var pm sql.NullInt64
		var broken sql.NullString
		e.d.QueryRow(`SELECT probed_mtime, broken FROM files WHERE id=?`, row.ID).Scan(&pm, &broken)
		if pm.Valid || broken.Valid {
			t.Fatalf("%s: persisted probed_mtime=%v broken=%q", row.Rel, pm, broken.String)
		}
	}
	if calls != 1 || called {
		t.Fatalf("ffprobe calls %d (want 1: none for the missing file), callback %v", calls, called)
	}
}

func TestScan_IgnoresNotes(t *testing.T) {
	e := setup(t)
	e.write(t, "Movie/Movie.mkv", "x")
	e.write(t, "Movie/Movie.NFO", "x")
	e.write(t, "Movie/a.nfo/b.txt", "x") // a folder is no note
	count := func() (n int) {
		t.Helper()
		e.scan(t)
		if err := e.d.QueryRow(`SELECT COUNT(*) FROM files WHERE lower(name)='movie.nfo'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return
	}
	e.sc.ShowHidden = true
	if count() != 1 {
		t.Fatal("shown when asked for")
	}
	e.sc.ShowHidden = false // those known from an earlier version go
	if count() != 0 {
		t.Fatal("still there")
	}
	if _, err := e.sc.Store.Lookup("media", "Movie/a.nfo/b.txt"); err != nil {
		t.Fatal(err)
	}
}

func TestScan_IgnoresTrickplay(t *testing.T) {
	e := setup(t)
	e.sc.ShowHidden = true // even then
	e.write(t, "Movie/Movie.mkv", "x")
	e.write(t, "Movie/Movie.trickplay/320 - 10x10/0.jpg", "x")
	e.write(t, "Movie/.Trickplay/0.jpg", "x")
	e.scan(t)
	var n int
	if err := e.d.QueryRow(`SELECT COUNT(*) FROM files WHERE lower(rel) LIKE '%trickplay%'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d trickplay rows, err %v", n, err)
	}
	if _, err := e.sc.Store.Lookup("media", "Movie/Movie.mkv"); err != nil {
		t.Fatal(err)
	}
}
