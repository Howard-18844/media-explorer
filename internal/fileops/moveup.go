package fileops

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"

	"github.com/davidho/media-explorer/internal/volumes"
)

// UpPlan says what moving something up one level would do.
type UpPlan struct {
	Path string `json:"path"`
	To   string `json:"to"` // the folder it goes to
	Name string `json:"name"`
	// NewName is set when its name is taken there and it gets a number.
	NewName string `json:"newName,omitempty"`
	// Count is how many things are in the folder, for moving those instead;
	// Renamed are the ones whose name is taken.
	Count   int       `json:"count"`
	Renamed []NewName `json:"renamed,omitempty"`
	Error   string    `json:"error,omitempty"`
}

type upItem struct{ name, as string }

// planUp works out moving p (contents: what is in it) up one level.
func (s *Service) planUp(p place, contents bool) (UpPlan, []upItem, error) {
	pl := UpPlan{Path: p.path, Name: p.row.Name}
	if !s.online(p.root, p.row.Rel) {
		return pl, nil, isOffline
	}
	parent := p.row.ParentRel
	to := parent
	if !contents {
		if isTop(p.root, parent) {
			return pl, nil, Refusal("It is at the top of its drive already.")
		}
		to = parentOf(parent)
	}
	pl.To = client(p.root.Name, to)
	dst, err := s.folder(p.root, to)
	if err != nil {
		return pl, nil, err
	}
	if !contents {
		as, err := freeName(dst, p.row.Name, p.row.IsDir, nil)
		if err != nil {
			return pl, nil, err
		}
		if volumes.InTrash(p.root, joinRel(to, as)) {
			return pl, nil, Refusal("“Delete” is where deleted files go. Rename it first.")
		}
		if as != p.row.Name {
			pl.NewName = as
		}
		return pl, []upItem{{p.row.Name, as}}, nil
	}
	if !p.row.IsDir {
		return pl, nil, Refusal("Only a folder has something in it to move.")
	}
	src, err := s.folder(p.root, p.row.Rel)
	if err != nil {
		return pl, nil, err
	}
	// The disk is asked, not the index: hidden files come along too.
	entries, err := os.ReadDir(src)
	if err != nil {
		return pl, nil, err
	}
	pl.Count = len(entries)
	taken := map[string]bool{}
	var items []upItem
	for _, e := range entries {
		as := e.Name()
		// A folder inside with the folder's own name gets it once the outer
		// one has made way.
		if as != p.row.Name {
			if as, err = freeName(dst, as, e.IsDir(), taken); err != nil {
				return pl, nil, err
			}
		}
		if volumes.InTrash(p.root, joinRel(to, as)) {
			return pl, nil, Refusal("It holds something called “Delete”, which can't be at the top of a drive. Rename that first.")
		}
		taken[lower(as)] = true
		if as != e.Name() {
			pl.Renamed = append(pl.Renamed, NewName{Path: e.Name(), Name: as})
		}
		items = append(items, upItem{e.Name(), as})
	}
	return pl, items, nil
}

// PlanUp says what MoveUp would do, without doing it.
func (s *Service) PlanUp(paths []string, contents bool) []UpPlan {
	r := newResult()
	out := []UpPlan{}
	for _, p := range s.places(paths, r) {
		pl, _, err := s.planUp(p, contents)
		if err != nil {
			pl.Error = Explain(err)
		}
		out = append(out, pl)
	}
	for _, f := range r.Failed {
		out = append(out, UpPlan{Path: f.Path, Name: f.Name, Error: f.Error})
	}
	return out
}

// MoveUp moves each one level up, beside the folder it is in; with contents,
// what is in each folder instead, and the emptied folder goes to Delete.
func (s *Service) MoveUp(ctx context.Context, paths []string, contents bool) *Result {
	ctx = context.WithoutCancel(ctx)
	r := newResult()
	batch, end := s.begin()
	for _, p := range s.places(paths, r) {
		if !s.ready(p.root, r) {
			continue
		}
		_, items, err := s.planUp(p, contents)
		if err != nil {
			r.fail(p.path, err)
			continue
		}
		if !contents {
			o := op{batch: batch, kind: kindMove, from: p.row.Rel, to: joinRel(parentOf(p.row.ParentRel), items[0].as), isDir: p.row.IsDir}
			if err := s.step(p.root, o); err != nil {
				r.fail(p.path, err)
				continue
			}
			r.did(p.root, o)
			continue
		}
		s.contentsUp(p, batch, items, r)
	}
	end()
	return s.finish(ctx, r)
}

func (s *Service) contentsUp(p place, batch int64, items []upItem, r *Result) {
	from, parent := p.row.Rel, p.row.ParentRel
	for _, it := range items {
		if it.as != p.row.Name {
			continue
		}
		dst, err := s.folder(p.root, parent)
		if err != nil {
			r.fail(p.path, err)
			return
		}
		aside, err := freeName(dst, p.row.Name, true, map[string]bool{lower(p.row.Name): true})
		if err != nil {
			r.fail(p.path, err)
			return
		}
		o := op{batch: batch, kind: kindMove, from: from, to: joinRel(parent, aside), isDir: true}
		if err := s.step(p.root, o); err != nil {
			r.fail(p.path, err)
			return
		}
		r.did(p.root, o)
		from = o.to
	}
	left := 0
	for _, it := range items {
		o := op{batch: batch, kind: kindMove, from: joinRel(from, it.name), to: joinRel(parent, it.as)}
		if fi, err := os.Lstat(filepath.Join(p.root.Path, filepath.FromSlash(o.from))); err == nil {
			o.isDir = fi.IsDir()
		}
		if err := s.step(p.root, o); err != nil {
			r.fail(client(p.root.Name, o.from), err)
			left++
			continue
		}
		r.did(p.root, o)
	}
	if left > 0 {
		r.Note = "“" + path.Base(from) + "” stays, because not everything could be moved out of it."
		return
	}
	// Only the empty folder is left. It goes to Delete rather than away, so
	// what was noted about it can come back.
	if err := s.toTrash(p.root, batch, from, r); err != nil && !errors.Is(err, os.ErrNotExist) {
		r.fail(client(p.root.Name, from), err)
	}
}
