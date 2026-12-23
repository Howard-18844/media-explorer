package fileops

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/volumes"
)

// Deleted is one thing in a Delete folder.
type Deleted struct {
	ID      int64  `json:"id,omitempty"` // 0: it was not put there by this app
	Path    string `json:"path"`         // where it is now
	Name    string `json:"name"`         // as it was called
	Drive   string `json:"drive"`
	From    string `json:"from,omitempty"` // the folder it came from
	Dir     bool   `json:"dir,omitempty"`
	Kind    string `json:"kind"`
	Size    int64  `json:"size"`
	Files   int    `json:"files"`
	At      int64  `json:"at,omitempty"`
	Offline bool   `json:"offline,omitempty"`
	Stamp   string `json:"stamp,omitempty"`   // which thing this is: another one can get the same path later
	Partial bool   `json:"partial,omitempty"` // removing it for good was cut off; the rest is there
}

// Doomed is one thing to remove for good, as the page saw it.
type Doomed struct {
	Path  string `json:"path"`
	Stamp string `json:"stamp"`
}

func stamp(id, at int64, fi fs.FileInfo) string {
	return fmt.Sprintf("%d.%d.%t.%d.%d", id, at, fi.IsDir(), fi.Size(), fi.ModTime().UnixNano())
}

type trashRow struct {
	Deleted
	root, rel, fromRel string
	seen               bool
}

