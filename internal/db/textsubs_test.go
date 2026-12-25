package db

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func TestMigrate_V24AddsTextSubs(t *testing.T) {
	p := filepath.Join(t.TempDir(), "me.db")
	raw, err := sql.Open("sqlite", p)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range steps[:23] {
		if _, err := raw.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := raw.Exec(`PRAGMA user_version = 23;
		INSERT INTO files(root,rel,parent_rel,name,is_dir,kind,size,mtime,added_at,probed_mtime) VALUES('m','a.mkv','','a.mkv',0,'video',1,1,1,1)`); err != nil {
		t.Fatal(err)
	}
	raw.Close()
	d, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var n sql.NullInt64
	if err := d.QueryRow(`SELECT text_subs FROM files WHERE probed_mtime=1`).Scan(&n); err != nil || n.Valid {
		t.Fatal(n, err)
	}
	if _, err := d.Exec(`SELECT text_subs FROM trash_files; SELECT 1 FROM files INDEXED BY files_text_subs WHERE kind='video' AND text_subs>0`); err != nil {
		t.Fatal(err)
	}
}
