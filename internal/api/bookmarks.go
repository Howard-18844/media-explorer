package api

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// ---- bookmarks: moments in songs and videos, with a note ----
//
// They are each user's own. A bookmark whose file is gone, or may no longer be
// seen by the account, is left out (the join with files) but kept.

const (
	maxNote     = 500
	maxAtMs     = 1_000 * 60 * 60 * 1_000 // 1000 hours; more is a mistake
	latestMarks = 200
)

// Variables so tests can reach them.
var (
	maxMarksFile = 500
	maxMarksUser = 20_000
)

func (s *server) registerBookmarks(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/bookmarks", s.listBookmarks)
	mux.HandleFunc("POST /api/bookmarks", s.addBookmark)
	mux.HandleFunc("PUT /api/bookmarks/{id}", s.putBookmark)
	mux.HandleFunc("DELETE /api/bookmarks/{id}", s.deleteBookmark)
}

type bookmark struct {
	ID   int64  `json:"id"`
	Path string `json:"path"`
	AtMs int64  `json:"atMs"`
	Note string `json:"note"`
}

// cleanNote is a note as kept; false when it is too long.
func cleanNote(s string) (string, bool) {
	s = strings.TrimSpace(s)
	return s, utf8.RuneCountInString(s) <= maxNote
}

// listBookmarks answers those of a file, of every file below a folder, or,
// without a path, the latest. entries holds each file named, once.
func (s *server) listBookmarks(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	where, args := `b.user_id=?`, []any{uid}
	order, limit := `b.root, b.rel, b.at_ms, b.id`, maxMarksUser
	if p := r.URL.Query().Get("path"); p == "" {
		order, limit = `b.created_at DESC, b.id DESC`, latestMarks
	} else if root, rel, err := s.Roots.Split(p); err == nil && rel == "" {
		where += ` AND b.root=?`
		args = append(args, root.Name)
	} else {
		root, row, code, msg := s.resolveEntry(p)
		if code != 0 {
			writeErr(w, code, msg)
			return
		}
		if row.IsDir {
			where += ` AND b.root=? AND b.rel>? AND b.rel<?`
			args = append(args, root.Name, row.Rel+"/", row.Rel+"0")
		} else {
			where += ` AND b.root=? AND b.rel=?`
			args = append(args, root.Name, row.Rel)
		}
	}
	// CROSS JOIN keeps bookmarks outside: the user's are few, the files are many.
	from := ` FROM bookmarks b CROSS JOIN files x ON x.root=b.root AND x.rel=b.rel WHERE ` + where +
		` ORDER BY ` + order + ` LIMIT ` + strconv.Itoa(limit)
	rows, err := s.Store.DB.Query(`SELECT b.id, b.root, b.rel, b.at_ms, b.note`+from, args...)
	if err != nil {
		internalErr(w, "bookmarks", err)
		return
	}
	defer rows.Close()
	out := []bookmark{}
	var keys []string
	for rows.Next() {
		var b bookmark
		var root, rel string
		if err := rows.Scan(&b.ID, &root, &rel, &b.AtMs, &b.Note); err != nil {
			internalErr(w, "bookmarks", err)
			return
		}
		b.Path = join(root, rel)
		out = append(out, b)
		keys = append(keys, b.Path)
	}
	if err := rows.Err(); err != nil {
		internalErr(w, "bookmarks", err)
		return
	}
	rows.Close()
	files, err := s.Store.Select(r.Context(), `(f.root, f.rel) IN (SELECT b.root, b.rel`+from+`)`, "", args, 0, nil)
	var entries []Entry
	if err == nil {
		slices.Sort(keys)
		entries, err = s.inOrder(uid, files, slices.Compact(keys))
	}
	if err != nil {
		internalErr(w, "bookmarks", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"bookmarks": out, "entries": entries})
}

func (s *server) addBookmark(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	var in struct {
		Path string `json:"path"`
		AtMs *int64 `json:"atMs"`
		Note string `json:"note"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	note, ok := cleanNote(in.Note)
	switch {
	case in.AtMs == nil || *in.AtMs < 0 || *in.AtMs > maxAtMs:
		writeErr(w, http.StatusBadRequest, "atMs must be a time in the file")
		return
	case !ok:
		writeErr(w, http.StatusBadRequest, "a note holds up to 500 characters")
		return
	}
	root, row, code, msg := s.resolveEntry(in.Path)
	if code == 0 && !isPlayable(row) {
		code, msg = http.StatusBadRequest, "not an audio or video file"
	}
	if code != 0 {
		writeErr(w, code, msg)
		return
	}
	// One statement, so two taps at once can't pass a limit together.
	res, err := s.Store.DB.Exec(`INSERT INTO bookmarks(user_id, root, rel, at_ms, note, created_at) SELECT ?1,?2,?3,?4,?5,?6
		WHERE (SELECT COUNT(*) FROM bookmarks WHERE user_id=?1 AND root=?2 AND rel=?3)<?7
		  AND (SELECT COUNT(*) FROM bookmarks WHERE user_id=?1)<?8`,
		uid, root.Name, row.Rel, *in.AtMs, note, time.Now().UnixMilli(), maxMarksFile, maxMarksUser)
	if err != nil {
		internalErr(w, "adding a bookmark", err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeErr(w, http.StatusBadRequest, "there are too many bookmarks; delete some first")
		return
	}
	id, err := res.LastInsertId()
	if err != nil {
		internalErr(w, "adding a bookmark", err)
		return
	}
	writeJSON(w, http.StatusOK, bookmark{ID: id, Path: join(root.Name, row.Rel), AtMs: *in.AtMs, Note: note})
}

// ownSeen is the user's bookmark ?, on a file that is there for them.
const ownSeen = ` WHERE id=? AND user_id=? AND EXISTS(SELECT 1 FROM files x WHERE x.root=bookmarks.root AND x.rel=bookmarks.rel)`

func (s *server) putBookmark(w http.ResponseWriter, r *http.Request) {
	var in struct {
		AtMs *int64  `json:"atMs"`
		Note *string `json:"note"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	if in.AtMs != nil && (*in.AtMs < 0 || *in.AtMs > maxAtMs) {
		writeErr(w, http.StatusBadRequest, "atMs must be a time in the file")
		return
	}
	if in.Note != nil {
		note, ok := cleanNote(*in.Note)
		if !ok {
			writeErr(w, http.StatusBadRequest, "a note holds up to 500 characters")
			return
		}
		in.Note = &note
	}
	s.oneBookmark(w, r, `UPDATE bookmarks SET at_ms=COALESCE(?, at_ms), note=COALESCE(?, note)`, in.AtMs, in.Note)
}

func (s *server) deleteBookmark(w http.ResponseWriter, r *http.Request) {
	s.oneBookmark(w, r, `DELETE FROM bookmarks`)
}

// oneBookmark changes the bookmark of the request: 404 when it is not the user's.
func (s *server) oneBookmark(w http.ResponseWriter, r *http.Request, q string, args ...any) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var n int64
	if err == nil {
		res, err := s.Store.DB.Exec(q+ownSeen, append(args, id, userID(r))...)
		if err == nil {
			n, err = res.RowsAffected()
		}
		if err != nil {
			internalErr(w, "changing a bookmark", err)
			return
		}
	}
	if n == 0 {
		writeErr(w, http.StatusNotFound, "no such bookmark")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
