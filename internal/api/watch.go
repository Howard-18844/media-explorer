package api

import (
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/davidho/media-explorer/internal/auth"
	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/media"
	"github.com/davidho/media-explorer/internal/pathsafe"
)

// registerWatch adds the progress, continue-watching, tags, search, folder
// and playback routes. The mux is already behind the auth middleware (which
// also checks CSRF on writes).
func (s *server) registerWatch(mux *http.ServeMux) {
	mux.HandleFunc("PUT /api/progress", s.putProgress)
	mux.HandleFunc("GET /api/continue", s.continueWatching)
	mux.HandleFunc("GET /api/tags", s.listTags)
	mux.Handle("PUT /api/tags", s.adminOnly(s.putTags))
	mux.HandleFunc("GET /api/search", s.search)
	mux.HandleFunc("GET /api/folder", s.folder)
	mux.HandleFunc("GET /api/play/{id}", s.play)
	mux.HandleFunc("GET /api/remux/{id}", s.remux)
	mux.HandleFunc("GET /api/transcode/{id}", s.transcode)
	mux.HandleFunc("GET /api/keyframe/{id}", s.keyframe)
}

// userID is the signed-in user's id (0 when there is none).
func userID(r *http.Request) int64 {
	if u, ok := auth.UserFrom(r.Context()); ok {
		return u.ID
	}
	return 0
}

// resolveEntry maps a client path to its indexed row; roots themselves are
// rejected. On failure it returns an HTTP status and message.
func (s *server) resolveEntry(p string) (config.Root, index.FileRow, int, string) {
	root, rel, err := s.Roots.Split(p)
	switch {
	case errors.Is(err, pathsafe.ErrUnknownRoot):
		if p == "" {
			return root, index.FileRow{}, http.StatusBadRequest, "path is required"
		}
		return root, index.FileRow{}, http.StatusNotFound, "not found"
	case err != nil:
		return root, index.FileRow{}, http.StatusBadRequest, "invalid path"
	case rel == "":
		return root, index.FileRow{}, http.StatusBadRequest, "not allowed on a root"
	}
	row, err := s.Store.Lookup(root.Name, rel)
	if errors.Is(err, sql.ErrNoRows) && s.Files != nil {
		// Renamed or moved while a page, or a player, still has the old path.
		if now, ok := s.Files.Follow(root.Name, rel); ok {
			row, err = s.Store.Lookup(root.Name, now)
		}
	}
	if errors.Is(err, sql.ErrNoRows) {
		return root, row, http.StatusNotFound, "not found"
	}
	if err != nil {
		return root, row, http.StatusInternalServerError, "internal error"
	}
	return root, row, 0, ""
}

func isPlayable(f index.FileRow) bool {
	return !f.IsDir && (f.Kind == media.KindAudio || f.Kind == media.KindVideo)
}

// ---- progress ----

const (
	progressMinMs  = 10_000 // under this the file counts as not started
	progressTailMs = 30_000 // this close to the end it counts as finished
)

// progressCleared reports whether a position means "not started" or
// "finished", in which case no progress is kept.
func progressCleared(pos, dur int64) bool {
	if pos < progressMinMs {
		return true
	}
	if dur <= 0 {
		return false
	}
	tail := max(dur/20, progressTailMs) // the last 5 %, at least 30 s
	return dur-pos <= tail
}

// progressFinished reports whether a position counts as having watched the
// file: the same last stretch as progressCleared, but at most a quarter of
// the file so a short clip has to be played.
func progressFinished(pos, dur int64) bool {
	return dur > 0 && dur-pos <= min(max(dur/20, progressTailMs), dur/4)
}

