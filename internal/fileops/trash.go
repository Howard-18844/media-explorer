package fileops

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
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
	Stamp   string `json:"stamp,omitempty"` // which thing this is: another one can get the same path later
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
	rows, err := s.DB.Query(`SELECT t.id, t.root, t.rel, t.from_rel, t.is_dir, t.size, t.files, t.deleted_at,
		COALESCE((SELECT kind FROM trash_files f WHERE f.trash_id=t.id AND f.sub=''), iif(t.is_dir, 'dir', 'other'))
		FROM trash t ORDER BY t.deleted_at DESC, t.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*trashRow
	for rows.Next() {
		t := &trashRow{}
		if err := rows.Scan(&t.ID, &t.root, &t.rel, &t.fromRel, &t.Dir, &t.Size, &t.Files, &t.At, &t.Kind); err != nil {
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
		dirRel, abs, err := s.trashDir(d.root, joinRel(d.path, "x"), false)
		if err != nil {
			continue
		}
		entries, err := os.ReadDir(abs)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			rel := joinRel(dirRel, e.Name())
			fi, err := os.Lstat(filepath.Join(abs, e.Name()))
			if err != nil {
				continue // gone just now
			}
			if t := known[d.root.Name+"\x00"+rel]; t != nil {
				t.seen, t.Stamp = true, stamp(t.ID, t.At, fi)
				continue
			}
			f := Deleted{Path: client(d.root.Name, rel), Name: e.Name(), Drive: driveName(d.root, rel), Dir: e.IsDir(), Kind: "other", Files: 1, Stamp: stamp(0, 0, fi)}
			if e.IsDir() {
				f.Kind, f.Files = "dir", 0
			} else {
				f.Size = fi.Size()
			}
			foreign = append(foreign, f)
		}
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

// Restore puts things from Delete back where they were, with a number when
// the name has been taken since.
func (s *Service) Restore(ctx context.Context, ids []int64) *Result {
	ctx = context.WithoutCancel(ctx)
	r := newResult()
	batch, end := s.begin()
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
		root, ok := s.root(t.root)
		p := client(t.root, t.fromRel)
		if !ok || !s.online(root, t.rel) {
			r.fail(p, isOffline)
			continue
		}
		if !s.ready(root, r) {
			continue
		}
		if err := s.restore(root, batch, t, r); err != nil {
			r.fail(p, err)
		}
	}
	if err == nil && found < len(ids) {
		r.fail("", notThere)
	}
	end()
	return s.finish(ctx, r)
}

func (s *Service) restore(root config.Root, batch int64, t *trashRow, r *Result) error {
	// Its folder may be known under a new name since it was read.
	if err := s.DB.QueryRow(`SELECT from_rel FROM trash WHERE id=?`, t.ID).Scan(&t.fromRel); err != nil {
		return err
	}
	if err := s.present(root, t.rel); err != nil {
		return err
	}
	if err := s.mkParents(root, parentOf(t.fromRel), r); err != nil {
		return err
	}
	dir, err := s.folder(root, parentOf(t.fromRel))
	if err != nil {
		return err
	}
	name, err := freeName(dir, path.Base(t.fromRel), t.Dir, nil)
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

// Purge removes things in a Delete folder for good. Each path must name one
// thing directly in it, and still be the thing that was listed.
func (s *Service) Purge(items []Doomed) *Result {
	r := newResult()
	_, end := s.begin()
	defer end()
	for _, d := range items {
		if err := s.purge(d); err != nil {
			r.fail(d.Path, err)
			continue
		}
		r.Done = append(r.Done, Change{From: d.Path})
	}
	return r
}

func (s *Service) purge(d Doomed) error {
	root, rel, err := s.Roots.Split(d.Path)
	if err != nil {
		return err
	}
	parent := parentOf(rel)
	if !volumes.InTrash(root, rel) || isTop(root, parent) || !isTop(root, parentOf(parent)) {
		return Refusal("Only what is in Delete can be removed for good.")
	}
	if !s.online(root, rel) {
		return isOffline
	}
	if err := s.recover(root.Name); err != nil {
		return err
	}
	dir, err := s.folder(root, parent)
	if err != nil {
		return err
	}
	abs := filepath.Join(dir, path.Base(rel))
	fi, err := os.Lstat(abs)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err == nil {
		var id, at int64
		if err := s.DB.QueryRow(`SELECT id, deleted_at FROM trash WHERE root=? AND rel=?`, root.Name, rel).Scan(&id, &at); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if d.Stamp != stamp(id, at, fi) {
			return Refusal("It has changed since the list was read. Look at it again first.")
		}
	}
	if err == nil && fi.IsDir() && s.holdsKept(abs) {
		return Refusal("It holds a folder this app itself works from.")
	}
	if err := os.RemoveAll(abs); err != nil { // links inside are removed, not followed
		return err
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := s.forget(tx, root.Name, rel); err != nil {
		return err
	}
	return tx.Commit()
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