func (s *Service) trashRows() ([]*trashRow, error) {
	rows, err := s.DB.Query(`SELECT t.id, t.root, t.rel, t.from_rel, t.is_dir, t.size, t.files, t.deleted_at, t.purging,
		COALESCE((SELECT kind FROM trash_files f WHERE f.trash_id=t.id AND f.sub=''), iif(t.is_dir, 'dir', 'other'))
		FROM trash t ORDER BY t.deleted_at DESC, t.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*trashRow
	for rows.Next() {
		t := &trashRow{}
		if err := rows.Scan(&t.ID, &t.root, &t.rel, &t.fromRel, &t.Dir, &t.Size, &t.Files, &t.At, &t.Partial, &t.Kind); err != nil {
			return nil, err
		}
		t.Name, t.Path, t.From = path.Base(t.fromRel), client(t.root, t.rel), client(t.root, parentOf(t.fromRel))
		out = append(out, t)
	}
	return out, rows.Err()
}

// drives lists the top folder of every drive that is connected.
func (s *Service) drives() []place {
	var out []place
	for _, r := range s.Roots.List() {
		if !r.Removable {
			if s.online(r, "") {
				out = append(out, place{root: r})
			}
			continue
		}
		entries, err := os.ReadDir(r.Path)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() && !strings.HasPrefix(e.Name(), ".") && s.online(r, e.Name()) {
				out = append(out, place{root: r, path: e.Name()})
			}
		}
	}
	return out
}

func driveName(root config.Root, rel string) string {
	if v := top(root, rel); v != "" {
		return v
	}
	return root.Name
}

// Trash lists what is in the Delete folders, newest first, including what
// somebody else put there. Drives that are not connected show what was there.
func (s *Service) Trash() ([]Deleted, error) {
	rows, err := s.trashRows()
	if err != nil {
		return nil, err
	}
	known := map[string]*trashRow{}
	for _, t := range rows {
		known[t.root+"\x00"+t.rel] = t
	}
	var foreign []Deleted
	for _, d := range s.drives() {
		s.eachTrash(d, func(rel string, in *dir, e fs.DirEntry) {
			fi, err := in.Lstat(e.Name())
			if err != nil {
				return // gone just now
			}
			// Another thing under the name of one the app put there is
			// listed like any other the app did not put there.
			if t := known[d.root.Name+"\x00"+rel]; t != nil && s.ours(t.root, t.rel, in, e.Name(), fi) {
				t.seen, t.Stamp = true, stamp(t.ID, t.At, fi)
				return
			}
			f := Deleted{Path: client(d.root.Name, rel), Name: e.Name(), Drive: driveName(d.root, rel), Dir: e.IsDir(), Kind: "other", Files: 1}
			if e.IsDir() {
				f.Kind, f.Files = "dir", 0
			} else {
				f.Size = fi.Size()
			}
			foreign = append(foreign, f)
		})
	}
	out := []Deleted{}
	for _, t := range rows {
		root, ok := s.root(t.root)
		if !ok {
			continue
		}
		t.Drive, t.Offline = driveName(root, t.rel), !s.online(root, t.rel)
		if t.seen || t.Offline { // else removed by hand
			out = append(out, t.Deleted)
		}
	}
	return append(out, foreign...), nil
}

// ours reports whether name in d is still what was put there as rel.
func (s *Service) ours(root, rel string, d *dir, name string, fi fs.FileInfo) bool {
	want, isDir, known, err := s.stored(root, rel)
	if err != nil {
		slog.Error("fileops: reading what is in Delete", "err", err)
	}
	return known && match(want, isDir, d, name, fi)
}

// eachTrash calls fn for everything in the Delete folders of one drive. One
// that can't be read is left out, whatever the others hold.
func (s *Service) eachTrash(p place, fn func(rel string, in *dir, e fs.DirEntry)) {
	t, err := s.open(p.root, p.path)
	if err != nil {
		return
	}
	defer t.Close()
	entries, err := entriesOf(t.Root)
	if err != nil {
		return
	}
	for _, name := range trashDirs(t, entries) {
		dirRel := joinRel(p.path, name)
		d, err := s.open(p.root, dirRel)
		if err != nil {
			continue
		}
		in, err := entriesOf(d.Root)
		if err != nil {
			slog.Warn("fileops: reading a Delete folder", "root", p.root.Name, "err", err)
		}
		for _, e := range in {
			if e.Name() != volumes.TrashMark {
				fn(joinRel(dirRel, e.Name()), d, e)
			}
		}
		d.Close()
	}
}

// Restore puts things from Delete back where they were, with a number when
// the name has been taken since.
func (s *Service) Restore(ctx context.Context, ids []int64) *Result {
	r := newResult()
	batch := s.number()
	rows, err := s.trashRows()
	if err != nil {
		r.fail("", err)
	}
	// A folder goes back before what was deleted from inside it.
	slices.SortStableFunc(rows, func(a, b *trashRow) int { return strings.Count(a.fromRel, "/") - strings.Count(b.fromRel, "/") })
	found := 0
	for _, t := range rows {
		if !slices.Contains(ids, t.ID) {
			continue
		}
		found++
		if err := s.restoreTurn(ctx, batch, t, r); err != nil {
			r.fail(client(t.root, t.fromRel), err)
		}
	}
	if err == nil && found < len(ids) {
		r.fail("", notThere)
	}
	return s.finish(r)
}

func (s *Service) restoreTurn(ctx context.Context, batch int64, t *trashRow, r *Result) error {
	defer tick(ctx)
	root, ok := s.root(t.root)
	if !ok {
		return isOffline
	}
	if s.isStopping() {
		return stopping
	}
	unlock, err := s.hold(volumes.Ref{Root: root, Rel: t.rel})
	if err != nil {
		return err
	}
	defer unlock()
	if !s.online(root, t.rel) {
		return isOffline
	}
	if err := s.ready(root, t.rel); err != nil {
		return err
	}
	return s.restore(root, batch, t, r)
}

func (s *Service) restore(root config.Root, batch int64, t *trashRow, r *Result) error {
	// Its folder may be known under a new name since it was read.
	if err := s.DB.QueryRow(`SELECT from_rel FROM trash WHERE id=? AND root=? AND rel=? AND deleted_at=?`, t.ID, t.root, t.rel, t.At).Scan(&t.fromRel); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return notThere
		}
		return err
	}
	if _, err := s.present(root, t.rel); err != nil {
		return err
	}
	if err := s.mkParents(root, parentOf(t.fromRel), r); err != nil {
		return err
	}
	d, err := s.open(root, parentOf(t.fromRel))
	if err != nil {
		return err
	}
	name, err := freeName(d, path.Base(t.fromRel), t.Dir, nil)
	d.Close()
	if err != nil {
		return err
	}
	o := op{batch: batch, kind: kindRestore, from: t.rel, to: joinRel(parentOf(t.fromRel), name), isDir: t.Dir}
	if err := s.step(root, o); err != nil {
		return err
	}
	if name != path.Base(t.fromRel) {
		r.Note = "The old name was taken, so it is back as “" + name + "”."
	}
	r.did(root, o)
	return nil
}

func (s *Service) forget(tx *sql.Tx, root, rel string) error {
	if err := dropMarks(tx, root, rel); err != nil {
		return err
	}
	return exec(tx,
		stmt{`DELETE FROM trash WHERE root=? AND rel=?`, []any{root, rel}},
		stmt{`DELETE FROM file_ops WHERE root=? AND state='done' AND (to_rel=? OR (to_rel>=? AND to_rel<?))`, treeArgs(root, rel)})
}

// Recent is one press of a button that can still be undone.
type Recent struct {
	Batch int64  `json:"batch"`
	Kind  string `json:"kind"`
	Count int    `json:"count"`
	From  string `json:"from"` // of the first
	To    string `json:"to"`
	At    int64  `json:"at"`
}

// Changes lists the latest changes that can be undone, newest first.
func (s *Service) Changes(limit int) ([]Recent, error) {
	rows, err := s.DB.Query(`SELECT o.batch, o.kind, (SELECT COUNT(*) FROM file_ops c WHERE c.batch=o.batch AND c.state='done'),
			o.root, o.from_rel, o.to_rel, o.at
		FROM file_ops o JOIN (SELECT MIN(id) id FROM file_ops WHERE state='done' AND kind<>'undo' GROUP BY batch) f ON f.id=o.id
		ORDER BY o.batch DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Recent{}
	for rows.Next() {
		var c Recent
		var root, from, to string
		if err := rows.Scan(&c.Batch, &c.Kind, &c.Count, &root, &from, &to, &c.At); err != nil {
			return nil, err
		}
		c.From, c.To = client(root, from), client(root, to)
		out = append(out, c)
	}
	return out, rows.Err()
}

// Follow finds where something renamed or moved lately is now, for a page
// that still knows it by its old path.
func (s *Service) Follow(root, rel string) (string, bool) {
	at := rel
	for range 8 {
		var from, to string
		err := s.DB.QueryRow(`SELECT from_rel, to_rel FROM file_ops WHERE state='done' AND root=?1
			AND (from_rel=?2 OR substr(?2, 1, length(from_rel)+1)=from_rel || '/') ORDER BY id DESC LIMIT 1`, root, at).Scan(&from, &to)
		if err != nil {
			break
		}
		at = to + strings.TrimPrefix(at, from)
		var there bool
		if s.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM files WHERE root=? AND rel=?)`, root, at).Scan(&there) == nil && there {
			return at, true
		}
	}
	return "", false
}
