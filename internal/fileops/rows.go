package fileops

import (
	"database/sql"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/davidho/media-explorer/internal/media"
)

// pathCol is a column that holds paths: below the root in column root, or,
// with root "", the root's name included ("Media/a/b").
type pathCol struct{ table, root, rel string }

// own are the tables this package keeps in step by itself.
var own = map[string]bool{"files": true, "file_ops": true, "trash": true, "trash_files": true, "volumes": true}

// pathCols finds every column holding paths, so that whatever is stored about
// a file moves with it, also in tables this package has never heard of:
// "rel" with "root", "x_rel" with "x_root" (or "root"), and "path" or "x_path".
// Tables others point to come first, since replacing a row there removes the
// rows that point to it.
func pathCols(tx *sql.Tx) ([]pathCol, error) {
	cols := map[string][]string{}
	var tables []string
	err := each(tx, `SELECT m.name, p.name FROM sqlite_master m JOIN pragma_table_info(m.name) p
		WHERE m.type='table' AND m.name NOT LIKE 'sqlite_%' AND m.sql NOT LIKE 'CREATE VIRTUAL%' ORDER BY m.name, p.cid`, func(t, c string) {
		if own[t] {
			return
		}
		if cols[t] == nil {
			tables = append(tables, t)
		}
		cols[t] = append(cols[t], strings.ToLower(c))
	})
	if err != nil {
		return nil, err
	}
	var out []pathCol
	for _, t := range tables {
		for _, c := range cols[t] {
			switch {
			case c == "rel" || strings.HasSuffix(c, "_rel"):
				r := strings.TrimSuffix(c, "rel") + "root"
				if !slices.Contains(cols[t], r) {
					r = "root"
				}
				if slices.Contains(cols[t], r) {
					out = append(out, pathCol{t, r, c})
				}
			case c == "path" || strings.HasSuffix(c, "_path"):
				out = append(out, pathCol{t, "", c})
			}
		}
	}
	var refs [][2]string
	if err := each(tx, `SELECT m.name, f."table" FROM sqlite_master m JOIN pragma_foreign_key_list(m.name) f WHERE m.type='table'`,
		func(t, to string) { refs = append(refs, [2]string{t, to}) }); err != nil {
		return nil, err
	}
	depth := map[string]int{}
	for range 5 { // tables pointing to tables pointing to tables: far enough
		for _, r := range refs {
			if r[0] != r[1] {
				depth[r[0]] = min(9, max(depth[r[0]], depth[r[1]]+1))
			}
		}
	}
	slices.SortStableFunc(out, func(a, b pathCol) int { return depth[a.table] - depth[b.table] })
	return out, nil
}

// each calls fn with every pair of texts q selects.
func each(tx *sql.Tx, q string, fn func(a, b string)) error {
	rows, err := tx.Query(q)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var a, b string
		if err := rows.Scan(&a, &b); err != nil {
			return err
		}
		fn(a, b)
	}
	return rows.Err()
}

