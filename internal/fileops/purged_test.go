package fileops

import (
	"errors"
	"os"
	"strings"
	"testing"
)

// Folders that went count as much as files: the rest is said to be a part.
func TestPurge_FoldersOnlyGone(t *testing.T) {
	e := newEnv(t)
	for _, p := range []string{"M/e/a", "M/e/b"} {
		if err := os.MkdirAll(e.abs(p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	e.scan()
	e.ok(e.s.Delete(ctx, []string{"M/e"}))
	p := e.plan("M/Delete/e")
	e.s.purged = func(rel string) error {
		if strings.HasSuffix(rel, "/b") {
			return errors.New("no")
		}
		return nil
	}
	e.refused(e.s.Purge(ctx, []Doomed{p.Doomed}), "Only part of it could be removed")
	if d := e.listedAt("M/Delete/e"); !d.Partial {
		t.Fatalf("%+v", d)
	}
}

// Removed, but the database could not take note: that is what is said, and
// the next start clears it away.
func TestPurge_NoteFails(t *testing.T) {
	e := library(t)
	e.ok(e.s.Delete(ctx, []string{"M/作品"}))
	p := e.plan("M/Delete/作品")
	if _, err := e.db.Exec(`CREATE TRIGGER no_forget BEFORE DELETE ON trash BEGIN SELECT RAISE(ABORT, 'full'); END`); err != nil {
		t.Fatal(err)
	}
	e.refused(e.s.Purge(ctx, []Doomed{p.Doomed}), "It was removed for good")
	e.exists("M/Delete/作品", false)
	if _, err := e.db.Exec(`DROP TRIGGER no_forget`); err != nil {
		t.Fatal(err)
	}
	// A Delete folder that is not there (its drive is not) says nothing.
	if err := os.Rename(e.abs("M/Delete"), e.abs("M/away")); err != nil {
		t.Fatal(err)
	}
	e.s.Recover()
	e.same("kept", []string{"Delete/作品"}, e.strs(`SELECT rel FROM trash`))
	if err := os.Rename(e.abs("M/away"), e.abs("M/Delete")); err != nil {
		t.Fatal(err)
	}
	e.s.Recover()
	e.same("cleared", []string{}, e.strs(`SELECT rel FROM trash`))
}

// A drive may say no after it removed the entry: that is gone, not left.
func TestRemoved_GoneAllTheSame(t *testing.T) {
	e := library(t)
	d, err := e.s.open(e.s.Roots.List()[0], "")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	fi, err := d.Lstat("Film.mkv")
	if err != nil {
		t.Fatal(err)
	}
	var n removed
	if err := n.drop(d, &found{name: "not there", fi: fi}); err != nil || n.all != 1 {
		t.Fatal(err, n)
	}
}
