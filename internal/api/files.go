package api

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/davidho/media-explorer/internal/dupes"
	"github.com/davidho/media-explorer/internal/fileops"
	"github.com/davidho/media-explorer/internal/index"
)

// ---- renaming, moving, deleting, duplicates ----

// registerFiles adds the routes. Changing files, and seeing what was changed,
// is for admins; the list of all files below a folder is for everyone.
func (s *server) registerFiles(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/files/below", s.filesBelow)
	admin := func(pattern string, h http.HandlerFunc) {
		mux.Handle(pattern, s.Auth.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if s.Files == nil || s.Dupes == nil {
				writeErr(w, http.StatusConflict, "changing files is turned off on this server")
				return
			}
			h(w, r)
		})))
	}
	admin("GET /api/files/task", s.filesTask)
	admin("POST /api/files/purge/plan", s.filesPurgePlan)
	admin("GET /api/files/about", s.fileAbout)
	admin("POST /api/files/rename", s.filesRename)
	admin("POST /api/files/names", s.filesNames)
	admin("POST /api/files/up/plan", s.filesUp)
	admin("POST /api/files/up", s.filesUp)
	admin("POST /api/files/delete", s.filesDelete)
	admin("POST /api/files/undo", s.filesUndo)
	admin("GET /api/files/changes", s.filesChanges)
	admin("GET /api/files/deleted", s.filesDeleted)
	admin("POST /api/files/restore", s.filesRestore)
	admin("POST /api/files/purge", s.filesPurge)
	admin("GET /api/dupes", s.dupesStatus)
	admin("POST /api/dupes/start", s.dupesStart)
	admin("POST /api/dupes/stop", s.dupesStop)
	admin("GET /api/dupes/groups", s.dupesGroups)
	admin("POST /api/dupes/delete", s.dupesDelete)
	s.registerUpload(admin)
}

// maxBelow is how many files one list holds; a variable so tests can shrink it.
var maxBelow = 100_000

// filesBelow lists every file below a folder, whatever folder it is in.
func (s *server) filesBelow(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	root, rel, code, msg := s.resolveDir(p)
	if code != 0 {
		writeErr(w, code, msg)
		return
	}
	if vol, off := s.offlineVolume(root.Name, rel); off {
		writeOffline(w, vol)
		return
	}
	where, args := `f.root=? AND f.is_dir=0`, []any{root.Name}
	if rel != "" {
		where, args = where+` AND f.rel>=? AND f.rel<?`, append(args, rel+"/", rel+"0")
	}
	// One more than is shown tells whether there are more.
	rows, err := s.Store.Select(r.Context(), where, "f.name, f.rel", args, maxBelow+1, nil)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	truncated := len(rows) > maxBelow
	rows = rows[:min(len(rows), maxBelow)]
	entries, err := buildEntries(s.Deps, userID(r), rows, sortSpec{Key: "name"})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	for i, f := range rows { // which folder, seen from here ("": this one)
		if rel == "" {
			entries[i].Location = f.ParentRel
		} else {
			entries[i].Location = strings.TrimPrefix(strings.TrimPrefix(f.ParentRel, rel), "/")
		}
	}
	list := lsResponse{Path: p, Entries: entries, Truncated: truncated}
	// A whole drive is megabytes of much the same text.
	if len(entries) < 500 || !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		writeJSON(w, http.StatusOK, list)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Encoding", "gzip")
	w.Header().Set("Vary", "Accept-Encoding")
	z, _ := gzip.NewWriterLevel(w, gzip.BestSpeed)
	defer z.Close()
	_ = json.NewEncoder(z).Encode(list)
}

const maxChange = 5000 // files or folders in one request

// canChange answers for a request about paths that can't go ahead: none, too
// many, or one on a drive that is not connected.
func (s *server) canChange(w http.ResponseWriter, paths []string) bool {
	if len(paths) == 0 || len(paths) > maxChange {
		writeErr(w, http.StatusBadRequest, "name 1 to "+strconv.Itoa(maxChange)+" files or folders")
		return false
	}
	for _, p := range paths {
		root, rel, err := s.Roots.Split(p)
		if err != nil {
			continue // answered for each by itself
		}
		if vol, off := s.offlineVolume(root.Name, rel); off {
			writeOffline(w, vol)
			return false
		}
	}
	return true
}

// taskReply is work that takes longer than an answer should.
type taskReply struct {
	Task   int64           `json:"task"`
	Count  int             `json:"count"`
	Total  int             `json:"total"`
	Result *fileops.Result `json:"result,omitempty"`
}

