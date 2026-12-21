package dupes

import (
	"context"
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/davidho/media-explorer/internal/fileops"
	"github.com/davidho/media-explorer/internal/index"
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
		if k[1] != "" && slices.ContainsFunc(g.Members, func(m Member) bool { return m.disk == k[1] }) {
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
	// A folder before what is in it.
	slices.SortStableFunc(files, func(a, b index.FileRow) int { return strings.Count(a.Rel, "/") - strings.Count(b.Rel, "/") })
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
		if i.files == 0 || slices.ContainsFunc(g.Members, func(m Member) bool {
			return m.Row.Root == f.Root && strings.HasPrefix(f.Rel, m.Row.Rel+"/")
		}) {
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
// another copy that is not being deleted is on a connected drive right now,
// unchanged since it was compared, and really another file.
func (s *Service) Delete(ctx context.Context, paths []string, works bool) (*fileops.Result, error) {
	s.del.Lock()
	defer s.del.Unlock()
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
	going := map[string]bool{}
	for _, p := range paths {
		going[p] = true
	}
	goes := func(m Member) bool {
		p := m.Row.Root + "/" + m.Row.Rel
		for q := range going {
			if p == q || strings.HasPrefix(p, q+"/") {
				return true
			}
		}
		return false
	}
	var ok []string
	failed := []fileops.Failure{}
	for _, p := range slices.Compact(slices.Sorted(slices.Values(paths))) {
		why := error(noCopy)
		for _, g := range list {
			i := slices.IndexFunc(g.Members, func(m Member) bool { return m.Row.Root+"/"+m.Row.Rel == p })
			if i < 0 {
				continue
			}
			mine, err := s.look(g.Members[i], works)
			if err != nil {
				break
			}
			why = noOther
			for _, m := range g.Members {
				if goes(m) {
					continue
				}
				if other, err := s.look(m, works); err == nil && !os.SameFile(mine.fi, other.fi) && mine.quick == other.quick {
					why = nil
					break
				}
			}
			break
		}
		if why != nil {
			failed = append(failed, fileops.Failure{Path: p, Name: p[strings.LastIndexByte(p, '/')+1:], Error: why.Error()})
			continue
		}
		ok = append(ok, p)
	}
	r := s.Files.Delete(ctx, ok)
	r.Failed = append(r.Failed, failed...)
	return r, nil
}

type seen struct {
	fi    os.FileInfo
	quick string
}

// look checks a copy on the disk: there, and unless it is a work's folder,
// the very bytes at its start, middle and end that were compared.
func (s *Service) look(m Member, works bool) (seen, error) {
	for _, r := range s.Roots.List() {
		if r.Name != m.Row.Root {
			continue
		}
		if !s.online(r, m.Row.Rel) {
			break
		}
		if works {
			abs, err := s.Roots.Abs(r, m.Row.Rel)
			if err != nil {
				return seen{}, err
			}
			fi, err := os.Lstat(abs)
			if err == nil && fi.IsDir() {
				var in []os.DirEntry
				if in, err = os.ReadDir(abs); err == nil && len(in) == 0 {
					err = errChanged
				}
			}
			return seen{fi: fi}, err
		}
		h, fi, err := s.open(todo{root: r, rel: m.Row.Rel, size: m.Row.Size, mt: m.Row.MTime})
		if err != nil {
			return seen{}, err
		}
		defer h.Close()
		q, err := quickSum(h, m.Row.Size)
		return seen{fi, q}, err
	}
	return seen{}, errors.New("its drive is not connected")
}
