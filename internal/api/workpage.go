package api

import (
	"context"
	"net/http"
	"sort"
	"strings"

	"github.com/davidho/media-explorer/internal/covers"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/media"
	"github.com/davidho/media-explorer/internal/metadata"
	"github.com/davidho/media-explorer/internal/works"
)

func (s *server) registerWorkPage(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/work", s.getWork)
	mux.HandleFunc("GET /api/work/similar", s.similarWorks)
}

const (
	treeMax     = 2000 // folders and tracks a tree may have; a larger one opens folder by folder
	similarMax  = 12
	copiesShown = 5 // of one edition
)

// workExtras is what the page of a work has besides what every folder's has.
type workExtras struct {
	// Tree is every folder and track inside, in the order they are shown and
	// played: of each folder its own tracks first, then its subfolders.
	// Absent without subfolders, or when there is too much.
	Tree     []Entry       `json:"tree,omitempty"`
	Editions []workEdition `json:"editions,omitempty"`
}

// workEdition is one language edition; Copies says where it is here.
type workEdition struct {
	Code    string  `json:"code"`
	Lang    string  `json:"lang,omitempty"`
	Label   string  `json:"label,omitempty"` // the language as DLsite writes it
	Current bool    `json:"current,omitempty"`
	Copies  []Entry `json:"copies,omitempty"`
}

// workPage finds the work a folder is, or is part of, with its tree of
// tracks and its editions.
func (s *server) workPage(uid int64, row index.FileRow, tracks, folders []index.FileRow) (*WorkInfo, workExtras, error) {
	var x workExtras
	w, _, err := s.workNear(row.Root, row.Rel)
	if err != nil || w == nil {
		return nil, x, err
	}
	if len(folders) > 0 {
		if x.Tree, err = s.trackTree(uid, row, tracks); err != nil {
			return nil, x, err
		}
		if err = s.unblockInside(uid, row.Root, row.Rel, x.Tree); err != nil {
			return nil, x, err
		}
	}
	list, err := works.Editions(s.Store.DB, w.Code)
	if err != nil {
		return nil, x, err
	}
	var keys []works.Key
	for i := range list {
		list[i].Copies = list[i].Copies[:min(copiesShown, len(list[i].Copies))]
		keys = append(keys, list[i].Copies...)
	}
	entries, err := s.entriesOf(uid, keys)
	if err != nil {
		return nil, x, err
	}
	for _, e := range list {
		o := workEdition{Code: e.Code, Lang: e.Lang, Label: e.Label, Current: e.Code == w.Code}
		for _, k := range e.Copies {
			if c, ok := entries[k]; ok {
				o.Copies = append(o.Copies, c)
			}
		}
		x.Editions = append(x.Editions, o)
	}
	return w, x, nil
}

// entriesOf loads the entries of some files or folders; the ones no longer
// there are missing. Location is the folder each is in.
func (s *server) entriesOf(uid int64, keys []works.Key) (map[works.Key]Entry, error) {
	var rows []index.FileRow
	for _, k := range keys {
		if f, err := s.Store.Lookup(k.Root, k.Rel); err == nil {
			rows = append(rows, f)
		}
	}
	if len(rows) == 0 {
		return nil, nil
	}
	entries, err := buildEntries(s.Deps, uid, rows, sortSpec{Key: "name"})
	if err != nil {
		return nil, err
	}
	out := make(map[works.Key]Entry, len(rows))
	for i, f := range rows { // sorted along with the entries
		entries[i].Location = join(f.Root, f.ParentRel)
		out[works.Key{Root: f.Root, Rel: f.Rel}] = entries[i]
	}
	return out, nil
}

