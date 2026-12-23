package fileops

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/pathsafe"
	"github.com/davidho/media-explorer/internal/volumes"
)

// plan is what the user is asked about.
func (e *env) plan(path string) Purging {
	e.t.Helper()
	list, err := e.s.Trash()
	i := slices.IndexFunc(list, func(d Deleted) bool { return d.Path == path })
	if err != nil || i < 0 {
		e.t.Fatalf("%s is not listed: %+v %v", path, list, err)
	}
	return e.s.PlanPurge([]Doomed{{path, list[i].Stamp}})[0]
}

// A file that came deep inside after the question is not removed.
func TestPurge_WholeTreeAsAsked(t *testing.T) {
	e := library(t)
	e.ok(e.s.Delete(ctx, []string{"M/作品"}))
	p := e.plan("M/Delete/作品")
	if p.Files != 4 || p.Error != "" {
		t.Fatalf("%+v", p)
	}
	e.write("M/Delete/作品/音声/new.mp3")
	e.refused(e.s.Purge(ctx, []Doomed{p.Doomed}), "has changed")
	for _, f := range []string{"cover.jpg", "音声/02.mp3", "音声/new.mp3", ".hidden"} {
		e.exists("M/Delete/作品/"+f, true)
	}
	// One that is only other bytes of the same length.
	p = e.plan("M/Delete/作品")
	later := time.Now().Add(time.Second)
	os.Chtimes(e.abs("M/Delete/作品/音声/02.mp3"), later, later)
	e.refused(e.s.Purge(ctx, []Doomed{p.Doomed}), "has changed")
	e.ok(e.s.Purge(ctx, []Doomed{e.plan("M/Delete/作品").Doomed}))
	e.exists("M/Delete/作品", false)
}

// One that comes while the removal is on its way stays too, and what is left
// is said to be only a part.
func TestPurge_CutOff(t *testing.T) {
	e := library(t)
	r := e.ok(e.s.Delete(ctx, []string{"M/作品"}))
	id := e.trashID("M/Delete/作品")
	n := 0
	e.s.purged = func(string) error {
		if n++; n == 4 {
			e.write("M/Delete/作品/音声/new.mp3")
		}
		return nil
	}
	e.refused(e.s.Purge(ctx, []Doomed{e.plan("M/Delete/作品").Doomed}), "Only part of it could be removed")
	e.exists("M/Delete/作品/音声/new.mp3", true)
	e.s.purged = nil
	if list, _ := e.s.Trash(); len(list) != 1 || !list[0].Partial {
		t.Fatalf("%+v", list)
	}
	e.refused(e.s.Restore(ctx, []int64{id}), "Part of it was removed")
	e.refused(e.s.Undo(ctx, r.Batch), "Part of it was removed")
	e.exists("M/作品", false)
	// The rest can go, once asked about again.
	e.ok(e.s.Purge(ctx, []Doomed{e.plan("M/Delete/作品").Doomed}))
	e.exists("M/Delete/作品", false)
}

func (e *env) trashID(path string) int64 {
	list, _ := e.s.Trash()
	for _, d := range list {
		if d.Path == path {
			return d.ID
		}
	}
	return 0
}

// The program ends in the middle of it.
func TestPurge_Crash(t *testing.T) {
	e := library(t)
	e.ok(e.s.Delete(ctx, []string{"M/作品", "M/Film.mkv"}))
	n := 0
	e.s.purged = func(string) error {
		if n++; n == 4 {
			panic("crash")
		}
		return nil
	}
	p := e.plan("M/Delete/作品")
	func() {
		defer func() { recover() }()
		e.s.Purge(ctx, []Doomed{p.Doomed})
	}()
	e.s = &Service{DB: e.db, Roots: e.s.Roots, Scan: e.s.Scan, Online: e.s.Online}
	e.s.Recover()
	e.refused(e.s.Restore(ctx, []int64{e.trashID("M/Delete/作品")}), "Part of it was removed")
	// Nothing gone yet: it is still whole.
	e.s.purged = func(string) error { return errors.New("no") }
	if r := e.s.Purge(ctx, []Doomed{e.plan("M/Delete/Film.mkv").Doomed}); len(r.Failed) != 1 {
		t.Fatalf("%+v", r)
	}
	e.s.purged = nil
	e.ok(e.s.Restore(ctx, []int64{e.trashID("M/Delete/Film.mkv")}))
	e.exists("M/Film.mkv", true)
}

