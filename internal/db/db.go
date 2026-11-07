// Package db opens the SQLite database and applies the embedded schema.
package db

import (
	"database/sql"
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schema string

const schemaVersion = 1

// Open opens (creating if needed) the database at path in WAL mode and
// applies the schema when user_version < 1.
func Open(path string) (*sql.DB, error) {
	dsn := path + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
	d, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	if err := migrate(d); err != nil {
		d.Close()
		return nil, err
	}
	return d, nil
}

func migrate(d *sql.DB) error {
	var v int
	if err := d.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		return err
	}
	if v >= schemaVersion {
		return nil
	}
	tx, err := d.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(schema); err != nil {
		return fmt.Errorf("apply schema: %w", err)
	}
	if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", schemaVersion)); err != nil {
		return err
	}
	return tx.Commit()
}

// Backup writes dir/me-YYYYMMDD.db via VACUUM INTO (replacing any backup for
// the same day) and keeps only the newest `keep` backups.
func Backup(d *sql.DB, dir string, now time.Time, keep int) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	out := filepath.Join(dir, "me-"+now.Format("20060102")+".db")
	if err := os.Remove(out); err != nil && !os.IsNotExist(err) {
		return "", err
	}
	if _, err := d.Exec("VACUUM INTO '" + strings.ReplaceAll(out, "'", "''") + "'"); err != nil {
		return "", err
	}
	files, err := filepath.Glob(filepath.Join(dir, "me-*.db"))
	if err != nil {
		return out, err
	}
	sort.Strings(files)
	for len(files) > keep && keep > 0 {
		if err := os.Remove(files[0]); err != nil {
			return out, err
		}
		files = files[1:]
	}
	return out, nil
}