func (s *server) putProgress(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	var in struct {
		Path       string `json:"path"`
		PositionMs int64  `json:"positionMs"`
		DurationMs int64  `json:"durationMs"`
		At         int64  `json:"at"` // ms, when it was reached; 0 is now
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	if in.PositionMs < 0 || in.DurationMs < 0 {
		writeErr(w, http.StatusBadRequest, "positionMs and durationMs must not be negative")
		return
	}
	root, row, code, msg := s.resolveEntry(in.Path)
	if code != 0 {
		writeErr(w, code, msg)
		return
	}
	if !isPlayable(row) {
		writeErr(w, http.StatusBadRequest, "not an audio or video file")
		return
	}
	dur := in.DurationMs
	if dur == 0 {
		dur = row.DurationMs
	}
	var err error
	when := time.Now().UnixMilli()
	if in.At > 0 {
		when = min(when, in.At)
		// Sent late, from a phone that was offline: what was saved since stays.
		var newer bool
		err = s.Store.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM play_history WHERE user_id=?1 AND root=?2 AND rel=?3 AND played_at>?4)
			OR EXISTS(SELECT 1 FROM watched WHERE user_id=?1 AND root=?2 AND rel=?3 AND watched_at>?4)
			OR EXISTS(SELECT 1 FROM watch_progress WHERE user_id=?1 AND root=?2 AND rel=?3 AND updated_at>?4)`,
			uid, root.Name, row.Rel, in.At).Scan(&newer)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "internal error")
			return
		}
		if newer {
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
	if err := s.countListened(uid, root.Name, row.Rel, in.PositionMs, when); err != nil {
		slog.Warn("counting what was played", "err", err) // the place matters more
	}
	if progressCleared(in.PositionMs, dur) {
		_, err = s.Store.DB.Exec(`DELETE FROM watch_progress WHERE user_id=? AND root=? AND rel=?`, uid, root.Name, row.Rel)
	} else {
		_, err = s.Store.DB.Exec(`INSERT INTO watch_progress(user_id, root, rel, position_ms, duration_ms, updated_at)
			VALUES(?,?,?,?,?,?)
			ON CONFLICT(user_id, root, rel) DO UPDATE SET position_ms=excluded.position_ms,
				duration_ms=excluded.duration_ms, updated_at=excluded.updated_at`,
			uid, root.Name, row.Rel, in.PositionMs, dur, when)
	}
	// Opened and left again right away is not played.
	if err == nil && in.PositionMs >= progressMinMs {
		_, err = s.Store.DB.Exec(`INSERT INTO play_history(user_id, root, rel, played_at) VALUES(?,?,?,?)
			ON CONFLICT(user_id, root, rel) DO UPDATE SET played_at=excluded.played_at,
				plays=plays+(excluded.played_at-played_at>?)`, uid, root.Name, row.Rel, when, replayGap.Milliseconds())
	}
	if err == nil && progressFinished(in.PositionMs, dur) {
		_, err = s.Store.DB.Exec(`INSERT OR IGNORE INTO watched(user_id, root, rel, watched_at) VALUES(?,?,?,?)`,
			uid, root.Name, row.Rel, when)
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type continueItem struct {
	Entry      Entry  `json:"entry"`
	PositionMs int64  `json:"positionMs"`
	DurationMs int64  `json:"durationMs"`
	UpdatedAt  int64  `json:"updatedAt"` // ms
	Folder     string `json:"folder"`
	FolderName string `json:"folderName"`
}

// queryLimit reads ?limit= within [1, max], defaulting to def.
func queryLimit(r *http.Request, def, maxN int) (int, bool) {
	v := r.URL.Query().Get("limit")
	if v == "" {
		return def, true
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > maxN {
		return 0, false
	}
	return n, true
}

func (s *server) continueWatching(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	limit, ok := queryLimit(r, 20, 100)
	if !ok {
		writeErr(w, http.StatusBadRequest, "limit must be 1..100")
		return
	}
	type saved struct {
		root, rel         string
		pos, dur, updated int64
	}
	// Read a few extra in case some files have gone.
	rows, err := s.Store.DB.Query(`SELECT root, rel, position_ms, duration_ms, updated_at FROM watch_progress
		WHERE user_id=? ORDER BY updated_at DESC, rel LIMIT ?`, uid, limit*2)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	var list []saved
	for rows.Next() {
		var sv saved
		if err := rows.Scan(&sv.root, &sv.rel, &sv.pos, &sv.dur, &sv.updated); err != nil {
			rows.Close()
			writeErr(w, http.StatusInternalServerError, "internal error")
			return
		}
		list = append(list, sv)
	}
	rows.Close()
	if rows.Err() != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	type keptRow struct {
		sv saved
		f  index.FileRow
	}
	var files []index.FileRow
	var kept []keptRow
	for _, sv := range list {
		if len(files) == limit {
			break
		}
		f, err := s.Store.Lookup(sv.root, sv.rel)
		if errors.Is(err, sql.ErrNoRows) {
			continue // the file has gone
		}
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "internal error")
			return
		}
		if !isPlayable(f) {
			continue
		}
		files = append(files, f)
		kept = append(kept, keptRow{sv, f})
	}
	entries, err := buildEntries(s.Deps, uid, files, sortSpec{Key: "name"})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	byID := make(map[int64]Entry, len(entries))
	for _, e := range entries {
		byID[e.ID] = e
	}
	out := []continueItem{}
	for _, k := range kept {
		sv, f := k.sv, k.f
		parent := path.Dir(sv.rel)
		if parent == "." {
			parent = ""
		}
		name := sv.root
		if parent != "" {
			name = path.Base(parent)
		}
		out = append(out, continueItem{Entry: byID[f.ID], PositionMs: sv.pos, DurationMs: sv.dur,
			UpdatedAt: sv.updated, Folder: join(sv.root, parent), FolderName: name})
	}
	writeJSON(w, http.StatusOK, out)
}

// ---- tags ----

const (
	maxTags   = 50
	maxTagLen = 64
)

func (s *server) listTags(w http.ResponseWriter, r *http.Request) {
	type tag struct {
		Name  string `json:"name"`
		Count int    `json:"count"`
	}
	rows, err := s.Store.DB.Query(`SELECT t.name, COUNT(ft.tag_id) FROM tags t
		JOIN file_tags ft ON ft.tag_id=t.id GROUP BY t.id ORDER BY t.name COLLATE NOCASE`)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	defer rows.Close()
	out := []tag{}
	for rows.Next() {
		var t tag
		if err := rows.Scan(&t.Name, &t.Count); err != nil {
			writeErr(w, http.StatusInternalServerError, "internal error")
			return
		}
		out = append(out, t)
	}
	if rows.Err() != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// cleanTags trims, drops empty and case-insensitive duplicate names, and
// validates the rest.
func cleanTags(in []string) ([]string, string) {
	seen := map[string]bool{}
	out := []string{}
	for _, t := range in {
		t = strings.Join(strings.Fields(t), " ")
		if t == "" {
			continue
		}
		if utf8.RuneCountInString(t) > maxTagLen {
			return nil, "a tag is longer than 64 characters"
		}
		k := strings.ToLower(t)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, t)
	}
	if len(out) > maxTags {
		return nil, "at most 50 tags"
	}
	return out, ""
}

func (s *server) putTags(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path string   `json:"path"`
		Tags []string `json:"tags"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	tags, msg := cleanTags(in.Tags)
	if msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	root, row, code, msg := s.resolveEntry(in.Path)
	if code != 0 {
		writeErr(w, code, msg)
		return
	}
	tx, err := s.Store.DB.Begin()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	defer tx.Rollback()
	fail := func() { writeErr(w, http.StatusInternalServerError, "internal error") }
	if _, err := tx.Exec(`DELETE FROM file_tags WHERE root=? AND rel=?`, root.Name, row.Rel); err != nil {
		fail()
		return
	}
	for _, t := range tags {
		var id int64
		// An existing tag keeps its spelling (names are case-insensitive).
		if err := tx.QueryRow(`INSERT INTO tags(name) VALUES(?) ON CONFLICT(name) DO UPDATE SET name=name RETURNING id`, t).Scan(&id); err != nil {
			fail()
			return
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO file_tags(root, rel, tag_id) VALUES(?,?,?)`, root.Name, row.Rel, id); err != nil {
			fail()
			return
		}
	}
	if _, err := tx.Exec(`DELETE FROM tags WHERE id NOT IN (SELECT tag_id FROM file_tags)`); err != nil {
		fail()
		return
	}
	stored := []string{}
	rows, err := tx.Query(`SELECT t.name FROM file_tags ft JOIN tags t ON t.id=ft.tag_id
		WHERE ft.root=? AND ft.rel=? ORDER BY t.name COLLATE NOCASE`, root.Name, row.Rel)
	if err != nil {
		fail()
		return
	}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			fail()
			return
		}
		stored = append(stored, n)
	}
	rows.Close()
	if err := tx.Commit(); err != nil {
		fail()
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": join(root.Name, row.Rel), "tags": stored})
}
