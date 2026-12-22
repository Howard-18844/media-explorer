package loudness

import (
	"context"
	"errors"
	"math"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/db"
	"github.com/davidho/media-explorer/internal/execx"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/jobs"
	"github.com/davidho/media-explorer/internal/pathsafe"
)

type env struct {
	*Meter
	t   *testing.T
	dir string
	r   *execx.Fake
}

func newEnv(t *testing.T) *env {
	d, err := db.Open(filepath.Join(t.TempDir(), "me.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	dir := t.TempDir()
	r := &execx.Fake{}
	m := &Meter{Store: index.Store{DB: d}, Roots: pathsafe.New([]config.Root{{Name: "m", Path: dir}}), R: r, Q: jobs.New(d, 1)}
	return &env{Meter: m, t: t, dir: dir, r: r}
}

func (e *env) exec(q string, args ...any) {
	e.t.Helper()
	if _, err := e.Store.DB.Exec(q, args...); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) add(rel, kind string, ms int64) index.FileRow {
	e.t.Helper()
	parent := path.Dir(rel)
	if parent == "." {
		parent = ""
	}
	e.exec(`INSERT INTO files(root,rel,parent_rel,name,is_dir,kind,size,mtime,duration_ms) VALUES('m',?,?,?,?,?,5,7,?)`,
		rel, parent, path.Base(rel), kind == "dir", kind, ms)
	p := filepath.Join(e.dir, filepath.FromSlash(rel))
	if kind == "dir" {
		os.MkdirAll(p, 0o755)
	} else {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("sound"), 0o600)
	}
	f, err := e.Store.Lookup("m", rel)
	if err != nil {
		e.t.Fatal(err)
	}
	return f
}

func (e *env) of(f index.FileRow, queue bool) Work {
	e.t.Helper()
	w, err := e.Of(context.Background(), f, queue)
	if err != nil {
		e.t.Fatal(err)
	}
	return w
}

func (e *env) queued() (n int) {
	e.Store.DB.QueryRow(`SELECT COUNT(*) FROM jobs WHERE kind='loudness' AND priority<10`).Scan(&n)
	return n
}

func TestLast(t *testing.T) {
	if v, ok := last("frame:0\nlavfi.r128.I=-70.000\nframe:1\nlavfi.r128.I=-21.991\n"); !ok || v != -21.991 {
		t.Error(v, ok)
	}
	for _, s := range []string{"", "lavfi.r128.I=-70.000\n", "lavfi.r128.I=nan\n", "lavfi.r128.I=-inf\n"} {
		if _, ok := last(s); ok {
			t.Errorf("%q is no loudness", s)
		}
	}
}

func TestWorkIsMeasuredAsAWhole(t *testing.T) {
	e := newEnv(t)
	e.add("RJ123456 Rain", "dir", 0)
	e.add("RJ123456 Rain/mp3", "dir", 0)
	loud := e.add("RJ123456 Rain/mp3/01.mp3", "audio", 1000)
	quiet := e.add("RJ123456 Rain/bonus/02.mp3", "audio", 3000)
	silent := e.add("RJ123456 Rain/bonus/03.mp3", "audio", 9000)
	e.add("RJ123456 Rain/cover.mp4", "video", 1000)
	e.add("RJ123456 Rain2/01.mp3", "audio", 1000) // shares the start of the name only
	e.r.Respond = func(_ string, args []string) ([]byte, error) {
		switch {
		case strings.Contains(strings.Join(args, " "), "01.mp3"):
			return []byte("lavfi.r128.I=-20.0\n"), nil
		case strings.Contains(strings.Join(args, " "), "02.mp3"):
			return []byte("lavfi.r128.I=-40.0\n"), nil
		}
		return []byte("lavfi.r128.I=-70.0\n"), nil
	}
	if w := e.of(loud, true); w.LUFS != nil || w.Total != 3 || w.Measured != 0 || w.Path != "m/RJ123456 Rain" {
		t.Fatalf("%+v", w)
	}
	if e.queued() != 3 {
		t.Fatalf("queued %d", e.queued())
	}
	h := e.Handler()
	run := func(f index.FileRow) {
		if err := h(context.Background(), jobs.Job{TargetID: f.ID}); err != nil {
			t.Fatal(err)
		}
	}
	run(loud)
	run(quiet)
	if w := e.of(loud, false); w.LUFS != nil || w.Measured != 2 {
		t.Errorf("half measured, no answer yet: %+v", w)
	}
	run(silent)
	w := e.of(quiet, true)
	// (1 s at -20 and 3 s at -40) over 4 s; the silent one does not count.
	want := 10 * math.Log10((0.01+3*0.0001)/4)
	if w.LUFS == nil || math.Abs(*w.LUFS-want) > 0.06 {
		t.Fatalf("%+v, want %.2f", w, want)
	}
	n := len(e.r.CallsSnapshot())
	run(loud)
	if len(e.r.CallsSnapshot()) != n {
		t.Error("measured twice")
	}
	e.exec(`UPDATE files SET mtime=8 WHERE id=?`, loud.ID)
	if w := e.of(quiet, false); w.LUFS != nil {
		t.Error("a changed file must be measured anew")
	}
}

func TestWhatIsAWork(t *testing.T) {
	e := newEnv(t)
	e.add("Films", "dir", 0)
	film := e.add("Films/a.mkv", "video", 1)
	e.add("Films/b.mkv", "video", 1)
	e.add("Album", "dir", 0)
	song := e.add("Album/1.mp3", "audio", 1)
	top := e.add("top.mp3", "audio", 1)
	show := e.add("Show", "dir", 0)
	ep := e.add("Show/e1.mkv", "video", 1)
	e.exec(`INSERT INTO item_folders(dir_id,main_ids) VALUES(?,?)`, show.ID, "[]")
	e.add("Looked up", "dir", 0)
	deep := e.add("Looked up/a/b/1.wav", "audio", 1)
	e.exec(`INSERT INTO works(root,rel,source,code,title,state,checked_at) VALUES('m','Looked up','dlsite','RJ1','t','ok',0)`)
	for i := range looseMax + 1 {
		e.add("Pile/"+strings.Repeat("x", i+1)+".mp3", "audio", 1)
	}
	loose, _ := e.Store.Lookup("m", "Pile/x.mp3")
	for f, want := range map[index.FileRow]string{film: "m/Films/a.mkv", song: "m/Album", top: "m/top.mp3", ep: "m/Show", deep: "m/Looked up", loose: "m/Pile/x.mp3"} {
		if got := e.of(f, false).Path; got != want {
			t.Errorf("%s belongs to %s, want %s", f.Rel, got, want)
		}
	}
}

func TestFailures(t *testing.T) {
	e := newEnv(t)
	bad := e.add("a/bad.mp3", "audio", 1)
	gone := e.add("a/gone.mp3", "audio", 1)
	os.Remove(filepath.Join(e.dir, "a", "gone.mp3"))
	h := e.Handler()
	if h(context.Background(), jobs.Job{TargetID: gone.ID}) == nil {
		t.Error("a file that is not there must be tried again")
	}
	e.r.Respond = func(string, []string) ([]byte, error) { return nil, errors.New("no ffmpeg") }
	if h(context.Background(), jobs.Job{TargetID: bad.ID}) == nil {
		t.Error("ffmpeg missing is not the file's fault")
	}
	e.r.Respond = func(string, []string) ([]byte, error) { return nil, &execx.ExitError{Code: -1, Signaled: true} }
	if h(context.Background(), jobs.Job{TargetID: bad.ID}) == nil {
		t.Error("ffmpeg being killed is not the file's fault")
	}
	e.r.Respond = func(string, []string) ([]byte, error) { return nil, &execx.ExitError{Code: 1} }
	if err := h(context.Background(), jobs.Job{TargetID: bad.ID}); err != nil {
		t.Error(err)
	}
	if w := e.of(bad, false); w.Measured != 1 || w.LUFS != nil {
		t.Errorf("written off without a value: %+v", w)
	}
	if err := h(context.Background(), jobs.Job{TargetID: 999}); err != nil {
		t.Error("a deleted file is no error:", err)
	}
}

func TestGoesThroughTheLibraryOnlyWhenWanted(t *testing.T) {
	e := newEnv(t)
	a := e.add("a.mp3", "audio", 1)
	e.add("b.mkv", "video", 1)
	b := e.add("c.mp3", "audio", 1)
	e.r.Respond = func(string, []string) ([]byte, error) { return []byte("lavfi.r128.I=-20.0\n"), nil }
	ctx := context.Background()
	if err := e.Kick(ctx); err != nil || e.queued() != 0 {
		t.Fatal("nobody asked", err)
	}
	e.exec(`INSERT INTO user_settings(user_id,key,value) VALUES(1,'sound','{"match":{"on":true}}')`)
	if err := e.Kick(ctx); err != nil || e.queued() != 1 {
		t.Fatal("not started", err)
	}
	// A later song that is played, and so queued, first must not hide the earlier ones.
	e.exec(`DELETE FROM jobs`)
	e.of(b, true)
	if err := e.Kick(ctx); err != nil || e.queued() != 2 {
		t.Fatalf("the first song was passed over: %d queued, %v", e.queued(), err)
	}
	e.exec(`DELETE FROM jobs`)
	if err := e.Handler()(ctx, jobs.Job{TargetID: a.ID}); err != nil {
		t.Fatal(err)
	}
	var id int64
	e.Store.DB.QueryRow(`SELECT target_id FROM jobs WHERE state='queued'`).Scan(&id)
	if id != b.ID {
		t.Errorf("next is %d, want the song %d", id, b.ID)
	}
}
