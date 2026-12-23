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
	"time"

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

func (p place) ref() volumes.Ref { return volumes.Ref{Root: p.root, Rel: p.row.Rel} }

// reserved reports whether rel would be at the top of a drive under a name
// that is kept for the app's Delete folder.
func reserved(root config.Root, rel string) bool {
	return isTop(root, parentOf(rel)) && volumes.TrashName(path.Base(rel))
}

// again is p as it is once its drive is locked: somebody may have renamed it
// or put something else there while it waited its turn.
func (s *Service) again(p place) (place, error) {
	now, err := s.find(p.path)
	if err == nil && now.row.ID != p.row.ID {
		return p, notThere
	}
	if err != nil {
		return p, err
	}
	return now, nil
}

// turn runs f for p with its drive locked, once nothing is left open there.
func (s *Service) turn(ctx context.Context, p place, r *Result, f func(p place) error) {
	defer tick(ctx)
	if s.isStopping() {
		r.fail(p.path, stopping)
		return
	}
	unlock, err := s.hold(p.ref())
	if err != nil {
		r.fail(p.path, err)
		return
	}
	defer unlock()
	p, err = s.again(p)
	if err == nil {
		err = s.ready(p.root, p.row.Rel)
	}
	if err == nil {
		err = f(p)
	}
	if err != nil {
		r.fail(p.path, err)
	}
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

// ready finishes what was cut off on the drive of rel before anything new is
// done there. The caller holds its lock.
func (s *Service) ready(root config.Root, rel string) error {
	if s.recover(root, top(root, rel)) != nil {
		return Refusal("An earlier change on this drive could not be finished yet. Try again.")
	}
	return nil
}

// NewName is a file or folder and the name it is to have.
type NewName struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

// Rename gives each its new name. With beside, subtitles and lyrics named like
// a file are renamed with it.
func (s *Service) Rename(ctx context.Context, items []NewName, beside bool) *Result {
	r := newResult()
	batch := s.number()
	// What is deepest first, so no path changes before its turn.
	items = slices.Clone(items)
	slices.SortStableFunc(items, func(a, b NewName) int { return strings.Count(b.Path, "/") - strings.Count(a.Path, "/") })
	type job struct {
		place
		name string
	}
	var jobs []job
	for _, it := range items {
		p, err := s.find(it.Path)
		if err == nil {
			err = checkName(it.Name, p.row.Name, p.row.IsDir)
		}
		if err == nil && it.Name != p.row.Name && reserved(p.root, joinRel(p.row.ParentRel, it.Name)) {
			err = Refusal("“Delete” is where deleted files go. Pick another name.")
		}
		if err != nil {
			r.fail(it.Path, err)
			tick(ctx)
			continue
		}
		jobs = append(jobs, job{p, it.Name})
	}
	for _, j := range jobs {
		s.turn(ctx, j.place, r, func(p place) error { return s.rename(p, j.name, batch, beside, r) })
	}
	return s.finish(r)
}

func (s *Service) rename(p place, name string, batch int64, beside bool, r *Result) error {
	if name == p.row.Name {
		return nil
	}
	var with []index.FileRow
	if beside {
		var err error
		if with, err = s.beside(p.row); err != nil {
			return err
		}
	}
	o := op{batch: batch, kind: kindRename, from: p.row.Rel, to: joinRel(p.row.ParentRel, name), isDir: p.row.IsDir}
	if err := s.step(p.root, o); err != nil {
		return err
	}
	r.did(p.root, o)
	was, _ := splitName(p.row.Name, false)
	now, _ := splitName(name, false)
	for _, f := range with {
		o := op{batch: batch, kind: kindRename, from: f.Rel, to: joinRel(f.ParentRel, now+strings.TrimPrefix(f.Name, was))}
		if err := s.step(p.root, o); err != nil {
			r.fail(client(f.Root, f.Rel), err)
			continue
		}
		r.did(p.root, o)
	}
	return nil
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

// trashDirs are the names of the app's own Delete folders in the open top
// folder of a drive, the one to use first.
func trashDirs(d *dir, entries []fs.DirEntry) (names []string) {
	for _, want := range []string{volumes.TrashDir, volumes.TrashAlt} {
		for _, exact := range []bool{true, false} {
			for _, e := range entries {
				if strings.EqualFold(e.Name(), want) && (e.Name() == want) == exact && marked(d, e.Name()) {
					names = append(names, e.Name())
				}
			}
		}
	}
	return names
}

func marked(d *dir, name string) bool {
	in, err := enter(d.Root, name)
	if err != nil {
		return false
	}
	defer in.Close()
	fi, err := in.Lstat(volumes.TrashMark)
	return err == nil && fi.Mode().IsRegular()
}

// mark makes an empty folder the app's Delete folder. yours: the user had made
// it, which is noted in the mark; such a folder is never removed.
func mark(d *dir, name string, yours bool) error {
	in, err := enter(d.Root, name)
	if err != nil {
		return err
	}
	defer in.Close()
	f, err := in.OpenFile(volumes.TrashMark, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		return err
	}
	text := "Media Explorer keeps deleted files in this folder until they are removed for good.\nWithout this file the folder is treated like any other.\n"
	if yours {
		text += "This folder was yours, and empty, before the app began to use it.\n"
	}
	_, err = f.WriteString(text)
	if err = errors.Join(err, f.Close()); err != nil {
		_ = in.Remove(volumes.TrashMark) // half a mark says nothing
	}
	return err
}

// trashDir opens the app's Delete folder of the drive that holds rel. With
// create it is made if needed. A folder of that name with something in it that
// the app did not make is the user's own, and left alone.
func (s *Service) trashDir(root config.Root, rel string, create bool) (dirRel string, d *dir, err error) {
	topRel := top(root, rel)
	t, err := s.open(root, topRel)
	if err != nil {
		return "", nil, err
	}
	defer t.Close()
	entries, err := entriesOf(t.Root)
	if err != nil {
		return "", nil, err
	}
	use := func(name string) (string, *dir, error) {
		dirRel := joinRel(topRel, name)
		d, err := s.open(root, dirRel)
		return dirRel, d, err
	}
	if own := trashDirs(t, entries); len(own) > 0 {
		return use(own[0])
	}
	if !create {
		return "", nil, fs.ErrNotExist
	}
	for _, name := range []string{volumes.TrashDir, volumes.TrashAlt} {
		var there []string
		for _, e := range entries {
			if strings.EqualFold(e.Name(), name) {
				there = append(there, e.Name())
			}
		}
		switch len(there) {
		case 0:
			if err := t.Mkdir(name, 0o777); err != nil {
				return "", nil, err
			}
			if err := mark(t, name, false); err != nil {
				_ = t.Remove(name) // made just now
				return "", nil, err
			}
		case 1:
			name = there[0]
			at := joinRel(topRel, name)
			if rel == at || below(rel, at) || !empty(t, name) {
				continue
			}
			if err := mark(t, name, true); err != nil {
				return "", nil, err
			}
		default:
			continue
		}
		s.unwatch(filepath.Join(t.abs, name))
		return use(name)
	}
	return "", nil, Refusal("This drive has folders of your own called “Delete” and “Delete (Media Explorer)”, so there is no place for deleted files. Rename one of them.")
}

func empty(d *dir, name string) bool {
	in, err := enter(d.Root, name)
	if err != nil {
		return false
	}
	defer in.Close()
	list, err := entriesOf(in)
	return err == nil && len(list) == 0
}

// toTrash moves rel to its drive's Delete folder.
func (s *Service) toTrash(root config.Root, batch int64, rel string, r *Result) error {
	if !s.online(root, rel) {
		return isOffline
	}
	// Looked at before the Delete folder is made, so nothing is left behind.
	isDir, err := s.present(root, rel)
	if err != nil {
		return err
	}
	return s.intoTrash(root, op{batch: batch, kind: kindDelete, from: rel, isDir: isDir}, r)
}

func (s *Service) intoTrash(root config.Root, o op, r *Result) error {
	dirRel, d, err := s.trashDir(root, o.from, true)
	if err != nil {
		return err
	}
	name, err := freeName(d, path.Base(o.from), o.isDir, nil)
	d.Close()
	if err != nil {
		return err
	}
	o.to = joinRel(dirRel, name)
	if err := s.step(root, o); err != nil {
		return err
	}
	r.did(root, o)
	return nil
}

// Delete moves each to the Delete folder at the top of its own drive.
func (s *Service) Delete(ctx context.Context, paths []string) *Result {
	return s.DeleteIf(ctx, paths, nil, nil)
}

// DeleteIf deletes each of paths for which check finds nothing against it.
// check is called right before, with the drives of the path and of what beside
// names locked, so nothing this app does can change the answer.
func (s *Service) DeleteIf(ctx context.Context, paths []string, beside func(p string) []volumes.Ref, check func(p string, r *Result) error) *Result {
	r := newResult()
	batch := s.number()
	for _, p := range s.places(paths, r) {
		if check == nil {
			s.turn(ctx, p, r, func(p place) error { return s.toTrash(p.root, batch, p.row.Rel, r) })
			continue
		}
		func() {
			defer tick(ctx)
			if s.isStopping() {
				r.fail(p.path, stopping)
				return
			}
			if err := s.deleteChecked(p, batch, beside(p.path), check, r); err != nil && !errors.Is(err, ErrAsk) {
				r.fail(p.path, err)
			}
		}()
	}
	return s.finish(r)
}

// deleteChecked deletes p if check, which may look at the drives of others,
// finds nothing against it.
func (s *Service) deleteChecked(p place, batch int64, others []volumes.Ref, check func(p string, r *Result) error, r *Result) error {
	wait := s.wait
	if wait == 0 {
		wait = otherWait
	}
	if !s.Recovered(p.root.Name) {
		return notRecovered
	}
	for _, o := range others {
		if !s.Recovered(o.Root.Name) {
			return otherSilent
		}
	}
	unlock, unlockOthers, ok := s.locks.LockBeside(s.Roots.List(), wait, p.ref(), others...)
	if !ok {
		return otherSilent
	}
	defer unlock()
	p, err := s.again(p)
	if err == nil {
		err = s.ready(p.root, p.row.Rel)
	}
	if err != nil {
		unlockOthers()
		return err
	}
	// The look at the other drives may never come back. It has a result of its
	// own, so what it says late goes nowhere, and their locks are its to let
	// go of.
	asked := newResult()
	done := make(chan error, 1)
	go func() { done <- check(p.path, asked) }()
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case err = <-done:
	case <-t.C:
		go func() { <-done; unlockOthers() }()
		return otherSilent
	}
	defer unlockOthers()
	r.Ask = append(r.Ask, asked.Ask...)
	if err != nil {
		return err
	}
	return s.toTrash(p.root, batch, p.row.Rel, r)
}

// ErrAsk is what check answers when it has put a question in the result.
var ErrAsk = errors.New("the user has to be asked")

// Undo takes back everything one press of a button did, last step first.
func (s *Service) Undo(ctx context.Context, batch int64) *Result {
	r := newResult()
	next := s.number()
	list, err := s.ops(`batch=? AND state='done' AND kind<>? ORDER BY id DESC`, batch, kindUndo)
	if err != nil {
		r.fail("", err)
	}
	if err == nil && len(list) == 0 {
		r.fail("", Refusal("That can no longer be undone."))
	}
	for i := range list {
		s.undo(ctx, list[i], next, r)
	}
	s.finish(r)
	r.Batch = 0
	return r
}

func (s *Service) undo(ctx context.Context, o op, next int64, r *Result) {
	defer tick(ctx)
	root, ok := s.root(o.root)
	if !ok {
		r.fail(client(o.root, o.to), notThere)
		return
	}
	if s.isStopping() {
		r.fail(client(o.root, o.to), stopping)
		return
	}
	unlock, err := s.hold(volumes.Ref{Root: root, Rel: o.to})
	if err != nil {
		r.fail(client(o.root, o.to), err)
		return
	}
	defer unlock()
	// Undoing the later steps may have moved this one's paths.
	now, err := s.ops(`id=? AND state='done'`, o.id)
	if err != nil || len(now) == 0 {
		return
	}
	o = now[0]
	if err := s.undoOne(root, o, next, r); err != nil {
		r.fail(client(o.root, o.to), err)
	}
}

func (s *Service) undoOne(root config.Root, o op, next int64, r *Result) error {
	switch {
	case !s.online(root, o.to):
		return isOffline
	case volumes.InTrash(root, o.to) && o.kind != kindDelete:
		return Refusal("It is in Delete now. Put it back first.")
	case volumes.InTrash(root, o.from) && o.kind != kindRestore:
		// The folder it came from has been deleted since: back "there" would
		// be inside Delete, where nobody would find it.
		return Refusal("The folder it was in is in Delete. Put that one back first.")
	}
	if err := s.ready(root, o.to); err != nil {
		return err
	}
	// Gone, or its drive is: no folders are made for it.
	if _, err := s.present(root, o.to); err != nil {
		return err
	}
	back := op{batch: next, kind: kindUndo, undoes: o.id, isDir: o.isDir, from: o.to, to: o.from}
	if o.kind == kindRestore { // back to Delete, under any free name
		return s.intoTrash(root, back, r)
	}
	if err := s.mkParents(root, parentOf(o.from), r); err != nil {
		return err
	}
	if err := s.step(root, back); err != nil {
		return err
	}
	r.did(root, back)
	return nil
}

// present checks that rel is on the disk.
func (s *Service) present(root config.Root, rel string) (isDir bool, err error) {
	d, err := s.open(root, parentOf(rel))
	if err != nil {
		return false, err
	}
	defer d.Close()
	fi, err := d.Lstat(path.Base(rel))
	if err != nil {
		return false, err
	}
	return fi.IsDir(), nil
}

// mkParents makes the folders above something put back that have gone since.
func (s *Service) mkParents(root config.Root, rel string, r *Result) error {
	if isTop(root, rel) {
		return nil
	}
	d, err := s.open(root, rel)
	if err == nil {
		return d.Close()
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if volumes.InTrash(root, rel) {
		return Refusal("The folder it was in is in Delete too. Put that one back first.")
	}
	if err := s.mkParents(root, parentOf(rel), r); err != nil {
		return err
	}
	if d, err = s.open(root, parentOf(rel)); err != nil {
		return err
	}
	defer d.Close()
	if err := d.Mkdir(path.Base(rel), 0o777); err != nil {
		return err
	}
	r.touch(root.Name, parentOf(rel))
	return nil
}
