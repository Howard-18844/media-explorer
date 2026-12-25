package db

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"time"

	"modernc.org/sqlite"
)

// An account limited to some folders gets a database of its own to ask: the
// same file, but on its connections the tables that hold the library are
// hidden behind views of the same names, which leave out what the account may
// not see. So no query has to remember the limit, and a new one can't forget
// it. The limits are read each time: a change counts at once.
//
// The views are read-only. What a request writes about a user (marks, lists,
// settings) is in tables that are not hidden.

// hidden are the tables with a place (root, rel) that everybody shares.
var hidden = []string{"files", "works", "work_terms", "file_tags", "work_guesses", "series_folders", "library_folders",
	"folder_covers", "folder_pv", "cover_positions", "cover_files", "series_pref", "sub_texts"}

// Sees is the condition that account user (a number in SQL) may see the place
// root, rel: one of its folders, anything below, or a folder on the way there.
func Sees(user, root, rel string) string {
	return `EXISTS(SELECT 1 FROM main.account_folders g WHERE g.user_id=` + user + ` AND g.root=` + root + ` AND (
		g.rel='' OR ` + rel + `='' OR ` + rel + `=g.rel
		OR (` + rel + `>g.rel||'/' AND ` + rel + `<g.rel||'0')
		OR (g.rel>` + rel + `||'/' AND g.rel<` + rel + `||'0')))`
}

func scopeViews(user int64) []string {
	var out []string
	id := fmt.Sprint(user)
	for _, t := range hidden {
		out = append(out, `CREATE TEMP VIEW `+t+` AS SELECT x.* FROM main.`+t+` x WHERE `+Sees(id, "x.root", "x.rel"))
	}
	return append(out,
		`CREATE TEMP VIEW libraries AS SELECT x.* FROM main.libraries x WHERE EXISTS(SELECT 1 FROM library_folders l WHERE l.library_id=x.id)`,
		`CREATE TEMP VIEW series AS SELECT x.* FROM main.series x WHERE EXISTS(SELECT 1 FROM series_folders l WHERE l.series_id=x.id)`)
}

type scopedConnector struct {
	driver.Connector
	views []string
}

func (c scopedConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	ex, ok := conn.(driver.ExecerContext)
	if !ok {
		conn.Close()
		return nil, errors.New("db: the driver can't hide tables")
	}
	for _, v := range c.views {
		if _, err := ex.ExecContext(ctx, v, nil); err != nil {
			conn.Close() // never hand out a connection that sees everything
			return nil, fmt.Errorf("db: limit an account: %w", err)
		}
	}
	return conn, nil
}

// Scoped opens the database of d as account user may see it.
func Scoped(d *sql.DB, user int64) (*sql.DB, error) {
	var path string
	if err := d.QueryRow(`SELECT file FROM pragma_database_list WHERE name='main'`).Scan(&path); err != nil {
		return nil, err
	}
	c, err := sqlite.NewConnector(dsn(path))
	if err != nil {
		return nil, err
	}
	out := sql.OpenDB(scopedConnector{c, scopeViews(user)})
	out.SetMaxIdleConns(2)
	out.SetConnMaxIdleTime(5 * time.Minute)
	return out, nil
}
