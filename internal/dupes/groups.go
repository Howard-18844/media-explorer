package dupes

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/davidho/media-explorer/internal/fileops"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/media"
	"github.com/davidho/media-explorer/internal/volumes"
)

// Member is one copy.
type Member struct {
	Row   index.FileRow
	Size  int64
	Files int // in a folder
	disk  string
}

// Group is the same file, or the same work, in several places.
type Group struct {
	Key     string // of a work: its code
	Title   string
	Wasted  int64 // what one copy less of each but one would free
	Members []Member
}

// Groups lists files that are the same byte for byte, the ones wasting most
// first, and how much all of them waste.
func (s *Service) Groups(ctx context.Context) (list []Group, wasted int64, err error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT f.id, h.full, h.disk_id FROM files f JOIN `+valid+`
		WHERE h.full<>'' AND f.is_dir=0 AND h.full IN (SELECT full FROM file_hashes WHERE full<>'' GROUP BY full HAVING COUNT(*)>1)`)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	at := map[int64][2]string{}
	var ids []int64
	for rows.Next() {
		var id int64
		var full, disk string
		if err := rows.Scan(&id, &full, &disk); err != nil {
			return nil, 0, err
		}
		at[id] = [2]string{full, disk}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	files, err := s.rowsOf(ctx, ids)
	if err != nil {
		return nil, 0, err
	}
	groups := map[string]*Group{}
	var order []string
	for _, f := range files {
		k := at[f.ID]
		g := groups[k[0]]
		if g == nil {
			g = &Group{Key: k[0]}
			groups[k[0]] = g
			order = append(order, k[0])
		}
		// One file under two names (a hard link, or a folder that is part of
		// two roots) takes its space once and is no copy.
		at := s.at(f.Root, f.Rel)
		if slices.ContainsFunc(g.Members, func(m Member) bool { return (k[1] != "" && m.disk == k[1]) || s.at(m.Row.Root, m.Row.Rel) == at }) {
			continue
		}
		g.Members = append(g.Members, Member{Row: f, Size: f.Size, Files: 1, disk: k[1]})
	}
	for _, k := range order {
		g := groups[k]
		if len(g.Members) < 2 {
			continue
		}
		g.Wasted = g.Members[0].Size * int64(len(g.Members)-1)
		wasted += g.Wasted
		list = append(list, *g)
	}
	slices.SortStableFunc(list, byWaste)
	return list, wasted, nil
}

func byWaste(a, b Group) int {
	switch {
	case a.Wasted > b.Wasted:
		return -1
	case a.Wasted < b.Wasted:
		return 1
	}
	return strings.Compare(a.Members[0].Row.Rel, b.Members[0].Row.Rel)
}

func (s *Service) rowsOf(ctx context.Context, ids []int64) ([]index.FileRow, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	return s.index().Select(ctx, `f.id IN (SELECT value FROM json_each(?))`, `f.root, f.rel`, []any{jsonInts(ids)}, 0, nil)
}

func jsonInts(ids []int64) string {
	var b strings.Builder
	b.WriteByte('[')
	for i, id := range ids {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatInt(id, 10))
	}
	b.WriteByte(']')
	return b.String()
}

// Works lists works that are there more than once, by their code. The files
// inside a work's folder that carry the code too are part of it.
func (s *Service) Works(ctx context.Context) ([]Group, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT f.id, w.code, COALESCE(NULLIF(w.title_zht,''), NULLIF(w.title_zhs,''), w.title),
			iif(f.is_dir, (SELECT COALESCE(SUM(c.size),0) FROM files c WHERE c.root=f.root AND c.rel>f.rel||'/' AND c.rel<f.rel||'0' AND c.is_dir=0), f.size),
			iif(f.is_dir, (SELECT COUNT(*) FROM files c WHERE c.root=f.root AND c.rel>f.rel||'/' AND c.rel<f.rel||'0' AND c.is_dir=0), 1)
		FROM works w JOIN files f ON f.root=w.root AND f.rel=w.rel
		WHERE w.state='ok' AND w.code IN (SELECT code FROM works WHERE state='ok' AND code<>'' GROUP BY code HAVING COUNT(*)>1)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type info struct {
		code, title string
		size        int64
		files       int
	}
	at := map[int64]info{}
	var ids []int64
	for rows.Next() {
		var id int64
		var i info
		if err := rows.Scan(&id, &i.code, &i.title, &i.size, &i.files); err != nil {
			return nil, err
		}
		at[id] = i
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	files, err := s.rowsOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	// A folder before what is in it, whichever root each is seen through.
	depth := func(f index.FileRow) int { return strings.Count(s.at(f.Root, f.Rel), string(filepath.Separator)) }
	slices.SortStableFunc(files, func(a, b index.FileRow) int { return depth(a) - depth(b) })
	groups := map[string]*Group{}
	var order []string
	for _, f := range files {
		i := at[f.ID]
		g := groups[i.code]
		if g == nil {
			g = &Group{Key: i.code, Title: i.title}
			groups[i.code] = g
			order = append(order, i.code)
		}
		at := s.at(f.Root, f.Rel)
		if i.files == 0 || slices.ContainsFunc(g.Members, func(m Member) bool { return within(at, s.at(m.Row.Root, m.Row.Rel)) }) {
			continue
		}
		g.Members = append(g.Members, Member{Row: f, Size: i.size, Files: i.files})
	}
	list := []Group{}
	for _, k := range order {
		g := groups[k]
		if len(g.Members) < 2 {
			continue
		}
		var most int64
		for _, m := range g.Members {
			g.Wasted += m.Size
			most = max(most, m.Size)
		}
		g.Wasted -= most
		list = append(list, *g)
	}
	slices.SortStableFunc(list, byWaste)
	return list, nil
}

const (
	noOther = fileops.Refusal("No other copy could be confirmed on a connected drive, so this one stays.")
	noCopy  = fileops.Refusal("It has changed since it was compared. Search again first.")
)

// Delete moves copies to their drive's Delete folder. Each goes only if
// another copy that is not being deleted is there right then: on a connected
// drive, not in a Delete folder, unchanged since it was compared, and really
// another file. Works are not compared byte for byte, so one goes only if a
// copy that stays has as many files and bytes, media and all of them, or the
// user has accepted just that difference.
func (s *Service) Delete(ctx context.Context, paths []string, works bool, accepted []fileops.Smaller) (*fileops.Result, error) {
	var list []Group
	var err error
	if works {
		list, err = s.Works(ctx)
	} else {
		list, _, err = s.Groups(ctx)
	}
	if err != nil {
		return nil, err
	}
	goes := func(m Member) bool {
		at := s.at(m.Row.Root, m.Row.Rel)
		return slices.ContainsFunc(paths, func(q string) bool {
			root, rel, _ := strings.Cut(q, "/")
			return within(at, s.at(root, rel))
		})
	}
	// others are the copies of p that stay.
	others := func(p string) (mine *Member, stay []Member) {
		for _, g := range list {
			if i := slices.IndexFunc(g.Members, func(m Member) bool { return m.path() == p }); i >= 0 {
				return &g.Members[i], slices.DeleteFunc(slices.Clone(g.Members), goes)
			}
		}
		return nil, nil
	}
	beside := func(p string) []volumes.Ref {
		var refs []volumes.Ref
		_, stay := others(p)
		for _, m := range stay {
			for _, r := range s.Roots.List() {
				if r.Name == m.Row.Root {
					refs = append(refs, volumes.Ref{Root: r, Rel: m.Row.Rel})
				}
			}
		}
		return refs
	}
	return s.Files.DeleteIf(ctx, paths, beside, func(p string, r *fileops.Result) error {
		m, stay := others(p)
		if m == nil {
			return noCopy
		}
		mine, err := s.look(*m, works)
		if err != nil {
			return noCopy
		}
		var best *fileops.Smaller
		for _, o := range stay {
			other, err := s.look(o, works)
			// One inside the other is the same thing, not a copy of it.
			if err != nil || os.SameFile(mine.fi, other.fi) || mine.quick != other.quick || within(mine.at, other.at) || within(other.at, mine.at) {
				continue
			}
			media := other.files >= mine.files && other.bytes >= mine.bytes
			if !works || (media && other.all >= mine.all && other.allBytes >= mine.allBytes) {
				return nil
			}
			// The media are told where those are less, else everything.
			ask := fileops.Smaller{Path: p, Name: m.Row.Name, Files: mine.files, Bytes: mine.bytes, Keep: o.path(), KeepFiles: other.files, KeepBytes: other.bytes}
			if media {
				ask.Files, ask.Bytes, ask.KeepFiles, ask.KeepBytes = mine.all, mine.allBytes, other.all, other.allBytes
			}
			if slices.Contains(accepted, ask) {
				return nil
			}
			if best == nil || ask.KeepFiles > best.KeepFiles || (ask.KeepFiles == best.KeepFiles && ask.KeepBytes > best.KeepBytes) {
				best = &ask
			}
		}
		if best == nil {
			return noOther
		}
		r.Ask = append(r.Ask, *best)
		return fileops.ErrAsk
	}), nil
}

func (m Member) path() string { return m.Row.Root + "/" + m.Row.Rel }

type seen struct {
	at    string // where it is, links on the way followed
	fi    os.FileInfo
	quick string
	files int // media of a work
	bytes int64
	// Everything in it, pictures and texts too.
	all      int
	allBytes int64
}

// look checks a copy on the disk: there, and unless it is a work, the very
// bytes at its start, middle and end that were compared. Of a work it counts
// the media and everything.
func (s *Service) look(m Member, works bool) (seen, error) {
	for _, r := range s.Roots.List() {
		if r.Name != m.Row.Root {
			continue
		}
		if !s.online(r, m.Row.Rel) {
			break
		}
		if volumes.InTrash(r, m.Row.Rel) {
			return seen{}, errChanged
		}
		abs, err := s.Roots.Abs(r, m.Row.Rel)
		if err != nil {
			return seen{}, err
		}
		real := abs
		if e, err := filepath.EvalSymlinks(abs); err == nil {
			real = e
		}
		if works {
			out := seen{at: same(real)}
			if out.fi, err = os.Lstat(abs); err != nil {
				return out, err
			}
			err = filepath.WalkDir(abs, func(p string, d fs.DirEntry, err error) error {
				if err != nil {
					return err // not all of it can be read: no copy to rely on
				}
				if d.IsDir() && volumes.IsTrash(p) {
					return filepath.SkipDir
				}
				if d.IsDir() || !d.Type().IsRegular() || volumes.IsUpload(d.Name()) {
					return nil
				}
				fi, err := d.Info()
				if err != nil {
					return err
				}
				out.all++
				out.allBytes += fi.Size()
				if k := media.KindOf(d.Name()); k != media.KindVideo && k != media.KindAudio {
					return nil
				}
				out.files++
				out.bytes += fi.Size()
				return nil
			})
			if err == nil && out.files == 0 {
				err = errChanged // nothing in it to play
			}
			return out, err
		}
		h, fi, err := s.open(todo{root: r, rel: m.Row.Rel, size: m.Row.Size, mt: m.Row.MTime})
		if err != nil {
			return seen{}, err
		}
		defer h.Close()
		q, err := quickSum(h, m.Row.Size)
		return seen{at: same(real), fi: fi, quick: q}, err
	}
	return seen{}, errors.New("its drive is not connected")
}
