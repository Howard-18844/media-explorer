package fileops

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/volumes"
)

// ---- removing for good ----
//
// Only what the app itself put in Delete goes, only as it was when the user
// was asked, and each entry only if it is still the one that was counted then.

const (
	hasChanged = Refusal("It has changed since the list was read. Look at it again first.")
	notOurs    = Refusal("Only what this app put in Delete can be removed for good.")
	holdsDrive = Refusal("Another drive is connected inside it, so nothing was removed.")
)

// Purging is what the user is asked about before it goes for good.
type Purging struct {
	Doomed
	Files int    `json:"files"`
	Bytes int64  `json:"bytes"`
	Error string `json:"error,omitempty"`
}

// found is one entry of something that is to go, what is in a folder before
// the folder.
type found struct {
	in   []*found
	name string
	fi   fs.FileInfo
}

type survey struct {
	h     hash.Hash
	dev   uint64
	files int
	bytes int64
}

// look goes through name in d and everything below, by the folders
// themselves: no link is followed.
func (v *survey) look(d *dir, name, rel string) (*found, error) {
	fi, err := d.Lstat(name)
	if err != nil {
		return nil, err
	}
	if device(fi) != v.dev {
		return nil, holdsDrive
	}
	f := &found{name: name, fi: fi}
	if !plain(fi) {
		v.files++
		v.bytes += fi.Size()
		fmt.Fprintf(v.h, "%q %d %d %d\n", rel, fi.Mode(), fi.Size(), fi.ModTime().UnixNano())
		return f, nil
	}
	fmt.Fprintf(v.h, "%q dir\n", rel)
	in, err := enter(d.Root, name)
	if err != nil {
		return nil, err
	}
	sub := &dir{in, filepath.Join(d.abs, name)}
	defer sub.Close()
	entries, err := entriesOf(in)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(entries, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	for _, e := range entries {
		c, err := v.look(sub, e.Name(), rel+"/"+e.Name())
		if err != nil {
			return nil, err
		}
		f.in = append(f.in, c)
	}
	return f, nil
}

// doomed finds what d names, with the drive locked, and counts it. gone: it is
// no longer there.
func (s *Service) doomed(root config.Root, rel string) (d *dir, f *found, p Purging, gone bool, err error) {
	parent := parentOf(rel)
	if parent == "" || !isTop(root, parentOf(parent)) || !volumes.TrashName(path.Base(parent)) || isTop(root, parent) {
		return nil, nil, p, false, notOurs
	}
	var id, at int64
	err = s.DB.QueryRow(`SELECT id, deleted_at FROM trash WHERE root=? AND rel=?`, root.Name, rel).Scan(&id, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, p, false, notOurs
	}
	if err != nil {
		return nil, nil, p, false, err
	}
	if !s.online(root, rel) {
		return nil, nil, p, false, isOffline
	}
	if err := s.ready(root, rel); err != nil {
		return nil, nil, p, false, err
	}
	if !volumes.InTrash(root, parent) {
		return nil, nil, p, false, notOurs // the mark is gone: a folder like any other
	}
	d, err = s.open(root, parent)
	if err != nil {
		return nil, nil, p, false, err
	}
	fail := func(err error) (*dir, *found, Purging, bool, error) {
		d.Close()
		return nil, nil, p, false, err
	}
	name := path.Base(rel)
	fi, err := d.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return d, nil, p, true, nil
	}
	if err != nil {
		return fail(err)
	}
	if !s.ours(root.Name, rel, d, name, fi) {
		return fail(notOurs)
	}
	if fi.IsDir() {
		if s.holdsKept(filepath.Join(d.abs, name)) {
			return fail(Refusal("It holds a folder this app itself works from."))
		}
		if held, err := holdsMount(filepath.Join(d.abs, name)); err != nil {
			return fail(err)
		} else if held {
			return fail(holdsDrive)
		}
	}
	here, err := d.Stat(".")
	if err != nil {
		return fail(err)
	}
	v := &survey{h: sha256.New(), dev: device(here)}
	f, err = v.look(d, name, "")
	if errors.Is(err, fs.ErrNotExist) {
		return fail(hasChanged) // somebody is at work in it
	}
	if err != nil {
		return fail(err)
	}
	p.Files, p.Bytes = v.files, v.bytes
	p.Stamp = stamp(id, at, fi) + "." + hex.EncodeToString(v.h.Sum(nil)[:16])
	return d, f, p, false, nil
}

// PlanPurge counts what would go for good, everything in it included. Only
// with the stamp it gives does Purge remove anything. The stamps it is given
// are those of the list, so another thing of the same name is noticed.
func (s *Service) PlanPurge(items []Doomed) []Purging {
	out := []Purging{}
	for _, it := range items {
		p, err := s.planPurge(it)
		p.Path = it.Path
		if err != nil {
			p.Error = Explain(err)
		}
		out = append(out, p)
	}
	return out
}

func (s *Service) planPurge(it Doomed) (Purging, error) {
	root, rel, err := s.Roots.Split(it.Path)
	if err != nil {
		return Purging{}, err
	}
	unlock, err := s.hold(volumes.Ref{Root: root, Rel: rel})
	if err != nil {
		return Purging{}, err
	}
	defer unlock()
	d, _, p, gone, err := s.doomed(root, rel)
	if err != nil {
		return p, err
	}
	d.Close()
	if gone {
		return p, notThere
	}
	if !strings.HasPrefix(p.Stamp, it.Stamp+".") {
		return Purging{}, hasChanged
	}
	return p, nil
}