// trackTree lists everything to play below a folder. direct are the folder's
// own tracks, already chosen.
func (s *server) trackTree(uid int64, row index.FileRow, direct []index.FileRow) ([]Entry, error) {
	below, err := s.Store.Select(context.Background(), `f.root=? AND f.rel > ? AND f.rel < ? AND f.parent_rel<>?
			AND (f.is_dir=1 OR f.kind IN ('audio','video'))`, "", []any{row.Root, row.Rel + "/", row.Rel + "0", row.Rel}, treeMax+1, nil)
	if err != nil || len(below) > treeMax {
		return nil, err
	}
	if below, err = covers.NotArt(s.Store.DB, below); err != nil {
		return nil, err
	}
	top, err := s.Store.Children(row.Root, row.Rel)
	if err != nil {
		return nil, err
	}
	dirs := map[string]index.FileRow{}
	var rows []index.FileRow
	for _, f := range append(below, top...) {
		if f.IsDir {
			dirs[f.Rel] = f
		}
	}
	// A folder is listed once something to play in it is.
	listed := map[string]bool{}
	add := func(f index.FileRow) {
		rows = append(rows, f)
		for p := f.ParentRel; p != row.Rel && !listed[p]; p = parentRel(p) {
			d, ok := dirs[p]
			if !ok {
				break
			}
			listed[p] = true
			rows = append(rows, d)
		}
	}
	for _, f := range direct {
		add(f)
	}
	for _, f := range below {
		if isPlayable(f) && !media.IsCover(f.Name) && !strings.Contains(f.Rel[len(row.Rel):], "/.") {
			add(f)
		}
	}
	if len(listed) == 0 || len(rows) > treeMax {
		return nil, nil
	}
	entries, err := buildEntries(s.Deps, uid, rows, sortSpec{Key: "name"})
	if err != nil {
		return nil, err
	}
	base := len(row.Root) + 1 + len(row.Rel) + 1
	parts := make(map[int64][]string, len(entries))
	for _, e := range entries {
		parts[e.ID] = strings.Split(e.Path[base:], "/")
	}
	sort.SliceStable(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		return treeLess(parts[a.ID], parts[b.ID], a.Kind == string(media.KindDir), b.Kind == string(media.KindDir))
	})
	return entries, nil
}

func parentRel(rel string) string { return rel[:max(0, strings.LastIndexByte(rel, '/'))] }

// treeLess orders two paths of a tree: a folder, its files, then its
// subfolders with what is in them, each by name.
func treeLess(a, b []string, aDir, bDir bool) bool {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] == b[i] {
			continue
		}
		aFile, bFile := i == len(a)-1 && !aDir, i == len(b)-1 && !bDir
		if aFile != bFile {
			return aFile
		}
		return media.NaturalLess(a[i], b[i])
	}
	return len(a) < len(b)
}

// getWork answers with every detail of one file or folder, for a page that
// has it from a long listing (Brief).
func (s *server) getWork(w http.ResponseWriter, r *http.Request) {
	root, row, code, msg := s.resolveEntry(r.URL.Query().Get("path"))
	if code != 0 {
		writeErr(w, code, msg)
		return
	}
	found, err := s.works([][2]string{{root.Name, row.Rel}}, true)
	if err == nil {
		err = s.rankTags(found, userID(r))
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"work": found[pathKey(root.Name, row.Rel)]})
}

// similarWorks lists works of the library like the one a path is part of,
// best first, with the names they share.
func (s *server) similarWorks(w http.ResponseWriter, r *http.Request) {
	root, row, code, msg := s.resolveEntry(r.URL.Query().Get("path"))
	if code != 0 {
		writeErr(w, code, msg)
		return
	}
	out := struct {
		Entries []Entry                    `json:"entries"`
		Why     map[string][]metadata.Term `json:"why"` // by the entry's path, most telling first
	}{[]Entry{}, map[string][]metadata.Term{}}
	self, key, err := s.workNear(root.Name, row.Rel)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	if self == nil {
		writeJSON(w, http.StatusOK, out)
		return
	}
	block, err := s.blocked(userID(r))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	list, err := works.Similar(s.Store.DB, key, similarMax, func(k works.Key) bool { return block.has(k.Root, k.Rel) }, func(k works.Key) bool {
		_, off := s.offlineVolume(k.Root, k.Rel)
		return !off
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	keys := make([]works.Key, len(list))
	for i, m := range list {
		keys[i] = m.Key
	}
	entries, err := s.entriesOf(userID(r), keys)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	for _, m := range list {
		e, ok := entries[m.Key]
		if !ok {
			continue
		}
		out.Entries = append(out.Entries, e)
		for _, t := range m.Why {
			t.Name, t.Alt = shownTerm(t.Kind, t.Name, t.Alt)
			out.Why[e.Path] = append(out.Why[e.Path], t)
		}
	}
	writeJSON(w, http.StatusOK, out)
}
