package db

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestScoped(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "me.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	if _, err := d.Exec(`INSERT INTO users(id,username,pass_hash,is_admin,created_at) VALUES(7,'x','',0,0)`); err != nil {
		t.Fatal(err)
	}
	ins := func(root, rel string, dir bool) {
		t.Helper()
		if _, err := d.Exec(`INSERT INTO files(root,rel,parent_rel,name,is_dir,kind) VALUES(?,?,'',?,?,'x')`, root, rel, rel, dir); err != nil {
			t.Fatal(err)
		}
	}
	for _, r := range []string{"a", "a/b", "a/b/c", "a/bc", "a/b!", "z", "A"} {
		ins("m", r, true)
	}
	ins("n", "a/b", true)
	s, err := Scoped(d, 7)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	seen := func() string {
		t.Helper()
		rows, err := s.Query(`SELECT root||'/'||rel FROM files`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var l []string
		for rows.Next() {
			var v string
			rows.Scan(&v)
			l = append(l, v)
		}
		slices.Sort(l)
		return fmt.Sprint(l)
	}
	if got := seen(); got != "[]" {
		t.Fatal("no folders shows", got)
	}
	grant := func(q string) {
		t.Helper()
		if _, err := d.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	grant(`INSERT INTO account_folders VALUES(8,'m',''),(7,'m','a/b')`)
	if got := seen(); got != "[m/a m/a/b m/a/b/c]" {
		t.Fatal(got)
	}
	grant(`INSERT INTO account_folders VALUES(7,'n','')`)
	if got := seen(); got != "[m/a m/a/b m/a/b/c n/a/b]" {
		t.Fatal(got)
	}
	// Its own marks are written as ever, and nothing hidden can be changed.
	if _, err := s.Exec(`INSERT INTO favorites(user_id,root,rel,added_at) SELECT 7,root,rel,1 FROM files`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Exec(`DELETE FROM files`); err == nil {
		t.Fatal("files could be deleted")
	}
	for _, tb := range append([]string{"libraries", "series"}, hidden...) {
		if _, err := s.Exec(`SELECT * FROM ` + tb); err != nil {
			t.Fatal(tb, err)
		}
	}
}

// Every table with a place must be hidden, a user's own, or named here with
// the reason it may be seen.
func TestScoped_NewTables(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "me.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	fine := []string{"account_folders", // the limits themselves
		// asked only about a file the account was already shown
		"loudness", "jump_points", "helper_copies", "opened_files", "first_names",
		"subtitle_added", "subtitle_links", "subtitle_offsets", "subtitle_tasks",
		"playlist_items", // a user's own, by its list
		// admins only
		"trash", "file_ops", "file_hashes", "sub_searches"}
	rows, err := d.Query(`SELECT m.name, MAX(p.name='user_id') FROM sqlite_master m JOIN pragma_table_info(m.name) p
		WHERE m.type='table' GROUP BY m.name HAVING MAX(p.name='rel' OR p.name LIKE '%\_rel' ESCAPE '\' OR p.name='path')`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var n string
		var own bool
		if err := rows.Scan(&n, &own); err != nil {
			t.Fatal(err)
		}
		if !own && !slices.Contains(hidden, n) && !slices.Contains(fine, n) {
			t.Errorf("table %s holds places: hide it from limited accounts (scoped.go) or say here why not", n)
		}
	}
}

func TestScoped_Speed(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "me.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<100000)
		INSERT INTO files(root,rel,parent_rel,name,is_dir,kind) SELECT 'm', 'd'||(i%100)||'/f'||i, 'd'||(i%100), 'f'||i, 0, 'video' FROM n`); err != nil {
		t.Fatal(err)
	}
	for i := range 20 {
		d.Exec(`INSERT INTO account_folders VALUES(7,'m',?)`, fmt.Sprintf("d%d", i))
	}
	s, _ := Scoped(d, 7)
	defer s.Close()
	for _, q := range []string{`SELECT COUNT(*) FROM files WHERE name LIKE '%9'`, `SELECT COUNT(*) FROM files WHERE root='m' AND parent_rel='d3'`, `SELECT COUNT(*) FROM files WHERE id=5000`} {
		at := time.Now()
		var n int
		if err := s.QueryRow(q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		t.Log(q, n, time.Since(at))
		if time.Since(at) > 2*time.Second {
			t.Error("too slow")
		}
	}
}
