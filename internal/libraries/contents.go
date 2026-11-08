package libraries

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync"

	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/media"
	"github.com/davidho/media-explorer/internal/volumes"
)

// View selects what a library lists: "items", "folders" or "files".
type View string

const (
	ViewItems   View = "items"
	ViewFolders View = "folders"
	ViewFiles   View = "files"
)

// FolderState is a library folder with its availability: "ok", "offline"
// (its drive is not online; rows are still returned) or "missing" (the root
// is not configured or the folder is not in the index; no rows).
type FolderState struct {
	Folder
	State string
}

const fileCols = `f.id, f.root, f.rel, f.parent_rel, f.name, f.is_dir, f.kind, f.size, f.mtime,
	f.width, f.height, f.duration_ms, f.has_embedded_art, f.broken,
	(f.probed_mtime IS NOT NULL AND f.probed_mtime = f.mtime), f.added_at`

// scanRow mirrors index.scanRow; extra receives trailing columns.
func scanRow(rows *sql.Rows, extra ...any) (index.FileRow, error) {
	var r index.FileRow
	var kind string
	var w, h, dur sql.NullInt64
	var broken sql.NullString
	dest := append([]any{&r.ID, &r.Root, &r.Rel, &r.ParentRel, &r.Name, &r.IsDir, &kind, &r.Size, &r.MTime,
		&w, &h, &dur, &r.HasEmbeddedArt, &broken, &r.Probed, &r.AddedAt}, extra...)
	if err := rows.Scan(dest...); err != nil {
		return index.FileRow{}, err
	}
	r.Kind = media.Kind(kind)
	r.Width, r.Height, r.DurationMs, r.Broken = int(w.Int64), int(h.Int64), dur.Int64, broken.String
	return r, nil
}

// subtreeWhere returns the predicate (on files aliased f) matching every row
// below folder. It is a range on UNIQUE(root, rel), so no LIKE is needed:
// '0' is the character after '/'.
func subtreeWhere(f Folder) (string, []any) {
	if f.Rel == "" {
		return `f.root = ?`, []any{f.Root}
	}
	return `f.root = ? AND f.rel >= ? || '/' AND f.rel < ? || '0'`, []any{f.Root, f.Rel, f.Rel}
}

func kindList(kinds []media.Kind) (string, []any) {
	ph := make([]string, len(kinds))
	args := make([]any, len(kinds))
	for i, k := range kinds {
		ph[i], args[i] = "?", string(k)
	}
	return strings.Join(ph, ","), args
}

// FolderState is f's availability: "missing" when its root is not configured
// or it is not an indexed folder, "offline" when online (non-nil) reports its
// volume offline, else "ok".
func (s Store) FolderState(f Folder, online func(root, vol string) bool) (string, error) {
	var root config.Root
	found := false
	for _, r := range s.Roots.List() {
		if r.Name == f.Root {
			root, found = r, true
			break
		}
	}
	if !found {
		return "missing", nil
	}
	if f.Rel != "" {
		row, err := s.Index.Lookup(f.Root, f.Rel)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && !row.IsDir) {
			return "missing", nil
		}
		if err != nil {
			return "", err
		}
	}
	if online != nil && !online(f.Root, volumes.VolumeOf(root, f.Rel)) {
		return "offline", nil
	}
	return "ok", nil
}

// Contents returns the rows for a library view plus each folder's state. Rows
// are unsorted; the API sorts with the same code as /api/ls.
func (s Store) Contents(ctx context.Context, lib Library, v View, online func(root, vol string) bool) ([]index.FileRow, []FolderState, error) {
	switch v {
	case ViewItems, ViewFolders, ViewFiles:
	default:
		return nil, nil, ValidationError{"view", "must be items, folders or files"}
	}
	states := make([]FolderState, 0, len(lib.Folders))
	for _, f := range lib.Folders {
		st, err := s.FolderState(f, online)
		if err != nil {
			return nil, nil, err
		}
		states = append(states, FolderState{Folder: f, State: st})
	}

	// One query per folder, run concurrently (SQLite WAL allows parallel
	// readers) and concatenated in folder order.
	parts := make([][]index.FileRow, len(states))
	errs := make([]error, len(states))
	var wg sync.WaitGroup
	for i, st := range states {
		if st.State == "missing" {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			switch v {
			case ViewItems:
				parts[i], errs[i] = s.itemRows(ctx, st.Folder, lib.Type)
			case ViewFolders:
				parts[i], errs[i] = s.folderRows(ctx, st.Folder, lib.Type)
			case ViewFiles:
				parts[i], errs[i] = s.fileRows(ctx, st.Folder, lib.Type)
			}
		}()
	}
	wg.Wait()
	var rows []index.FileRow
	for i := range parts {
		if errs[i] != nil {
			return nil, nil, errs[i]
		}
		rows = append(rows, parts[i]...)
	}
	return rows, states, nil
}

