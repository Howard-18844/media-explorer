package fileops

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/media"
	"github.com/davidho/media-explorer/internal/volumes"
)

// place is an indexed file or folder a request names.
type place struct {
	root config.Root
	row  index.FileRow
	path string // as the client wrote it
}

// find looks a client path up in the index.
func (s *Service) find(p string) (place, error) {
	root, rel, err := s.Roots.Split(p)
	if err != nil {
		return place{}, err
	}
	if isTop(root, rel) {
		return place{}, Refusal("A drive itself can't be renamed, moved or deleted.")
	}
	if volumes.InTrash(root, rel) {
		return place{}, Refusal("It is in Delete already.")
	}
	row, err := index.Store{DB: s.DB}.Lookup(root.Name, rel)
	if errors.Is(err, sql.ErrNoRows) {
		return place{}, notThere
	}
	return place{root, row, p}, err
}

// places finds each of paths. What is inside another one of them goes with it,
// so it is left out.
func (s *Service) places(paths []string, r *Result) []place {
	list := slices.Clone(paths)
	slices.SortFunc(list, func(a, b string) int { return strings.Compare(a+"/", b+"/") })
	var out []place
	last := ""
	for _, p := range slices.Compact(list) {
		if last != "" && below(p, last) {
			continue
		}
		pl, err := s.find(p)
		if err != nil {
			r.fail(p, err)
			continue
		}
		out = append(out, pl)
		last = p
	}
	return out
}

// ready finishes what was cut off on a drive before anything new is done.
func (s *Service) ready(root config.Root, r *Result) bool {
	if err := s.recover(root.Name); err != nil {
		r.fail(root.Name, Refusal("An earlier change on this drive could not be finished yet. Try again."))
		return false
	}
	return true
}

// NewName is a file or folder and the name it is to have.
type NewName struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

// Rename gives each its new name. With beside, subtitles and lyrics named like
// a file are renamed with it.
func (s *Service) Rename(ctx context.Context, items []NewName, beside bool) *Result {
	ctx = context.WithoutCancel(ctx) // a closed page doesn't stop it half way
	r := newResult()
	batch, end := s.begin()
	// What is deepest first, so no path changes before its turn.
	items = slices.Clone(items)
	slices.SortStableFunc(items, func(a, b NewName) int { return strings.Count(b.Path, "/") - strings.Count(a.Path, "/") })
	for _, it := range items {
		p, err := s.find(it.Path)
		if err == nil {
			err = checkName(it.Name, p.row.Name, p.row.IsDir)
		}
		to := joinRel(p.row.ParentRel, it.Name)
		if err == nil && volumes.InTrash(p.root, to) {
			err = Refusal("“Delete” is where deleted files go. Pick another name.")
		}
		if err != nil {
			r.fail(it.Path, err)
			continue
		}
		if it.Name == p.row.Name || !s.ready(p.root, r) {
			continue
		}
		var with []index.FileRow
		if beside {
			if with, err = s.beside(p.row); err != nil {
				r.fail(it.Path, err)
				continue
			}
		}
		o := op{batch: batch, kind: kindRename, from: p.row.Rel, to: to, isDir: p.row.IsDir}
		if err := s.step(p.root, o); err != nil {
			r.fail(it.Path, err)
			continue
		}
		r.did(p.root, o)
		was, _ := splitName(p.row.Name, false)
		now, _ := splitName(it.Name, false)
		for _, f := range with {
			o := op{batch: batch, kind: kindRename, from: f.Rel, to: joinRel(f.ParentRel, now+strings.TrimPrefix(f.Name, was))}
			if err := s.step(p.root, o); err != nil {
				r.fail(client(f.Root, f.Rel), err)
				continue
			}
			r.did(p.root, o)
		}
	}
	end()
	return s.finish(ctx, r)
}

