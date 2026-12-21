package dupes

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/db"
	"github.com/davidho/media-explorer/internal/fileops"
	"github.com/davidho/media-explorer/internal/idle"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/jobs"
	"github.com/davidho/media-explorer/internal/pathsafe"
)

type env struct {
	t    *testing.T
	dir  string
	db   *sql.DB
	s    *Service
	scan *index.Scanner
	off  map[string]bool
}

var ctx = context.Background()

func newEnv(t *testing.T, roots ...config.Root) *env {
	dir := t.TempDir()
	d, err := db.Open(filepath.Join(t.TempDir(), "me.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	if roots == nil {
		roots = []config.Root{{Name: "A", Path: "a"}, {Name: "B", Path: "b"}}
	}
	for i := range roots {
		roots[i].Path = filepath.Join(dir, roots[i].Path)
		os.MkdirAll(roots[i].Path, 0o755)
	}
	ps := pathsafe.New(roots)
	e := &env{t: t, dir: dir, db: d, off: map[string]bool{}, scan: &index.Scanner{Store: index.Store{DB: d}, Roots: ps}}
	online := func(root, vol string) bool { return !e.off[root] }
	c, stop := context.WithCancel(ctx)
	t.Cleanup(func() { stop(); time.Sleep(30 * time.Millisecond) })
	q := jobs.New(d, 1)
	e.s = &Service{DB: d, Roots: ps, Online: online, Q: q, Files: &fileops.Service{DB: d, Roots: ps, Scan: e.scan, Online: online}}
	q.Handle(Kind, e.s.Handle)
	q.Hold = func() time.Duration { return e.s.Idle.Left() }
	q.Start(c)
	return e
}

func (e *env) write(p, data string) {
	abs := filepath.Join(e.dir, filepath.FromSlash(p))
	os.MkdirAll(filepath.Dir(abs), 0o755)
	if err := os.WriteFile(abs, []byte(data), 0o644); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) search() Status {
	e.t.Helper()
	if err := e.scan.ScanAll(ctx); err != nil {
		e.t.Fatal(err)
	}
	if err := e.s.Start(1, true); err != nil {
		e.t.Fatal(err)
	}
	for range 2000 {
		st, err := e.s.Status()
		if err != nil {
			e.t.Fatal(err)
		}
		if st.State != "running" {
			return st
		}
		time.Sleep(5 * time.Millisecond)
	}
	e.t.Fatal("never done")
	return Status{}
}

func (e *env) groups() [][]string {
	e.t.Helper()
	list, _, err := e.s.Groups(ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	out := [][]string{}
	for _, g := range list {
		var in []string
		for _, m := range g.Members {
			in = append(in, m.Row.Root+"/"+m.Row.Rel)
		}
		out = append(out, in)
	}
	return out
}

func (e *env) want(got, want any) {
	e.t.Helper()
	if !reflect.DeepEqual(got, want) {
		e.t.Fatalf("got %v, want %v", got, want)
	}
}

func (e *env) there(p string) bool {
	_, err := os.Stat(filepath.Join(e.dir, filepath.FromSlash(p)))
	return err == nil
}

var big = strings.Repeat("0123456789abcdef", 60000) // about 1 MB

func TestSearch(t *testing.T) {
	e := newEnv(t)
	e.write("a/x/big.mkv", big)
	e.write("b/other name.mkv", big)
	// The same size, start, middle and end, and yet another file.
	sly := []byte(big)
	sly[200_000] = 'X'
	e.write("a/sly.mkv", string(sly))
	e.write("a/s1.txt", "small")
	e.write("a/s2.txt", "small")
	e.write("b/s3.txt", "smalL")
	e.write("a/empty1", "")
	e.write("a/empty2", "")
	e.s.turn = time.Nanosecond // a new turn for each piece of the way
	e.s.turn = 3 * time.Millisecond
	st := e.search()
	e.want(st.State, "done")
	e.want(e.groups(), [][]string{{"A/x/big.mkv", "B/other name.mkv"}, {"A/s1.txt", "A/s2.txt"}})
	_, wasted, _ := e.s.Groups(ctx)
	e.want(wasted, int64(len(big)+5))

	// What changed since is no longer called the same.
	time.Sleep(5 * time.Millisecond)
	e.write("a/s2.txt", "Small")
	e.scan.ScanAll(ctx)
	e.want(e.groups(), [][]string{{"A/x/big.mkv", "B/other name.mkv"}})
}

func TestDelete_OneAlwaysStays(t *testing.T) {
	e := newEnv(t)
	e.write("a/1.mkv", big)
	e.write("a/2.mkv", big)
	e.write("b/3.mkv", big)
	e.search()
	del := func(paths ...string) *fileops.Result {
		t.Helper()
		r, err := e.s.Delete(ctx, paths, false)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := del("A/1.mkv", "A/2.mkv", "B/3.mkv")
	if len(r.Failed) != 3 || len(r.Done) != 0 {
		t.Fatalf("%+v", r)
	}
	// The one left is on a drive that is away.
	e.off["B"] = true
	if r = del("A/1.mkv", "A/2.mkv"); len(r.Failed) != 2 {
		t.Fatalf("%+v", r)
	}
	e.off["B"] = false
	// The one left was changed behind the app's back.
	e.write("b/3.mkv", big[:len(big)-1]+"!")
	if r = del("A/1.mkv", "A/2.mkv"); len(r.Failed) != 2 {
		t.Fatalf("%+v", r)
	}
	if r = del("A/1.mkv"); len(r.Done) != 1 || !e.there("a/Delete/1.mkv") || !e.there("a/2.mkv") {
		t.Fatalf("%+v", r)
	}
	if r = del("A/2.mkv"); len(r.Failed) != 1 || !e.there("a/2.mkv") {
		t.Fatalf("%+v", r)
	}
	if r = del("A/nope.mkv"); len(r.Failed) != 1 {
		t.Fatalf("%+v", r)
	}
}

// A folder that belongs to two roots holds one file, not two.
func TestSameFileTwice(t *testing.T) {
	e := newEnv(t, config.Root{Name: "A", Path: "a"}, config.Root{Name: "In", Path: "a/in"})
	e.write("a/in/1.mkv", big)
	if err := os.Link(filepath.Join(e.dir, "a/in/1.mkv"), filepath.Join(e.dir, "a/link.mkv")); err != nil {
		t.Log("no hard links here: ", err)
	}
	e.search()
	e.want(e.groups(), [][]string{})
	// Even if the disk could not tell when they were read.
	e.db.Exec(`UPDATE file_hashes SET disk_id=''`)
	r, err := e.s.Delete(ctx, []string{"A/in/1.mkv"}, false)
	if err != nil || len(r.Done) != 0 || !e.there("a/in/1.mkv") {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestOfflineAndStop(t *testing.T) {
	e := newEnv(t)
	e.write("a/1.mkv", big)
	e.write("b/2.mkv", big)
	e.scan.ScanAll(ctx)
	e.off["B"] = true
	st := e.search()
	e.want(st.Skipped, int64(1))
	e.want(e.groups(), [][]string{})
	e.off["B"] = false
	e.search()
	e.want(len(e.groups()), 1)

	// Somebody uses the app: it waits, and can be stopped.
	e.s.Idle = idle.New(time.Hour)
	e.s.Idle.Touch()
	e.s.Start(1, false)
	time.Sleep(50 * time.Millisecond)
	st, _ = e.s.Status()
	if st.State != "running" || !st.Waiting {
		t.Fatalf("%+v", st)
	}
	e.s.Stop()
	st, _ = e.s.Status()
	e.want(st.State, "stopped")
}

// A file read in several turns, with the app restarted in between, gets the
// fingerprint it gets in one go.
func TestFull_InTurns(t *testing.T) {
	e := newEnv(t)
	long := strings.Repeat(big, 5)
	e.write("a/1.mkv", long)
	e.write("b/2.mkv", long)
	e.scan.ScanAll(ctx)
	st := Status{MinSize: 1, run: 7}
	e.db.Exec(`INSERT INTO dupe_run(id, run, state, min_size, now, started_at) VALUES(1,7,'x',1,1,0)`)
	n := 0
	for {
		c, stop := context.WithDeadline(ctx, time.Now().Add(2*time.Millisecond))
		more, err := e.s.work(c, st)
		stop()
		e.db.QueryRow(`SELECT stage FROM dupe_run`).Scan(&st.Stage)
		if err == nil && !more {
			break
		}
		if n++; n > 5000 {
			t.Fatal("no end")
		}
	}
	e.want(len(e.groups()), 1)
	var full string
	e.db.QueryRow(`SELECT DISTINCT full FROM file_hashes`).Scan(&full)
	e.db.Exec(`DELETE FROM file_hashes`)
	e.search()
	var again string
	e.db.QueryRow(`SELECT DISTINCT full FROM file_hashes`).Scan(&again)
	e.want(full, again)
}

func TestWorks(t *testing.T) {
	e := newEnv(t)
	e.write("a/RJ1/1.mp3", "xx")
	e.write("b/copy/1.mp3", "xxxx")
	e.write("a/ABC-1/ABC-1.mp4", "x")
	e.write("b/empty/.keep", "")
	e.scan.ScanAll(ctx)
	for _, w := range [][3]string{{"A", "RJ1", "RJ1"}, {"B", "copy", "RJ1"}, {"B", "empty", "RJ1"}, {"A", "ABC-1", "ABC-1"}, {"A", "ABC-1/ABC-1.mp4", "ABC-1"}} {
		e.db.Exec(`INSERT INTO works(root, rel, state, code, title, checked_at) VALUES(?,?,'ok',?,'T',1)`, w[0], w[1], w[2])
	}
	list, err := e.s.Works(ctx)
	if err != nil || len(list) != 1 || list[0].Key != "RJ1" || len(list[0].Members) != 2 || list[0].Wasted != 2 {
		t.Fatalf("%+v %v", list, err)
	}
	r, _ := e.s.Delete(ctx, []string{"A/RJ1", "B/copy"}, true)
	e.want(len(r.Failed), 2)
	r, _ = e.s.Delete(ctx, []string{"A/RJ1"}, true)
	if len(r.Done) != 1 || !e.there("a/Delete/RJ1/1.mp3") {
		t.Fatalf("%+v", r)
	}
}
