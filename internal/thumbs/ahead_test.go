package thumbs

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/davidho/media-explorer/internal/db"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/jobs"
)

func TestAhead_Rests(t *testing.T) {
	e := aheadSetup(t)
	e.add("a.mkv", "video", false)
	e.add("b.mkv", "video", false)
	busy := 0.0
	e.a.Rest, e.a.Others = 3, func() float64 { return busy }
	if got := e.a.pause(4 * time.Second); got != 12*time.Second {
		t.Fatal(got)
	}
	if got := e.a.pause(time.Hour); got != aheadLong {
		t.Fatal(got)
	}
	busy = 0.5
	if got := e.a.pause(time.Second); got != time.Minute {
		t.Fatal("others are busy:", got)
	}
	ctx := context.Background()
	jobsNow := func() (n int) {
		e.g.Store.DB.QueryRow(`SELECT COUNT(*) FROM jobs WHERE kind=?`, AheadJob).Scan(&n)
		return
	}
	if err := e.a.Handler()(ctx, jobs.Job{Arg: "0"}); err != nil {
		t.Fatal(err)
	}
	if err := e.a.Kick(ctx); err != nil || jobsNow() != 0 {
		t.Fatal("it rests:", err, jobsNow())
	}
	e.a.next, busy, e.a.Rest = time.Time{}, 0, 0.000001 // almost no rest: the timer goes on by itself
	if err := e.a.Handler()(ctx, jobs.Job{Arg: "0"}); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(5 * time.Second); jobsNow() == 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("it does not go on")
		}
	}
}

type aheadEnv struct {
	*tenv
	a    *Ahead
	add  func(rel, kind string, art bool) index.FileRow
	made map[string]bool
}

func aheadSetup(t *testing.T) aheadEnv {
	t.Helper()
	e := setup(t, nil)
	d, err := db.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	e.g.Store = index.Store{DB: d}
	q := jobs.New(d, 1)
	a := &Ahead{Gen: e.g, Q: q}
	q.Handle(AheadJob, a.Handler())
	return aheadEnv{e, a, func(rel, kind string, art bool) index.FileRow {
		t.Helper()
		abs := filepath.Join(e.dir, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(abs), 0o755)
		if err := os.WriteFile(abs, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		st, _ := os.Stat(abs)
		parent := filepath.ToSlash(filepath.Dir(rel))
		res, err := d.Exec(`INSERT INTO files(root,rel,parent_rel,name,is_dir,kind,size,mtime,duration_ms,has_embedded_art,probed_mtime)
			VALUES('media',?,?,?,0,?,?,?,100000,?,?)`, rel, parent, filepath.Base(rel), kind, st.Size(), st.ModTime().UnixMilli(), art, st.ModTime().UnixMilli())
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		f, err := e.g.Store.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}, map[string]bool{}}
}

// run does the jobs one after another and answers what they were.
func (e aheadEnv) run(t *testing.T) (did []string) {
	t.Helper()
	e.a.Own = func(f index.FileRow) func() {
		return func() {
			for _, v := range []Variant{V512, Art512, Sprite, Seek} {
				if s := f.Name + " " + string(v); e.g.Exists(f, v) && !e.made[s] {
					e.made[s] = true
					did = append(did, s)
				}
			}
		}
	}
	d := e.g.Store.DB
	h := e.a.Handler()
	for range 100 {
		var j jobs.Job
		if d.QueryRow(`SELECT id, target_id, arg, priority FROM jobs WHERE kind=?`, AheadJob).Scan(&j.ID, &j.TargetID, &j.Arg, &j.Priority) != nil {
			return did
		}
		if j.Priority >= jobs.PrioBackground {
			t.Fatalf("priority %d", j.Priority)
		}
		if err := h(context.Background(), j); err != nil {
			t.Fatal(err)
		}
		d.Exec(`DELETE FROM jobs WHERE id=?`, j.ID)
	}
	t.Fatal("no end")
	return nil
}

func TestAhead_MakesWhatIsMissing(t *testing.T) {
	e := aheadSetup(t)
	ctx := context.Background()
	e.add("a/pic.jpg", "image", false)
	e.add("a/song.mp3", "audio", true)
	e.add("a/plain.mp3", "audio", false)
	e.add("a/notes.txt", "other", false)
	e2 := e.add("s/e2.mkv", "video", false)
	e.add("s/e10.mkv", "video", false)
	e.add("s/e3.mkv", "video", false)
	if _, err := e.g.Store.DB.Exec(`INSERT INTO opened_files(root,rel,at) VALUES('media','s/e2.mkv',?)`, time.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if err := e.a.Kick(ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.a.Kick(ctx); err != nil { // one waits already
		t.Fatal(err)
	}
	var n int
	if e.g.Store.DB.QueryRow(`SELECT COUNT(*) FROM jobs`).Scan(&n); n != 1 {
		t.Fatalf("%d jobs", n)
	}
	st, err := e.a.State(ctx)
	if err != nil || !st.On || st.Stage != "large" || st.All != 5 {
		t.Fatalf("%+v %v", st, err)
	}
	// The newest first; the seek sheet of the video opened, and of the next.
	want := []string{"e3.mkv 512", "e10.mkv 512", "e2.mkv 512", "song.mp3 art512", "pic.jpg 512",
		"e3.mkv sprite", "e10.mkv sprite", "e2.mkv sprite", "e2.mkv seek", "e3.mkv seek"}
	if did := e.run(t); !slices.Equal(did, want) {
		t.Fatalf("did %q", did)
	}
	if !e.g.Exists(e2, Seek) || !e.g.Exists(e2, Sprite) || !e.g.Exists(e2, V512) {
		t.Fatal("not made")
	}
	if st, _ := e.a.State(ctx); st.Stage != "" {
		t.Fatalf("%+v", st)
	}
	// It rests until something is new; then nothing is made twice.
	if e.a.Kick(ctx); !time.Now().Before(e.a.until) {
		t.Fatal("no rest")
	}
	e.add("a/new.jpg", "image", false)
	e.a.Kick(ctx)
	if did := e.run(t); !slices.Equal(did, []string{"new.jpg 512"}) {
		t.Fatalf("did %q", did)
	}
}

func TestAhead_StaysOut(t *testing.T) {
	e := aheadSetup(t)
	ctx := context.Background()
	for i := range 3 {
		e.add(fmt.Sprintf("p%d.jpg", i), "image", false)
	}
	free := int64(1 << 30)
	e.a.Free = func(string) (int64, error) { return free, nil }
	e.a.Kick(ctx)
	if did := e.run(t); len(did) != 0 {
		t.Fatalf("with no room: %q", did)
	}
	free = 1 << 40
	e.a.Resting = func(f index.FileRow) bool { return f.Name != "p1.jpg" }
	e.a.Kick(ctx)
	if did := e.run(t); !slices.Equal(did, []string{"p1.jpg 512"}) {
		t.Fatalf("with a resting drive: %q", did)
	}
	e.a.Resting = nil
	if err := e.a.Turn(ctx, true); err != nil {
		t.Fatal(err)
	}
	e.a.Again()                                  // meanwhile, a drive woke: from the start
	if err := e.a.Turn(ctx, false); err != nil { // one waits: it does nothing
		t.Fatal(err)
	}
	e.run(t)
	if n := len(e.fake.CallsSnapshot()); n != 1 {
		t.Fatalf("%d programs", n)
	}
	if st, _ := e.a.State(ctx); st.On || st.Stage != "" {
		t.Fatalf("%+v", st)
	}
}