// A folder of the user's own called Delete is media like any other, and
// nothing in it can be removed for good.
func TestUsersOwnDelete(t *testing.T) {
	for _, name := range []string{"Delete", "delete"} {
		e := library(t)
		e.write("M/"+name+"/song.mp3", "R/D1/Delete/x.mp3")
		e.scan()
		e.same("indexed", []string{name + "/song.mp3"}, e.strs(`SELECT rel FROM files WHERE name='song.mp3'`))
		e.ok(e.s.Delete(ctx, []string{"M/Film.mkv"}))
		e.exists("M/Delete (Media Explorer)/Film.mkv", true)
		e.exists("M/"+name+"/song.mp3", true)
		e.scan()
		e.same("still", []string{name + "/song.mp3"}, e.strs(`SELECT rel FROM files WHERE root='M' AND name IN ('song.mp3','Film.mkv')`))
		e.refused(e.purge("M/"+name+"/song.mp3"), "Only what this app put")
		if list, _ := e.s.Trash(); len(list) != 1 {
			t.Fatalf("%+v", list)
		}
		// It can be deleted itself.
		r := e.ok(e.s.Delete(ctx, []string{"M/" + name}))
		e.exists("M/Delete (Media Explorer)/"+name+"/song.mp3", true)
		e.ok(e.s.Undo(ctx, r.Batch))
		e.exists("M/"+name+"/song.mp3", true)
		// Both taken: nothing happens.
		e.write("R/D1/Delete (Media Explorer)/y.mp3")
		e.refused(e.s.Delete(ctx, []string{"R/D1/a"}), "folders of your own")
		e.exists("R/D1/a/d.mp3", true)
	}
	// An empty one is as good as new.
	e := library(t)
	os.Mkdir(e.abs("M/delete"), 0o755)
	e.scan()
	e.ok(e.s.Delete(ctx, []string{"M/Film.mkv"}))
	e.exists("M/delete/Film.mkv", true)
}

