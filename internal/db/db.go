// Package db opens the SQLite database and applies the embedded schema.
package db

import (
	"database/sql"
	"database/sql/driver"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"modernc.org/sqlite"

	"github.com/davidho/media-explorer/internal/fold"
)

// me_fold(text) is fold.String for the triggers that keep the name index.
func init() {
	sqlite.MustRegisterDeterministicScalarFunction("me_fold", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		if s, ok := args[0].(string); ok {
			return fold.String(s), nil
		}
		return args[0], nil
	})
}

// dsn is how the database at path is opened.
// _txlock=immediate: every transaction takes the write lock at BEGIN, so a
// read-then-write transaction waits (busy_timeout) for other writers
// instead of failing with SQLITE_BUSY_SNAPSHOT when one commits mid-way.
func dsn(path string) string {
	return path + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_txlock=immediate"
}

// Open opens (creating if needed) the database at path in WAL mode and
// applies pending migrations.
func Open(path string) (*sql.DB, error) {
	d, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		return nil, err
	}
	if err := migrate(d); err != nil {
		d.Close()
		return nil, err
	}
	return d, nil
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