// change does the work f and answers with its result, or, when it takes
// longer than a moment, with a task to ask about.
func (s *server) change(w http.ResponseWriter, r *http.Request, total int, f func(ctx context.Context) *fileops.Result) {
	t := s.Files.Start(r.Context(), total, s.logResult(r, f))
	if res := t.Wait(r.Context(), taskPatience); res != nil {
		writeJSON(w, http.StatusOK, res)
		return
	}
	writeJSON(w, http.StatusAccepted, taskReply{Task: t.ID, Count: t.Count(), Total: t.Total})
}

var taskPatience = 1500 * time.Millisecond

func (s *server) filesTask(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	t := s.Files.Task(id)
	if t == nil {
		writeErr(w, http.StatusNotFound, "that work is not known any more")
		return
	}
	res := t.Wait(r.Context(), 700*time.Millisecond) // saves asking all the time
	writeJSON(w, http.StatusOK, taskReply{Task: t.ID, Count: t.Count(), Total: t.Total, Result: res})
}

func (s *server) fileAbout(w http.ResponseWriter, r *http.Request) {
	a, err := s.Files.About(r.URL.Query().Get("path"))
	if err != nil {
		writeErr(w, http.StatusNotFound, fileops.Explain(err))
		return
	}
	writeJSON(w, http.StatusOK, a)
}

func (s *server) filesRename(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Items  []fileops.NewName `json:"items"`
		Beside bool              `json:"beside"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	paths := make([]string, len(in.Items))
	for i, it := range in.Items {
		paths[i] = it.Path
	}
	if s.canChange(w, paths) {
		s.change(w, r, len(in.Items), func(ctx context.Context) *fileops.Result { return s.Files.Rename(ctx, in.Items, in.Beside) })
	}
}

// filesNames shows the names a template gives, without renaming.
func (s *server) filesNames(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Paths    []string `json:"paths"`
		Template string   `json:"template"`
	}
	if !decodeBody(w, r, &in, true) || !s.canChange(w, in.Paths) {
		return
	}
	list, err := s.Files.FromTemplate(in.Paths, in.Template)
	if err != nil {
		writeErr(w, http.StatusBadRequest, fileops.Explain(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

// filesUp moves things one level up; /plan says what that would do.
func (s *server) filesUp(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Paths    []string `json:"paths"`
		Contents bool     `json:"contents"`
	}
	if !decodeBody(w, r, &in, true) || !s.canChange(w, in.Paths) {
		return
	}
	if strings.HasSuffix(r.URL.Path, "/plan") {
		writeJSON(w, http.StatusOK, map[string]any{"items": s.Files.PlanUp(in.Paths, in.Contents)})
		return
	}
	s.change(w, r, len(in.Paths), func(ctx context.Context) *fileops.Result { return s.Files.MoveUp(ctx, in.Paths, in.Contents) })
}

func (s *server) filesDelete(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Paths []string `json:"paths"`
	}
	if decodeBody(w, r, &in, true) && s.canChange(w, in.Paths) {
		s.change(w, r, len(in.Paths), func(ctx context.Context) *fileops.Result { return s.Files.Delete(ctx, in.Paths) })
	}
}

func (s *server) filesUndo(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Batch int64 `json:"batch"`
	}
	if decodeBody(w, r, &in, true) {
		s.change(w, r, 0, func(ctx context.Context) *fileops.Result { return s.Files.Undo(ctx, in.Batch) })
	}
}

func (s *server) filesChanges(w http.ResponseWriter, r *http.Request) {
	list, err := s.Files.Changes(50)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"changes": list})
}

func (s *server) filesDeleted(w http.ResponseWriter, r *http.Request) {
	list, err := s.Files.Trash()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, fileops.Explain(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (s *server) filesRestore(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	if len(in.IDs) == 0 {
		writeErr(w, http.StatusBadRequest, "name what to put back")
		return
	}
	s.change(w, r, len(in.IDs), func(ctx context.Context) *fileops.Result { return s.Files.Restore(ctx, in.IDs) })
}

// filesPurge removes things in Delete for good. The page names each of them,
// so nothing goes that the user did not see.
func (s *server) filesPurge(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Items   []fileops.Doomed `json:"items"`
		ForGood bool             `json:"forGood"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	if !in.ForGood {
		writeErr(w, http.StatusBadRequest, "forGood must be true: this can't be undone")
		return
	}
	if s.canChange(w, doomedPaths(in.Items)) {
		s.change(w, r, len(in.Items), func(ctx context.Context) *fileops.Result { return s.Files.Purge(ctx, in.Items) })
	}
}

