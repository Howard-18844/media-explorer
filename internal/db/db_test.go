package db

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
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

// A read-then-write transaction must not fail when another connection commits
// between its read and its write (the first-admin setup failed this way while
// the initial scan of large drives was writing). Write transactions take the
// write lock at BEGIN, so the other writer waits instead.
func TestOpen_ReadThenWriteTxSurvivesConcurrentWriter(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "me.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	tx, err := d.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRow(`SELECT count(*) FROM users`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	other := make(chan error, 1)
	go func() {
		_, err := d.Exec(`INSERT INTO user_settings(user_id, key, value) VALUES(1,'k','v')`)
		other <- err
	}()
	time.Sleep(200 * time.Millisecond) // let the other writer reach SQLite first
	if _, err := tx.Exec(`INSERT INTO users(username, pass_hash, is_admin, created_at) VALUES('a','h',1,0)`); err != nil {
		t.Fatalf("write after concurrent writer: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-other; err != nil {
		t.Fatalf("other writer: %v", err)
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
	if v != schemaVersion {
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

func userVersion(t *testing.T, d *sql.DB) int {
	t.Helper()
	var v int
	if err := d.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestMigrate_FreshIsLatest(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "me.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if v := userVersion(t, d); v != schemaVersion {
		t.Fatalf("user_version = %d", v)
	}
	tables := []string{"files", "item_folders", "jobs", "users", "sessions", "user_settings", "volumes", "libraries", "library_folders", "watch_progress", "tags", "file_tags", "files_fts"}
	for _, tbl := range tables {
		var n int
		if err := d.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?", tbl).Scan(&n); err != nil || n != 1 {
			t.Fatalf("table %s missing (n=%d err=%v)", tbl, n, err)
		}
	}
}

func TestMigrate_V1Upgrade(t *testing.T) {
	p := filepath.Join(t.TempDir(), "me.db")
	raw, err := sql.Open("sqlite", p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(steps[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec("PRAGMA user_version = 1"); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO files(root, rel, parent_rel, name, is_dir, kind, mtime) VALUES('r','a.mp4','','a.mp4',0,'video',1000)`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO users(username, pass_hash, is_admin, created_at) VALUES('u','h',1,1)`); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	d, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if v := userVersion(t, d); v != schemaVersion {
		t.Fatalf("user_version = %d", v)
	}
	var added int64
	if err := d.QueryRow("SELECT added_at FROM files WHERE rel='a.mp4'").Scan(&added); err != nil || added != 1000 {
		t.Fatalf("added_at = %d err=%v", added, err)
	}
	var n int
	d.QueryRow("SELECT count(*) FROM users").Scan(&n)
	if n != 1 {
		t.Fatalf("users = %d", n)
	}
	d.QueryRow("SELECT count(*) FROM libraries").Scan(&n)
	if n != 0 {
		t.Fatalf("libraries = %d", n)
	}
}

func TestMigrate_StepFailureRollsBack(t *testing.T) {
	p := filepath.Join(t.TempDir(), "me.db")
	raw, err := sql.Open("sqlite", p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(steps[0]); err != nil {
		t.Fatal(err)
	}
	raw.Exec("PRAGMA user_version = 1")
	raw.Close()

	orig := steps
	defer func() { steps = orig }()
	steps = append(append([]string{}, orig[:1]...), "CREATE TABLE half(x); THIS IS NOT SQL;")
	if _, err := Open(p); err == nil {
		t.Fatal("expected error")
	}
	raw, err = sql.Open("sqlite", p)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if v := userVersion(t, raw); v != 1 {
		t.Fatalf("user_version = %d, want 1", v)
	}
	var n int
	raw.QueryRow("SELECT count(*) FROM sqlite_master WHERE name='half'").Scan(&n)
	if n != 0 {
		t.Fatal("partial step not rolled back")
	}
}

func TestMigrate_Idempotent(t *testing.T) {
	p := filepath.Join(t.TempDir(), "me.db")
	d, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	d.Exec("INSERT INTO libraries(name,type,position,created_at) VALUES('L','movies',0,1)")
	d.Close()
	d, err = Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var n int
	d.QueryRow("SELECT count(*) FROM libraries").Scan(&n)
	if v := userVersion(t, d); v != schemaVersion || n != 1 {
		t.Fatalf("version=%d libraries=%d", v, n)
	}
}

// v3 drops queued background jobs for large thumbnails and hover sprites,
// which are now made only on demand; everything else in the queue stays.
func TestMigrate_V3DropsQueuedBackgroundLargeThumbs(t *testing.T) {
	p := filepath.Join(t.TempDir(), "me.db")
	raw, err := sql.Open("sqlite", p)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range steps[:2] {
		if _, err := raw.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := raw.Exec("PRAGMA user_version = 2"); err != nil {
		t.Fatal(err)
	}
	rows := []struct {
		kind, arg, state string
		prio, target     int
	}{
		{"thumb", "512", "queued", 10, 1},     // dropped
		{"thumb", "sprite", "queued", 10, 2},  // dropped
		{"thumb", "art512", "queued", 10, 3},  // dropped
		{"thumb", "256", "queued", 10, 4},     // kept: small tile
		{"thumb", "512", "queued", 100, 5},    // kept: someone is looking at it
		{"thumb", "sprite", "running", 10, 6}, // kept: already running
		{"probe", "", "queued", 10, 7},        // kept: not a thumbnail
	}
	for _, r := range rows {
		if _, err := raw.Exec(`INSERT INTO jobs(kind,target_id,arg,priority,state,created_at) VALUES(?,?,?,?,?,0)`,
			r.kind, r.target, r.arg, r.prio, r.state); err != nil {
			t.Fatal(err)
		}
	}
	raw.Close()

	d, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	got, err := d.Query(`SELECT target_id FROM jobs ORDER BY target_id`)
	if err != nil {
		t.Fatal(err)
	}
	defer got.Close()
	var ids []int
	for got.Next() {
		var id int
		if err := got.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if fmt.Sprint(ids) != "[4 5 6 7]" {
		t.Fatalf("remaining jobs %v, want [4 5 6 7]", ids)
	}
}

func TestOpen_RefusesNewerDatabase(t *testing.T) {
	p := filepath.Join(t.TempDir(), "me.db")
	d, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(fmt.Sprintf("PRAGMA user_version = %d", len(steps)+1)); err != nil {
		t.Fatal(err)
	}
	d.Close()
	d, err = Open(p)
	if err == nil {
		d.Close()
		t.Fatal("opened a database newer than this build")
	}
	if !strings.Contains(err.Error(), "database is newer than this build") {
		t.Fatalf("err = %v", err)
	}
}

// v4 adds name search: existing rows are backfilled and the triggers keep the
// index in step. Trigram matching finds a substring of a Chinese name.
func TestMigrate_V4SearchIndex(t *testing.T) {
	p := filepath.Join(t.TempDir(), "me.db")
	raw, err := sql.Open("sqlite", p)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range steps[:3] {
		if _, err := raw.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	raw.Exec("PRAGMA user_version = 3")
	if _, err := raw.Exec(`INSERT INTO files(root,rel,parent_rel,name,is_dir,kind) VALUES('m','a','','千與千尋 (2001)',1,'dir')`); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	d, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	match := func(q string) []string {
		t.Helper()
		rows, err := d.Query(`SELECT f.name FROM files_fts JOIN files f ON f.id = files_fts.rowid WHERE files_fts MATCH me_fold(?) ORDER BY f.name`, q)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var n string
			rows.Scan(&n)
			out = append(out, n)
		}
		return out
	}
	// Since v9 in any way of writing it: traditional, simplified.
	for _, q := range []string{`"與千尋"`, `"与千寻"`} {
		if got := match(q); len(got) != 1 {
			t.Fatalf("backfilled chinese substring %s: %v", q, got)
		}
	}
	d.Exec(`INSERT INTO files(root,rel,parent_rel,name,is_dir,kind) VALUES('m','b.mkv','','Spirited Away.mkv',0,'video')`)
	if got := match(`"rited"`); len(got) != 1 {
		t.Fatalf("inserted: %v", got)
	}
	if got := match(`"SPIRITED"`); len(got) != 1 {
		t.Fatalf("case-insensitive: %v", got)
	}
	d.Exec(`UPDATE files SET name='Totoro.mkv' WHERE rel='b.mkv'`)
	if got := match(`"rited"`); len(got) != 0 {
		t.Fatalf("renamed away: %v", got)
	}
	if got := match(`"toro"`); len(got) != 1 {
		t.Fatalf("renamed: %v", got)
	}
	d.Exec(`DELETE FROM files WHERE rel='b.mkv'`)
	if got := match(`"toro"`); len(got) != 0 {
		t.Fatalf("deleted: %v", got)
	}
}