func quote(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

// where matches the rows of c at rel or below it ('0' is the byte after '/').
func (c pathCol) where(root, rel string) (string, []any) {
	q := quote(c.rel)
	if c.root == "" {
		p := root + "/" + rel
		return `(` + q + `=? OR (` + q + `>=? AND ` + q + `<?))`, []any{p, p + "/", p + "0"}
	}
	return quote(c.root) + `=? AND (` + q + `=? OR (` + q + `>=? AND ` + q + `<?))`, []any{root, rel, rel + "/", rel + "0"}
}

// moveMarks takes along everything stored about from and what is below it. A
// mark left at the new place by something that was there before stays, unless
// the moved one says otherwise.
func moveMarks(tx *sql.Tx, root, from, to string) error {
	cols, err := pathCols(tx)
	if err != nil {
		return err
	}
	for _, c := range cols {
		where, args := c.where(root, from)
		a, b := from, to
		if c.root == "" {
			a, b = root+"/"+from, root+"/"+to
		}
		q := quote(c.rel)
		if _, err := tx.Exec(`UPDATE OR REPLACE `+quote(c.table)+` SET `+q+`=? || substr(`+q+`, length(?)+1) WHERE `+where,
			append([]any{b, a}, args...)...); err != nil {
			return fmt.Errorf("move %s: %w", c.table, err)
		}
	}
	if err := moveRules(tx, root+"/"+from, root+"/"+to); err != nil {
		return err
	}
	return moveLoops(tx, root+"/"+from, root+"/"+to)
}

// moveRules: a playlist that fills itself from one folder keeps its path in the
// JSON of its rule.
func moveRules(tx *sql.Tx, from, to string) error {
	const in = `json_extract(rule,'$.search.in[0]')`
	_, err := tx.Exec(`UPDATE playlists SET rule=json_set(rule, '$.search.in[0]', ?2||substr(`+in+`, length(?1)+1))
		WHERE CASE WHEN json_valid(rule) THEN `+in+`=?1 OR substr(`+in+`,1,length(?1)+1)=?1||'/' END`, from, to)
	if err != nil {
		return fmt.Errorf("move playlist rules: %w", err)
	}
	return nil
}

// moveLoops: the A-B loops of each user are one JSON object by path, inside
// the sound settings. What is not a loop there is left out, as the page does.
func moveLoops(tx *sql.Tx, from, to string) error {
	_, err := tx.Exec(`UPDATE user_settings AS u SET value=json_set(u.value, '$.loops', json((
			SELECT json_group_object(iif(l.key=?1 OR substr(l.key,1,length(?1)+1)=?1||'/', ?2||substr(l.key,length(?1)+1), l.key), json(l.value))
			FROM json_each(u.value,'$.loops') l WHERE l.type='object')))
		WHERE u.key='sound' AND CASE WHEN json_valid(u.value) THEN EXISTS(
			SELECT 1 FROM json_each(u.value,'$.loops') l WHERE l.type='object' AND (l.key=?1 OR substr(l.key,1,length(?1)+1)=?1||'/')) END`, from, to)
	if err != nil {
		return fmt.Errorf("move loops: %w", err)
	}
	return nil
}

// dropMarks forgets everything stored about rel and what is below it.
func dropMarks(tx *sql.Tx, root, rel string) error {
	cols, err := pathCols(tx)
	if err != nil {
		return err
	}
	for _, c := range slices.Backward(cols) {
		where, args := c.where(root, rel)
		if _, err := tx.Exec(`DELETE FROM `+quote(c.table)+` WHERE `+where, args...); err != nil {
			return fmt.Errorf("forget %s: %w", c.table, err)
		}
	}
	return nil
}

const inTree = `root=? AND (rel=? OR (rel>=? AND rel<?))`

func treeArgs(root, rel string) []any { return []any{root, rel, rel + "/", rel + "0"} }

// kept are the columns of files that trash_files keeps as they are.
const kept = `is_dir, kind, size, mtime, width, height, duration_ms, codecs, has_embedded_art, broken, probed_mtime, added_at, text_subs`

// exec runs statements in turn until one fails.
type stmt struct {
	q    string
	args []any
}

func exec(tx *sql.Tx, list ...stmt) error {
	for _, s := range list {
		if _, err := tx.Exec(s.q, s.args...); err != nil {
			return err
		}
	}
	return nil
}

// apply brings the database in step with o, which the disk has already seen.
func (s *Service) apply(tx *sql.Tx, o op) error {
	in, out := o.in, o.out
	// Details of a work point to it by path; they are checked at the end.
	if _, err := tx.Exec(`PRAGMA defer_foreign_keys=ON`); err != nil {
		return err
	}
	// Whatever an earlier change put at the new place was taken away outside
	// the app, or this one could not go there. Undoing that change would now
	// move the wrong thing.
	if err := exec(tx, stmt{`UPDATE file_ops SET state='gone' WHERE state='done' AND id<>? AND root=? AND (to_rel=? OR (to_rel>=? AND to_rel<?))`,
		append([]any{o.id}, treeArgs(o.root, o.to)...)}); err != nil {
		return err
	}
	if in {
		// The name is new in there: whatever is stored about it is of
		// something removed by hand.
		if err := dropMarks(tx, o.root, o.to); err != nil {
			return err
		}
	}
	if err := moveMarks(tx, o.root, o.from, o.to); err != nil {
		return err
	}
	var err error
	switch {
	case in && !out:
		err = stash(tx, o)
	case out && !in:
		err = unstash(tx, o)
	default:
		err = moveFiles(tx, o)
	}
	if err != nil {
		return err
	}
	if a, b := path.Base(o.from), path.Base(o.to); a != b && !in && !out {
		if err := exec(tx,
			// Its first name is kept, until it has it again.
			stmt{`INSERT OR IGNORE INTO first_names(root, rel, name) VALUES(?,?,?)`, []any{o.root, o.to, a}},
			stmt{`DELETE FROM first_names WHERE root=? AND rel=? AND name=?`, []any{o.root, o.to, b}},
			// Not recognised under the old name: the new one gets its own try.
			stmt{`DELETE FROM works WHERE root=? AND rel=? AND state='none' AND manual=0`, []any{o.root, o.to}}); err != nil {
			return err
		}
	}
	if out && o.undoes == 0 {
		// Put back by hand: its deletion has nothing left to undo.
		if err := exec(tx, stmt{`UPDATE file_ops SET state='undone' WHERE state='done' AND id<>? AND root=? AND to_rel=? AND kind IN ('delete','undo')`,
			[]any{o.id, o.root, o.from}}); err != nil {
			return err
		}
	}
	// What was done before follows, so it can still be undone. The place
	// something came from follows only its folder, not a namesake.
	if err := exec(tx,
		stmt{`UPDATE file_ops SET to_rel=? || substr(to_rel, length(?)+1)
			WHERE state='done' AND id<>? AND root=? AND (to_rel=? OR (to_rel>=? AND to_rel<?))`,
			append([]any{o.to, o.from, o.id}, treeArgs(o.root, o.from)...)},
		stmt{`UPDATE file_ops SET from_rel=? || substr(from_rel, length(?)+1)
			WHERE state='done' AND id<>? AND root=? AND from_rel>=? AND from_rel<?`,
			[]any{o.to, o.from, o.id, o.root, o.from + "/", o.from + "0"}}); err != nil {
		return err
	}
	if !in && !out {
		if err := exec(tx, stmt{`UPDATE trash SET from_rel=? || substr(from_rel, length(?)+1)
			WHERE root=? AND from_rel>=? AND from_rel<?`, []any{o.to, o.from, o.root, o.from + "/", o.from + "0"}}); err != nil {
			return err
		}
	}
	return exec(tx,
		stmt{`UPDATE file_ops SET state='undone' WHERE id=?`, []any{o.undoes}},
		stmt{`UPDATE file_ops SET state='done' WHERE id=?`, []any{o.id}})
}

// moveFiles renames the index's rows, which keep their ids: what plays or is
// being converted goes on.
func moveFiles(tx *sql.Tx, o op) error {
	var known bool
	if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM files WHERE root=? AND rel=?)`, o.root, o.from).Scan(&known); err != nil || !known {
		return err // hidden, or a scan already saw the change
	}
	name := path.Base(o.to)
	if err := exec(tx,
		stmt{`DELETE FROM files WHERE ` + inTree, treeArgs(o.root, o.to)},
		// Below it first: the row itself has another parent and name.
		stmt{`UPDATE files SET rel=?1 || substr(rel, length(?2)+1), parent_rel=?1 || substr(parent_rel, length(?2)+1)
			WHERE root=?3 AND rel>=?4 AND rel<?5`, []any{o.to, o.from, o.root, o.from + "/", o.from + "0"}},
		stmt{`UPDATE files SET rel=?, parent_rel=?, name=? WHERE root=? AND rel=?`,
			[]any{o.to, parentOf(o.to), name, o.root, o.from}}); err != nil {
		return err
	}
	if o.isDir || strings.EqualFold(path.Ext(o.from), path.Ext(o.to)) {
		return nil
	}
	// Another extension may make it another kind of file; the scan after this
	// has it looked at again.
	return exec(tx, stmt{`UPDATE files SET kind=?, probed_mtime=NULL, broken=NULL, width=NULL, height=NULL, duration_ms=NULL, codecs=NULL,
		has_embedded_art=0, text_subs=NULL WHERE root=? AND rel=?`, []any{string(media.KindOf(name)), o.root, o.to}})
}

// stash takes what went to Delete out of the index.
func stash(tx *sql.Tx, o op) error {
	size, n := o.size, 1
	if o.isDir {
		if err := tx.QueryRow(`SELECT COALESCE(SUM(size),0), COUNT(*) FROM files WHERE root=? AND rel>=? AND rel<? AND is_dir=0`,
			o.root, o.from+"/", o.from+"0").Scan(&size, &n); err != nil {
			return err
		}
	}
	if err := exec(tx, stmt{`DELETE FROM trash WHERE root=? AND rel=?`, []any{o.root, o.to}}); err != nil {
		return err
	}
	var id int64
	w := o.what
	if err := tx.QueryRow(`INSERT INTO trash(root, rel, from_rel, is_dir, size, files, deleted_at, dev, ino, mtime, seen_files, seen_bytes)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?) RETURNING id`,
		o.root, o.to, o.from, o.isDir, size, n, time.Now().UnixMilli(), int64(w.dev), int64(w.ino), w.mtime, w.files, w.bytes).Scan(&id); err != nil {
		return err
	}
	return exec(tx,
		stmt{`INSERT INTO trash_files(trash_id, sub, ` + kept + `) SELECT ?, substr(rel, length(?)+2), ` + kept + ` FROM files WHERE ` + inTree,
			append([]any{id, o.from}, treeArgs(o.root, o.from)...)},
		stmt{`DELETE FROM files WHERE ` + inTree, treeArgs(o.root, o.from)})
}

// unstash puts it back into the index.
func unstash(tx *sql.Tx, o op) error {
	var id int64
	err := tx.QueryRow(`SELECT id FROM trash WHERE root=? AND rel=?`, o.root, o.from).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // the scan after this indexes it
	}
	if err != nil {
		return err
	}
	if err := exec(tx, stmt{`DELETE FROM files WHERE ` + inTree, treeArgs(o.root, o.to)}); err != nil {
		return err
	}
	var subs []string
	if err := each(tx, fmt.Sprintf(`SELECT sub, '' FROM trash_files WHERE trash_id=%d`, id), func(sub, _ string) { subs = append(subs, sub) }); err != nil {
		return err
	}
	ins, err := tx.Prepare(`INSERT INTO files(root, rel, parent_rel, name, ` + kept + `)
		SELECT ?, ?, ?, ?, ` + kept + ` FROM trash_files WHERE trash_id=? AND sub=?`)
	if err != nil {
		return err
	}
	defer ins.Close()
	for _, sub := range subs {
		rel := o.to
		if sub != "" {
			rel += "/" + sub
		}
		if _, err := ins.Exec(o.root, rel, parentOf(rel), path.Base(rel), id, sub); err != nil {
			return err
		}
	}
	return exec(tx, stmt{`DELETE FROM trash WHERE id=?`, []any{id}})
}