func doomedPaths(items []fileops.Doomed) []string {
	paths := make([]string, len(items))
	for i, d := range items {
		paths[i] = d.Path
	}
	return paths
}

// filesPurgePlan counts everything that would go for good, for the question
// asked first. What it answers is what filesPurge wants to be sent.
func (s *server) filesPurgePlan(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Items []fileops.Doomed `json:"items"`
	}
	if decodeBody(w, r, &in, true) && s.canChange(w, doomedPaths(in.Items)) {
		writeJSON(w, http.StatusOK, map[string]any{"items": s.Files.PlanPurge(in.Items)})
	}
}

func (s *server) dupesStatus(w http.ResponseWriter, r *http.Request) {
	st, err := s.Dupes.Status()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *server) dupesStart(w http.ResponseWriter, r *http.Request) {
	var in struct {
		MinSize int64 `json:"minSize"`
		Now     bool  `json:"now"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	if in.MinSize < 0 {
		writeErr(w, http.StatusBadRequest, "minSize must not be negative")
		return
	}
	if err := s.Dupes.Start(in.MinSize, in.Now); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	s.dupesStatus(w, r)
}

func (s *server) dupesStop(w http.ResponseWriter, r *http.Request) {
	if err := s.Dupes.Stop(); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	s.dupesStatus(w, r)
}

type dupeCopy struct {
	Entry
	Drive string `json:"drive"`
	Total int64  `json:"total"` // bytes, of a folder with everything in it
	Files int    `json:"files"`
}

type dupeGroup struct {
	Key    string     `json:"key"`
	Title  string     `json:"title,omitempty"`
	Wasted int64      `json:"wasted"`
	Copies []dupeCopy `json:"copies"`
}

// dupesGroups lists groups of equal files, or with works=1 works that are
// there twice, ?offset= on.
func (s *server) dupesGroups(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, ok := queryLimit(r, 50, 200)
	offset, err := strconv.Atoi("0" + q.Get("offset"))
	if !ok || err != nil {
		writeErr(w, http.StatusBadRequest, "limit must be 1..200")
		return
	}
	var list []dupes.Group
	var wasted int64
	if q.Get("works") == "1" {
		list, err = s.Dupes.Works(r.Context())
		for _, g := range list {
			wasted += g.Wasted
		}
	} else {
		list, wasted, err = s.Dupes.Groups(r.Context())
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	total := len(list)
	list = list[min(offset, total):min(offset+limit, total)]
	var rows []index.FileRow
	for _, g := range list {
		for _, m := range g.Members {
			rows = append(rows, m.Row)
		}
	}
	entries, err := buildEntries(s.Deps, userID(r), rows, sortSpec{Key: "name"})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	byID := make(map[int64]Entry, len(entries))
	for _, e := range entries {
		byID[e.ID] = e
	}
	out := make([]dupeGroup, 0, len(list))
	for _, g := range list {
		dg := dupeGroup{Key: g.Key, Title: g.Title, Wasted: g.Wasted, Copies: []dupeCopy{}}
		for _, m := range g.Members {
			c := dupeCopy{Entry: byID[m.Row.ID], Total: m.Size, Files: m.Files}
			if root, ok := s.rootByName(m.Row.Root); ok {
				c.Drive = volumeLabel(root, m.Row.Rel)
			}
			dg.Copies = append(dg.Copies, c)
		}
		out = append(out, dg)
	}
	writeJSON(w, http.StatusOK, map[string]any{"groups": out, "total": total, "wasted": wasted})
}

// dupesDelete moves copies to Delete, never the last one of a group.
func (s *server) dupesDelete(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Paths []string `json:"paths"`
		Works bool     `json:"works"`
		// Accept are works the user lets go although the copy that stays holds
		// less: as the answer without it asked, both numbers included.
		Accept []fileops.Smaller `json:"accept"`
	}
	if !decodeBody(w, r, &in, true) || !s.canChange(w, in.Paths) {
		return
	}
	s.change(w, r, len(in.Paths), func(ctx context.Context) *fileops.Result {
		res, err := s.Dupes.Delete(ctx, in.Paths, in.Works, in.Accept)
		if err != nil {
			slog.Error("dupes: delete", "err", err)
			return &fileops.Result{Done: []fileops.Change{}, Failed: []fileops.Failure{{Error: "The duplicates could not be read, so nothing was changed. Try again."}}}
		}
		return res
	})
}