func (s Store) query(ctx context.Context, q string, args []any, extra func() []any, each func(index.FileRow) error) error {
	rs, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return err
	}
	defer rs.Close()
	for rs.Next() {
		var ex []any
		if extra != nil {
			ex = extra()
		}
		r, err := scanRow(rs, ex...)
		if err != nil {
			return err
		}
		if err := each(r); err != nil {
			return err
		}
	}
	return rs.Err()
}

func (s Store) fileRows(ctx context.Context, f Folder, t Type) ([]index.FileRow, error) {
	where, args := subtreeWhere(f)
	ks, kargs := kindList(KindsFor(t))
	var out []index.FileRow
	err := s.query(ctx, `SELECT `+fileCols+` FROM files f WHERE `+where+` AND f.is_dir=0 AND f.kind IN (`+ks+`)`,
		append(args, kargs...), nil, func(r index.FileRow) error { out = append(out, r); return nil })
	return out, err
}

func (s Store) folderRows(ctx context.Context, f Folder, t Type) ([]index.FileRow, error) {
	ks, kargs := kindList(KindsFor(t))
	var out []index.FileRow
	err := s.query(ctx, `SELECT `+fileCols+` FROM files f WHERE f.root=? AND f.parent_rel=?
		AND (f.is_dir=1 OR f.kind IN (`+ks+`))`,
		append([]any{f.Root, f.Rel}, kargs...), nil, func(r index.FileRow) error { out = append(out, r); return nil })
	return out, err
}

// idBatch is the number of ids per IN query.
const idBatch = 500

func itemDirsSQL(where string) string {
	return `SELECT ` + fileCols + `, i.dir_id IS NOT NULL, m.kind FROM files f
		LEFT JOIN item_folders i ON i.dir_id=f.id
		LEFT JOIN files m ON m.id = json_extract(i.main_ids, '$[0]')
		WHERE ` + where + ` AND f.is_dir=1`
}

func looseSQL(n int, ks string) string {
	return `SELECT ` + fileCols + ` FROM files f WHERE f.root=? AND f.parent_rel IN (` +
		strings.TrimSuffix(strings.Repeat("?,", n), ",") + `) AND f.is_dir=0 AND f.kind IN (` + ks + `)`
}

func (s Store) itemRows(ctx context.Context, f Folder, t Type) ([]index.FileRow, error) {
	where, args := subtreeWhere(f)
	kinds := KindsFor(t)
	want := map[string]bool{}
	for _, k := range kinds {
		want[string(k)] = true
	}

	// Every directory in the subtree. Those with an item_folders row are
	// items, classified by the kind of their first main file (joined in the
	// same query); the rest hold loose files unless they sit inside an item.
	var out []index.FileRow
	// Nested item dirs are listed as items too: every item folder under the
	// library folder counts.
	var dirs []string          // non-item dirs
	items := map[string]bool{} // every item dir, whatever its kind
	var isItem bool
	var mainKind sql.NullString
	err := s.query(ctx, itemDirsSQL(where), args,
		func() []any { return []any{&isItem, &mainKind} },
		func(r index.FileRow) error {
			switch {
			case !isItem:
				dirs = append(dirs, r.Rel)
			default:
				items[r.Rel] = true
				if t == TypeMixed || want[mainKind.String] {
					out = append(out, r)
				}
			}
			return nil
		})
	if err != nil {
		return nil, err
	}
	// Parents of loose files: the folder itself and the non-item dirs that
	// are not inside an item folder (an item's Extras/ belongs to it).
	plain := []string{f.Rel}
	for _, d := range dirs {
		if !insideItem(d, f.Rel, items) {
			plain = append(plain, d)
		}
	}
	if f.Rel != "" {
		var n int
		err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM files f JOIN item_folders i ON i.dir_id=f.id
			WHERE f.root=? AND f.rel=?`, f.Root, f.Rel).Scan(&n)
		if err != nil {
			return nil, err
		}
		if n > 0 {
			plain = nil // the folder itself is an item, so nothing in it is loose
		}
	}

	// Loose files: media files directly inside the folder or a non-item
	// directory. Looked up through files_parent so item contents are never read.
	ks, kargs := kindList(kinds)
	for start := 0; start < len(plain); start += idBatch {
		batch := plain[start:min(start+idBatch, len(plain))]
		args := []any{f.Root}
		for _, p := range batch {
			args = append(args, p)
		}
		args = append(args, kargs...)
		err := s.query(ctx, looseSQL(len(batch), ks),
			args, nil, func(r index.FileRow) error { out = append(out, r); return nil })
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// insideItem reports whether an ancestor of rel below top is an item folder.
func insideItem(rel, top string, items map[string]bool) bool {
	for {
		i := strings.LastIndexByte(rel, '/')
		if i < 0 || (top != "" && i <= len(top)) {
			return false
		}
		rel = rel[:i]
		if items[rel] {
			return true
		}
	}
}