// A change that can't be finished on one drive keeps nobody from working on
// another one, nor does one that hangs.
func TestDrivesApart(t *testing.T) {
	e := library(t)
	e.db.Exec(`INSERT INTO file_ops(batch, kind, root, from_rel, to_rel, is_dir, size, mtime, state, at) VALUES(1,'rename','R','D1/gone','D1/neu',0,1,1,'started',?)`, time.Now().UnixMilli())
	os.RemoveAll(e.abs("R/D1/a"))
	if _, err := os.ReadDir(e.abs("R/D1")); err != nil {
		t.Fatal(err)
	}
	e.ok(e.s.Rename(ctx, []NewName{{"R/D2/a", "neu"}}, false))
	e.write("R/D1/back.mp3")
	e.s.Recover()
	e.scan()

	hang, on := make(chan struct{}), make(chan struct{})
	e.s.move = func(a, b string) error {
		if strings.Contains(a, "back.mp3") {
			close(on)
			<-hang
		}
		return testMove(a, b)
	}
	done := make(chan *Result)
	go func() { done <- e.s.Delete(ctx, []string{"R/D1/back.mp3"}) }()
	<-on
	quick := make(chan *Result)
	go func() { quick <- e.s.Delete(ctx, []string{"R/D2/neu"}) }()
	select {
	case r := <-quick:
		if len(r.Failed) > 0 {
			t.Fatalf("%+v", r)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("waits for the other drive")
	}
	if err := e.s.Scan.ScanDir(ctx, e.s.Roots.List()[1], "D2", true); err != nil {
		t.Fatal(err)
	}
	close(hang)
	e.ok(<-done)
}

// Roots inside each other share a lock, and know each other's Delete folder.
func TestNestedRoots(t *testing.T) {
	e := newEnv(t)
	roots := []config.Root{{Name: "Out", Path: e.abs("M")}, {Name: "In", Path: e.abs("M/in")}}
	e.write("M/in/1.mp3", "M/2.mp3")
	ps := pathsafe.New(roots)
	e.s.Roots = ps
	e.s.Scan = &index.Scanner{Store: index.Store{DB: e.db}, Roots: ps, Moving: &volumes.Locks{}}
	e.scan()
	e.ok(e.s.Delete(ctx, []string{"In/1.mp3"}))
	e.exists("M/in/Delete/1.mp3", true)
	e.scan()
	e.same("out of both", []string{"2.mp3"}, e.strs(`SELECT rel FROM files WHERE is_dir=0`))
	unlock := e.s.lock(volumes.Ref{Root: roots[0], Rel: "x"})
	got := make(chan struct{})
	go func() { e.s.lock(volumes.Ref{Root: roots[1], Rel: "y"})(); close(got) }()
	select {
	case <-got:
		t.Fatal("two locks for one drive")
	case <-time.After(50 * time.Millisecond):
	}
	unlock()
	<-got
}

// Long work says how far it is, and stops between two files with the server.
func TestTask_ProgressAndStop(t *testing.T) {
	e := library(t)
	step, at := make(chan struct{}), make(chan struct{})
	e.s.move = func(a, b string) error { at <- struct{}{}; <-step; return testMove(a, b) }
	list := []string{"M/Film 2.srt", "M/Film.en.srt", "M/Film.mkv"}
	task := e.s.Start(ctx, len(list), func(c context.Context) *Result { return e.s.Delete(c, list) })
	<-at
	if r := task.Wait(ctx, 0); r != nil || task.Count() != 0 || e.s.Task(task.ID) != task {
		t.Fatalf("%+v %d", r, task.Count())
	}
	step <- struct{}{}
	<-at // the second one
	if task.Count() != 1 {
		t.Fatal(task.Count())
	}
	stopped := make(chan struct{})
	go func() { e.s.Stop(); close(stopped) }()
	for !e.s.isStopping() {
		time.Sleep(time.Millisecond)
	}
	step <- struct{}{}
	<-stopped
	r := task.Wait(ctx, time.Second)
	if r == nil || len(r.Done) != 2 || len(r.Failed) != 1 || r.Batch == 0 {
		t.Fatalf("%+v", r)
	}
	e.s = &Service{DB: e.db, Roots: e.s.Roots, Scan: e.s.Scan, Online: e.s.Online}
	e.ok(e.s.Undo(ctx, r.Batch))
	e.exists("M/Film 2.srt", true)
}

// The two ways to move without the system's promise replace nothing, and a
// crash half way is put right.
func TestMoveCarefully(t *testing.T) {
	d := t.TempDir()
	at := func(n string) string { return filepath.Join(d, n) }
	put := func(n string) { os.WriteFile(at(n), []byte(n), 0o644) }
	way := func(a, b string) calls {
		return calls{
			link: func() error { return os.Link(at(a), at(b)) }, mkdir: func() error { return os.Mkdir(at(b), 0o755) },
			rename:  func() error { os.Remove(at(b)); return os.Rename(at(a), at(b)) },
			dropOld: func() error { return os.Remove(at(a)) }, dropNew: func() error { return os.Remove(at(b)) },
			seeOld:  func() (fs.FileInfo, error) { return os.Lstat(at(a)) }, seeNew: func() (fs.FileInfo, error) { return os.Lstat(at(b)) },
		}
	}
	read := func(n string) string { b, _ := os.ReadFile(at(n)); return string(b) }
	put("a")
	put("b")
	if err := moveCarefully(false, way("a", "b")); !errors.Is(err, errTaken) || read("a") != "a" || read("b") != "b" {
		t.Fatal(err)
	}
	if err := moveCarefully(false, way("a", "c")); err != nil || read("c") != "a" || read("a") != "" {
		t.Fatal(err)
	}
	c := way("c", "d")
	c.link = func() error { return os.ErrPermission } // exFAT has no links
	if err := moveCarefully(false, c); !errors.Is(err, noSafeMove) || read("c") != "a" || read("d") != "" {
		t.Fatal(err)
	}
	c = way("c", "d")
	c.dropOld = func() error { return os.ErrPermission }
	if err := moveCarefully(false, c); err == nil || read("c") != "a" || read("d") != "" {
		t.Fatal(err)
	}
	os.Mkdir(at("x"), 0o755)
	put("x/1")
	os.Mkdir(at("y"), 0o755)
	if err := moveCarefully(true, way("x", "y")); !errors.Is(err, errTaken) || read("x/1") != "x/1" {
		t.Fatal(err)
	}
	if err := moveCarefully(true, way("x", "z")); err != nil || read("z/1") != "x/1" {
		t.Fatal(err)
	}
}

// A link put in place of an open folder leads nowhere.
func TestLinksSwappedIn(t *testing.T) {
	e := library(t)
	e.write("M/other/作品.txt", "M/other/02.mp3")
	r := []config.Root{e.s.Roots.List()[0]}[0]
	in, err := e.s.open(r, "作品/音声")
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	if err := os.Rename(e.abs("M/作品"), e.abs("M/was")); err != nil {
		t.Skip("an open folder can't be moved here: ", err)
	}
	if err := os.Symlink(e.abs("M/other"), e.abs("M/作品")); err != nil {
		t.Skip("no links here: ", err)
	}
	if err := in.Remove("02.mp3"); err != nil {
		t.Fatal(err)
	}
	e.exists("M/other/02.mp3", true)
	e.exists("M/was/音声/02.mp3", false)
	if _, err := e.s.open(r, "作品"); !errors.Is(err, throughLink) {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(e.strs(`SELECT state FROM file_ops`), []string{}) {
		t.Fatal("written down")
	}
}

// A step that says it failed may have been done all the same (a network drive),
// or the old name may be gone by other means: the last copy is never removed.
func TestMoveCarefully_LastCopy(t *testing.T) {
	d := t.TempDir()
	at := func(n string) string { return filepath.Join(d, n) }
	read := func(n string) string { b, _ := os.ReadFile(at(n)); return string(b) }
	way := func(a, b string) calls {
		return calls{
			link: func() error { return os.Link(at(a), at(b)) }, mkdir: func() error { return os.Mkdir(at(b), 0o755) },
			rename:  func() error { os.Remove(at(b)); return os.Rename(at(a), at(b)) },
			dropOld: func() error { return os.Remove(at(a)) }, dropNew: func() error { return os.Remove(at(b)) },
			seeOld:  func() (fs.FileInfo, error) { return os.Lstat(at(a)) }, seeNew: func() (fs.FileInfo, error) { return os.Lstat(at(b)) },
		}
	}
	// Gone, but reported as failed.
	os.WriteFile(at("a"), []byte("a"), 0o644)
	c := way("a", "b")
	c.dropOld = func() error { os.Remove(at("a")); return os.ErrPermission }
	if err := moveCarefully(false, c); err != nil || read("b") != "a" {
		t.Error("gone but failed:", err, read("b"))
	}
	// Can't be told: both stay.
	os.WriteFile(at("c"), []byte("c"), 0o644)
	c = way("c", "d")
	c.dropOld = func() error { return os.ErrPermission }
	c.seeOld = func() (fs.FileInfo, error) { return nil, os.ErrPermission }
	if err := moveCarefully(false, c); err == nil || read("c") != "c" || read("d") != "c" {
		t.Error("unknown:", err, read("c"), read("d"))
	}
	// Another file has taken the old name since: the new one is the only copy.
	os.WriteFile(at("e"), []byte("e"), 0o644)
	c = way("e", "f")
	c.dropOld = func() error { os.Remove(at("e")); os.WriteFile(at("e"), []byte("new"), 0o644); return os.ErrPermission }
	if err := moveCarefully(false, c); err == nil || read("f") != "e" || read("e") != "new" {
		t.Error("replaced:", err, read("f"))
	}
	// An empty folder that was renamed although the drive said no.
	os.Mkdir(at("x"), 0o755)
	c = way("x", "y")
	c.rename = func() error { os.Remove(at("y")); os.Rename(at("x"), at("y")); return os.ErrPermission }
	err := moveCarefully(true, c)
	if fi, serr := os.Lstat(at("y")); err != nil || serr != nil || !fi.IsDir() {
		t.Error("folder:", err, serr)
	}
}

// What the folder branch drops is never a folder with something in it.
func TestMoveCarefully_DropNewKeepsFull(t *testing.T) {
	d := t.TempDir()
	os.Mkdir(filepath.Join(d, "to"), 0o755)
	os.WriteFile(filepath.Join(d, "to", "1"), []byte("1"), 0o644)
	to, err := os.OpenRoot(d)
	if err != nil {
		t.Fatal(err)
	}
	defer to.Close()
	if err := to.Remove("to"); err == nil {
		t.Fatal("removed a folder that is not empty")
	}
}
