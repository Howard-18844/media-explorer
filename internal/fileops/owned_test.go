package fileops

import (
	"database/sql"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// listedAt is what the list of Delete says about path.
func (e *env) listedAt(path string) Deleted {
	e.t.Helper()
	list, err := e.s.Trash()
	i := slices.IndexFunc(list, func(d Deleted) bool { return d.Path == path })
	if err != nil || i < 0 {
		e.t.Fatalf("%s is not listed: %+v %v", path, list, err)
	}
	return list[i]
}

// Something else under the name of a thing the app put in Delete is not the
// app's: it is not removed, nor "put back".
func TestOwned_AnotherUnderTheSameName(t *testing.T) {
	for _, path := range []string{"M/Delete/Film.mkv", "M/Delete/作品"} {
		e := library(t)
		r := e.ok(e.s.Delete(ctx, []string{"M/Film.mkv", "M/作品"}))
		id, stamp := e.trashID(path), e.listedAt(path).Stamp
		// Aside, not removed, so its place on the disk is not given out again.
		if err := os.Rename(e.abs(path), e.abs("aside")); err != nil {
			t.Fatal(err)
		}
		own := path
		if path == "M/Delete/作品" {
			own = path + "/mine.txt"
		}
		e.write(own, own+".more")
		if d := e.listedAt(path); d.ID != 0 || d.Stamp != "" || d.From != "" {
			t.Fatalf("%s counts as the app's: %+v", path, d)
		}
		e.refused(e.s.Purge(ctx, []Doomed{{path, stamp}}), "Only what this app put")
		e.refused(e.s.Restore(ctx, []int64{id}), "not what this app put")
		undo := e.s.Undo(ctx, r.Batch)
		if !slices.ContainsFunc(undo.Failed, func(f Failure) bool { return f.Path == path }) {
			t.Fatalf("undone: %+v", undo)
		}
		e.exists(own, true)
	}
}

// Drives with no lasting numbers for files (FUSE, exFAT): the same size and
// time, or the same content of a folder, is still the app's.
func TestOwned_NoLastingNumbers(t *testing.T) {
	e := library(t)
	at := time.Now().Add(-time.Hour).Truncate(time.Second)
	for _, p := range []string{"M/Film.mkv", "M/作品/cover.jpg"} {
		if err := os.Chtimes(e.abs(p), at, at); err != nil {
			t.Fatal(err)
		}
	}
	e.scan()
	e.ok(e.s.Delete(ctx, []string{"M/Film.mkv", "M/作品"}))
	if _, err := e.db.Exec(`UPDATE trash SET dev=dev+1, ino=ino+1`); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"M/Delete/Film.mkv", "M/Delete/作品"} {
		if d := e.listedAt(p); d.ID == 0 {
			t.Fatalf("not the app's: %+v", d)
		}
	}
	// A part is gone for good: the rest is still the app's.
	n := 0
	e.s.purged = func(string) error {
		if n++; n == 4 {
			e.write("M/Delete/作品/音声/new.mp3")
		}
		return nil
	}
	e.refused(e.s.Purge(ctx, []Doomed{e.plan("M/Delete/作品").Doomed}), "Only part")
	e.s.purged = nil
	if d := e.listedAt("M/Delete/作品"); d.ID == 0 || !d.Partial {
		t.Fatalf("the rest: %+v", d)
	}
	e.ok(e.s.Restore(ctx, []int64{e.trashID("M/Delete/Film.mkv")}))
}

// A delete that was cut off and finished at the next start is the app's too.
func TestOwned_AfterRecover(t *testing.T) {
	e := library(t)
	e.s.commit = func(*sql.Tx) error { panic("crash") }
	func() {
		defer func() { recover() }()
		e.s.Delete(ctx, []string{"M/作品"})
	}()
	e.s = &Service{DB: e.db, Roots: e.s.Roots, Scan: e.s.Scan, Online: e.s.Online}
	e.s.Recover()
	if d := e.listedAt("M/Delete/作品"); d.ID == 0 {
		t.Fatalf("%+v", d)
	}
}

// An empty Delete folder of the user's own is used, noted as theirs, and stays.
func TestOwned_UsersEmptyFolder(t *testing.T) {
	e := library(t)
	if err := os.Mkdir(e.abs("M/Delete"), 0o755); err != nil {
		t.Fatal(err)
	}
	e.ok(e.s.Delete(ctx, []string{"M/Film.mkv"}))
	e.ok(e.s.Delete(ctx, []string{"R/D1/a"}))
	e.ok(e.purge("M/Delete/Film.mkv", "R/D1/Delete/a"))
	mine, _ := os.ReadFile(e.abs("M/Delete/.media-explorer-delete"))
	made, _ := os.ReadFile(e.abs("R/D1/Delete/.media-explorer-delete"))
	if !strings.Contains(string(mine), "was yours") || strings.Contains(string(made), "was yours") {
		t.Fatalf("%q %q", mine, made)
	}
	e.exists("M/Delete", true)
	e.refused(e.s.Delete(ctx, []string{"M/Delete"}), "")
	e.exists("M/Delete", true)
}
