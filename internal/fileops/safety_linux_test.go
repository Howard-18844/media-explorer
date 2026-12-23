package fileops

import (
	"os"
	"testing"
	"time"
)

// Another drive inside a folder keeps it from Delete, and from going for good.
func TestMountInside(t *testing.T) {
	e := library(t)
	table := e.abs("mountinfo")
	mount := func(at string) {
		os.WriteFile(table, []byte("22 1 8:1 / / rw - ext4 /dev/a rw\n36 22 98:0 /x "+at+" rw,noatime master:1 - ext3 /dev/b rw\n"), 0o644)
	}
	defer func(old string) { mountTable = old }(mountTable)
	mountTable = table
	e.write("M/with space/in/1.mp3")
	e.scan()
	mount(e.abs("M/with") + `\040space/in`)
	e.refused(e.s.Delete(ctx, []string{"M/with space"}), "Another drive")
	e.exists("M/with space/in/1.mp3", true)
	mount("/elsewhere")
	e.ok(e.s.Delete(ctx, []string{"M/with space"}))
	p := e.plan("M/Delete/with space")
	mount(e.abs("M/Delete/with") + `\040space/in`)
	e.refused(e.s.Purge(ctx, []Doomed{p.Doomed}), "Another drive")
	e.exists("M/Delete/with space/in/1.mp3", true)
}

// The ways around a file system without RENAME_NOREPLACE, by the real calls.
func TestLinuxCalls(t *testing.T) {
	e := library(t)
	d, err := e.s.open(e.s.Roots.List()[0], "")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	move := func(a, b string, isDir bool) error {
		return withFds(d, d, func(x, y int) error { return moveCarefully(isDir, linuxCalls(x, a, y, b, isDir)) })
	}
	if err := move("Film.mkv", "Film 2.srt", false); err != errTaken {
		t.Fatal(err)
	}
	if err := move("Film.mkv", "neu.mkv", false); err != nil {
		t.Fatal(err)
	}
	e.exists("M/Film.mkv", false)
	if err := move("作品", "作品2", true); err != errTaken {
		t.Fatal(err)
	}
	if err := move("作品", "neu", true); err != nil {
		t.Fatal(err)
	}
	e.exists("M/neu/音声/02.mp3", true)
}

// Cut off between the new name and the end of the old one.
func TestRecover_TwoNames(t *testing.T) {
	e := library(t)
	fi, _ := os.Stat(e.abs("M/Film.mkv"))
	e.db.Exec(`INSERT INTO file_ops(batch, kind, root, from_rel, to_rel, is_dir, size, mtime, state, at) VALUES(1,'rename','M','Film.mkv','Neu.mkv',0,?,?,'started',?)`,
		fi.Size(), fi.ModTime().UnixMilli(), time.Now().UnixMilli())
	if err := os.Link(e.abs("M/Film.mkv"), e.abs("M/Neu.mkv")); err != nil {
		t.Skip(err)
	}
	e.s.Recover()
	e.exists("M/Film.mkv", true)
	e.exists("M/Neu.mkv", false)
	e.same("nothing open", []string{}, e.state().open)
}