// Purge removes things in a Delete folder for good. Each must be there exactly
// as PlanPurge counted it.
func (s *Service) Purge(ctx context.Context, items []Doomed) *Result {
	r := newResult()
	for _, it := range items {
		if err := s.purge(it); err != nil {
			r.fail(it.Path, err)
		} else {
			r.Done = append(r.Done, Change{From: it.Path})
		}
		tick(ctx)
	}
	return r
}

func (s *Service) purge(it Doomed) error {
	if s.isStopping() {
		return stopping
	}
	root, rel, err := s.Roots.Split(it.Path)
	if err != nil {
		return err
	}
	unlock, err := s.hold(volumes.Ref{Root: root, Rel: rel})
	if err != nil {
		return err
	}
	defer unlock()
	d, f, p, gone, err := s.doomed(root, rel)
	if err != nil {
		return err
	}
	defer d.Close()
	if !gone {
		if p.Stamp != it.Stamp {
			return hasChanged
		}
		// Said first: from here on it may no longer be whole.
		var was bool
		if err := s.DB.QueryRow(`SELECT purging FROM trash WHERE root=? AND rel=?`, root.Name, rel).Scan(&was); err != nil {
			return err
		}
		if _, err := s.DB.Exec(`UPDATE trash SET purging=1 WHERE root=? AND rel=?`, root.Name, rel); err != nil {
			return err
		}
		var n removed
		if err := s.remove(d, f, path.Base(rel), &n); err != nil {
			if n.all == 0 {
				if !was {
					_, err2 := s.DB.Exec(`UPDATE trash SET purging=0 WHERE root=? AND rel=?`, root.Name, rel)
					err = errors.Join(err, err2)
				}
				return err
			}
			slog.Error("fileops: removing for good was cut off", "err", err)
			s.note(root.Name, rel, d)
			return Refusal(fmt.Sprintf("Only part of it could be removed: %d of %d files are gone for good. The rest is still in Delete.", n.files, p.Files))
		}
		if err := syncDir(d); err != nil {
			return unanswered
		}
	}
	if err := s.forgetNow(root.Name, rel); err != nil {
		slog.Error("fileops: noting what was removed for good", "err", err)
		return Refusal("It was removed for good, but the app could not note that. Its list is put right at the next start.")
	}
	return nil
}

func (s *Service) forgetNow(root, rel string) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := s.forget(tx, root, rel); err != nil {
		return err
	}
	return tx.Commit()
}

// purging lists what was being removed for good on a root.
func (s *Service) purging(root string) ([]string, error) {
	rows, err := s.DB.Query(`SELECT rel FROM trash WHERE root=? AND purging=1`, root)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var rel string
		if err := rows.Scan(&rel); err != nil {
			return nil, err
		}
		out = append(out, rel)
	}
	return out, rows.Err()
}

// clearPurged forgets what is gone altogether but was not noted as that. Only
// a marked Delete folder that opens can say so: a drive that is away can't.
func (s *Service) clearPurged(root config.Root, vol string) error {
	if !s.online(root, vol) {
		return nil
	}
	list, err := s.purging(root.Name)
	if err != nil {
		return err
	}
	for _, rel := range list {
		parent := parentOf(rel)
		if top(root, rel) != vol || !volumes.InTrash(root, parent) {
			continue
		}
		d, err := s.open(root, parent)
		if err != nil {
			continue
		}
		_, err = d.Lstat(path.Base(rel))
		d.Close()
		if errors.Is(err, fs.ErrNotExist) {
			if err := s.forgetNow(root.Name, rel); err != nil {
				return err
			}
		}
	}
	return nil
}

// note stores anew what is left of a folder that was removed in part, so it
// is still known for the app's on a drive without lasting numbers.
func (s *Service) note(root, rel string, d *dir) {
	name := path.Base(rel)
	fi, err := d.Lstat(name)
	if err != nil || !plain(fi) {
		return
	}
	w := identify(d, name, fi)
	if _, err := s.DB.Exec(`UPDATE trash SET seen_files=?, seen_bytes=? WHERE root=? AND rel=?`, w.files, w.bytes, root, rel); err != nil {
		slog.Error("fileops: noting what is left in Delete", "err", err)
	}
}

// removed counts what went: files, and everything, folders too.
type removed struct{ files, all int }

// drop removes f. A drive may report an error after it did so all the same.
func (n *removed) drop(d *dir, f *found) error {
	err := d.Remove(f.name) // refuses a folder that is not empty
	if err != nil {
		if _, serr := d.Lstat(f.name); !errors.Is(serr, fs.ErrNotExist) {
			return err
		}
	}
	n.all++
	if !plain(f.fi) {
		n.files++
	}
	return err
}

// remove takes away f and what was counted in it, and nothing that came since.
func (s *Service) remove(d *dir, f *found, rel string, n *removed) error {
	if s.isStopping() {
		return stopping
	}
	if s.purged != nil {
		if err := s.purged(rel); err != nil {
			return err
		}
	}
	now, err := d.Lstat(f.name)
	if err != nil {
		return err
	}
	if !os.SameFile(now, f.fi) || device(now) != device(f.fi) || plain(now) != plain(f.fi) {
		return hasChanged
	}
	if !plain(f.fi) {
		if now.Size() != f.fi.Size() || !now.ModTime().Equal(f.fi.ModTime()) {
			return hasChanged
		}
		return n.drop(d, f)
	}
	in, err := enter(d.Root, f.name)
	if err != nil {
		return err
	}
	sub := &dir{in, filepath.Join(d.abs, f.name)}
	for _, c := range f.in {
		if err := s.remove(sub, c, rel+"/"+c.name, n); err != nil {
			sub.Close()
			return err
		}
	}
	list, err := entriesOf(in)
	sub.Close()
	if err != nil {
		return err
	}
	if len(list) > 0 {
		return hasChanged
	}
	return n.drop(d, f)
}