// beside lists the subtitles and lyrics that belong to a video or song by
// their name: "Film.srt" and "Film.en.ass" to "Film.mkv", but not
// "Film.Extended.srt" when there is a "Film.Extended.mkv".
func (s *Service) beside(f index.FileRow) ([]index.FileRow, error) {
	if f.Kind != media.KindVideo && f.Kind != media.KindAudio {
		return nil, nil
	}
	stem, _ := splitName(f.Name, false)
	all, err := index.Store{DB: s.DB}.Children(f.Root, f.ParentRel)
	if err != nil {
		return nil, err
	}
	var longer []string
	for _, c := range all {
		if c.Kind == media.KindVideo || c.Kind == media.KindAudio {
			if st, _ := splitName(c.Name, false); strings.HasPrefix(st, stem+".") {
				longer = append(longer, st+".")
			}
		}
	}
	var out []index.FileRow
	for _, c := range all {
		if c.Kind == media.KindSubtitle && strings.HasPrefix(c.Name, stem+".") &&
			!slices.ContainsFunc(longer, func(l string) bool { return strings.HasPrefix(c.Name, l) }) {
			out = append(out, c)
		}
	}
	return out, nil
}

// About is what the rename window needs to know.
type About struct {
	First  string   `json:"first,omitempty"` // the name it had before it was ever renamed here
	Beside []string `json:"beside"`          // files renamed with it
}

// About tells it for one file or folder.
func (s *Service) About(p string) (About, error) {
	a := About{Beside: []string{}}
	pl, err := s.find(p)
	if err != nil {
		return a, err
	}
	err = s.DB.QueryRow(`SELECT name FROM first_names WHERE root=? AND rel=?`, pl.row.Root, pl.row.Rel).Scan(&a.First)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return a, err
	}
	with, err := s.beside(pl.row)
	for _, f := range with {
		a.Beside = append(a.Beside, f.Name)
	}
	return a, err
}

// trashDir is the Delete folder of the drive that holds rel, made if needed.
func (s *Service) trashDir(root config.Root, rel string, create bool) (dirRel, abs string, err error) {
	topRel := top(root, rel)
	topAbs, err := s.folder(root, topRel)
	if err != nil {
		return "", "", err
	}
	entries, err := os.ReadDir(topAbs)
	if err != nil {
		return "", "", err
	}
	name := ""
	for _, e := range entries {
		if e.Name() == volumes.TrashDir || (name == "" && strings.EqualFold(e.Name(), volumes.TrashDir)) {
			name = e.Name()
		}
	}
	if name == "" {
		if !create {
			return "", "", fs.ErrNotExist
		}
		name = volumes.TrashDir
		if err := os.Mkdir(filepath.Join(topAbs, name), 0o777); err != nil {
			return "", "", err
		}
	}
	dirRel = joinRel(topRel, name)
	abs, err = s.folder(root, dirRel)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", "", Refusal("“Delete” at the top of this drive is not a plain folder, so nothing can be put there.")
	}
	return dirRel, abs, err
}

// toTrash moves rel to its drive's Delete folder.
func (s *Service) toTrash(root config.Root, batch int64, rel string, r *Result) error {
	if !s.online(root, rel) {
		return isOffline
	}
	// Looked at before the Delete folder is made, so nothing is left behind.
	dir, err := s.folder(root, parentOf(rel))
	if err != nil {
		return err
	}
	fi, err := os.Lstat(filepath.Join(dir, path.Base(rel)))
	if err != nil {
		return err
	}
	dirRel, abs, err := s.trashDir(root, rel, true)
	if err != nil {
		return err
	}
	name, err := freeName(abs, path.Base(rel), fi.IsDir(), nil)
	if err != nil {
		return err
	}
	o := op{batch: batch, kind: kindDelete, from: rel, to: joinRel(dirRel, name), isDir: fi.IsDir()}
	if err := s.step(root, o); err != nil {
		return err
	}
	r.did(root, o)
	return nil
}

