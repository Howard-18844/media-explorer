package db

import (
	"database/sql"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"
)

func TestOpen_CreatesSchemaAndWAL(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "me.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var mode string
	if err := d.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if mode != "wal" {
		t.Fatalf("journal_mode = %q", mode)
	}
	for _, tbl := range []string{"files", "item_folders", "jobs", "users", "sessions", "user_settings"} {
		var n int
		if err := d.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?", tbl).Scan(&n); err != nil || n != 1 {
			t.Fatalf("table %s missing (n=%d err=%v)", tbl, n, err)
		}
	}
	var fk int
	d.QueryRow("PRAGMA foreign_keys").Scan(&fk)
	if fk != 1 {
		t.Fatalf("foreign_keys = %d", fk)
	}
}

func TestOpen_Idempotent(t *testing.T) {
	p := filepath.Join(t.TempDir(), "me.db")
	d, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	d.Close()
	d, err = Open(p)
	if err != nil {
		t.Fatalf("second open: %v", err)
	}
	defer d.Close()
	var v int
	d.QueryRow("PRAGMA user_version").Scan(&v)
	if v != 1 {
		t.Fatalf("user_version = %d", v)
	}
}

func TestBackup_CreatesAndPrunes(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "me.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	dir := filepath.Join(t.TempDir(), "backup")
	start := time.Date(2026, 1, 1, 3, 0, 0, 0, time.UTC)
	var last string
	for i := 0; i < 9; i++ {
		last, err = Backup(d, dir, start.AddDate(0, 0, i), 7)
		if err != nil {
			t.Fatal(err)
		}
	}
	// same-day rerun replaces
	if _, err = Backup(d, dir, start.AddDate(0, 0, 8), 7); err != nil {
		t.Fatalf("same-day: %v", err)
	}
	m, _ := filepath.Glob(filepath.Join(dir, "me-*.db"))
	sort.Strings(m)
	if len(m) != 7 {
		t.Fatalf("got %d backups", len(m))
	}
	if m[6] != last || filepath.Base(last) != "me-20260109.db" {
		t.Fatalf("newest = %s, last = %s", m[6], last)
	}
	b, err := sql.Open("sqlite", last)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	var n int
	if err := b.QueryRow("SELECT count(*) FROM sqlite_master WHERE name='files'").Scan(&n); err != nil || n != 1 {
		t.Fatalf("backup invalid n=%d err=%v", n, err)
	}
	if _, err := os.Stat(last); err != nil {
		t.Fatal(err)
	}
}

func TestJobsPendingUnique(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "me.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ins := `INSERT INTO jobs(kind,target_id,arg,priority,state,created_at) VALUES('thumb',1,'256',0,'queued',0)`
	if _, err := d.Exec(ins); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(ins); err == nil {
		t.Fatal("expected unique violation")
	}
	if _, err := d.Exec(`UPDATE jobs SET state='done'`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(ins); err != nil {
		t.Fatalf("after done: %v", err)
	}
}