// Delete moves each to the Delete folder at the top of its own drive.
func (s *Service) Delete(ctx context.Context, paths []string) *Result {
	ctx = context.WithoutCancel(ctx)
	r := newResult()
	batch, end := s.begin()
	for _, p := range s.places(paths, r) {
		if !s.ready(p.root, r) {
			continue
		}
		if err := s.toTrash(p.root, batch, p.row.Rel, r); err != nil {
			r.fail(p.path, err)
		}
	}
	end()
	return s.finish(ctx, r)
}

// Undo takes back everything one press of a button did, last step first.
func (s *Service) Undo(ctx context.Context, batch int64) *Result {
	ctx = context.WithoutCancel(ctx)
	r := newResult()
	next, end := s.begin()
	list, err := s.ops(`batch=? AND state='done' AND kind<>? ORDER BY id DESC`, batch, kindUndo)
	if err != nil {
		r.fail("", err)
	}
	if err == nil && len(list) == 0 {
		r.fail("", Refusal("That can no longer be undone."))
	}
	for i := range list {
		// Undoing the later steps may have moved this one's paths.
		now, err := s.ops(`id=? AND state='done'`, list[i].id)
		if err != nil || len(now) == 0 {
			continue
		}
		o := now[0]
		root, ok := s.root(o.root)
		p := client(o.root, o.to)
		switch {
		case !ok:
			r.fail(p, notThere)
			continue
		case !s.online(root, o.to):
			r.fail(p, isOffline)
			continue
		case volumes.InTrash(root, o.to) && o.kind != kindDelete:
			r.fail(p, Refusal("It is in Delete now. Put it back first."))
			continue
		case volumes.InTrash(root, o.from) && o.kind != kindRestore:
			// The folder it came from has been deleted since: back "there"
			// would be inside Delete, where nobody would find it.
			r.fail(p, Refusal("The folder it was in is in Delete. Put that one back first."))
			continue
		}
		if !s.ready(root, r) {
			continue
		}
		back := op{batch: next, kind: kindUndo, undoes: o.id, isDir: o.isDir}
		if o.kind == kindRestore { // back to Delete, under any free name
			err = s.undoRestore(root, o, back, r)
		} else if err = s.present(root, o.to); err != nil {
			// Gone, or its drive is: no folders are made for it.
		} else if err = s.mkParents(root, parentOf(o.from), r); err == nil {
			back.from, back.to = o.to, o.from
			if err = s.step(root, back); err == nil {
				r.did(root, back)
			}
		}
		if err != nil {
			r.fail(p, err)
		}
	}
	end()
	r.Batch = 0
	return s.finish(ctx, r)
}

// present checks that rel is on the disk.
func (s *Service) present(root config.Root, rel string) error {
	dir, err := s.folder(root, parentOf(rel))
	if err != nil {
		return err
	}
	_, err = os.Lstat(filepath.Join(dir, path.Base(rel)))
	return err
}

func (s *Service) undoRestore(root config.Root, o, back op, r *Result) error {
	if err := s.present(root, o.to); err != nil {
		return err
	}
	dirRel, abs, err := s.trashDir(root, o.to, true)
	if err != nil {
		return err
	}
	name, err := freeName(abs, path.Base(o.to), o.isDir, nil)
	if err != nil {
		return err
	}
	back.from, back.to = o.to, joinRel(dirRel, name)
	if err := s.step(root, back); err != nil {
		return err
	}
	r.did(root, back)
	return nil
}

// mkParents makes the folders above something put back that have gone since.
func (s *Service) mkParents(root config.Root, rel string, r *Result) error {
	if isTop(root, rel) {
		return nil
	}
	_, err := s.folder(root, rel)
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if volumes.InTrash(root, rel) {
		return Refusal("The folder it was in is in Delete too. Put that one back first.")
	}
	if err := s.mkParents(root, parentOf(rel), r); err != nil {
		return err
	}
	dir, err := s.folder(root, parentOf(rel))
	if err != nil {
		return err
	}
	if err := os.Mkdir(filepath.Join(dir, path.Base(rel)), 0o777); err != nil {
		return err
	}
	r.touch(root.Name, parentOf(rel))
	return nil
}
