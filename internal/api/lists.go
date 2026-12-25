package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/davidho/media-explorer/internal/index"
)

// ---- playlists, ratings and play history ----

// registerLists adds the playlist, rating and history routes.
func (s *server) registerLists(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/playlists", s.listPlaylists)
	mux.HandleFunc("POST /api/playlists", s.addPlaylist)
	mux.HandleFunc("GET /api/playlists/{id}", s.getPlaylist)
	mux.HandleFunc("PUT /api/playlists/{id}", s.putPlaylist)
	mux.HandleFunc("DELETE /api/playlists/{id}", s.deletePlaylist)
	mux.HandleFunc("POST /api/playlists/{id}/items", s.addPlaylistItems)
	mux.HandleFunc("PUT /api/rating", s.putRating)
	mux.HandleFunc("GET /api/history", s.history)
	mux.HandleFunc("DELETE /api/history", s.clearHistory)
	mux.HandleFunc("GET /api/stats", s.stats)
}

// maxPlaylist is how many files one playlist holds.
var maxPlaylist = 5000

type playlist struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Count int    `json:"count"`
	// One with a rule fills itself; its count is known when it is opened.
	Smart bool            `json:"smart,omitempty"`
	Rule  json.RawMessage `json:"rule,omitempty"`
}

// playlistName trims a name; "" is not a valid one.
func playlistName(s string) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > 100 {
		return ""
	}
	return s
}

func (s *server) listPlaylists(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Store.DB.Query(`SELECT p.id, p.name, iif(p.rule='', (SELECT COUNT(*) FROM playlist_items i WHERE i.playlist_id=p.id`+s.onlySeen("i")+`), 0), p.rule<>''
		FROM playlists p WHERE p.user_id=? ORDER BY p.updated_at DESC, p.id DESC`, userID(r))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	defer rows.Close()
	out := []playlist{}
	for rows.Next() {
		var p playlist
		if err := rows.Scan(&p.ID, &p.Name, &p.Count, &p.Smart); err != nil {
			writeErr(w, http.StatusInternalServerError, "internal error")
			return
		}
		out = append(out, p)
	}
	if rows.Err() != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) addPlaylist(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string          `json:"name"`
		Rule json.RawMessage `json:"rule"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	name := playlistName(in.Name)
	if name == "" {
		writeErr(w, http.StatusBadRequest, "give the playlist a name of up to 100 characters")
		return
	}
	var rule string
	if in.Rule != nil {
		var err error
		if rule, err = s.checkRule(in.Rule, userID(r)); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	res, err := s.Store.DB.Exec(`INSERT INTO playlists(user_id, name, updated_at, rule) VALUES(?,?,?,?)`, userID(r), name, time.Now().UnixMilli(), rule)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	id, _ := res.LastInsertId()
	writeJSON(w, http.StatusOK, playlist{ID: id, Name: name, Smart: rule != "", Rule: json.RawMessage(rule)})
}

// ownPlaylist finds the playlist of the request among the user's own.
func (s *server) ownPlaylist(w http.ResponseWriter, r *http.Request) (playlist, bool) {
	var p playlist
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err == nil {
		var rule string
		err = s.Store.DB.QueryRow(`SELECT id, name, rule FROM playlists WHERE id=? AND user_id=?`, id, userID(r)).Scan(&p.ID, &p.Name, &rule)
		p.Smart, p.Rule = rule != "", json.RawMessage(rule)
	}
	switch {
	case err == nil:
		return p, true
	case errors.Is(err, sql.ErrNoRows) || id == 0: // not the user's, or not a number
		writeErr(w, http.StatusNotFound, "no such playlist")
	default:
		writeErr(w, http.StatusInternalServerError, "internal error")
	}
	return p, false
}

// inOrder turns file rows into entries in the order of keys.
func (s *server) inOrder(uid int64, rows []index.FileRow, keys []string) ([]Entry, error) {
	entries, err := buildEntries(s.Deps, uid, rows, sortSpec{Key: "name"})
	if err != nil {
		return nil, err
	}
	at := make(map[string]int, len(entries))
	for i, e := range entries {
		at[e.Path] = i
	}
	out := make([]Entry, 0, len(keys))
	for _, k := range keys {
		if i, ok := at[k]; ok {
			e := entries[i]
			if j := strings.LastIndexByte(e.Path, '/'); j > 0 {
				e.Location = e.Path[:j]
			}
			out = append(out, e)
		}
	}
	return out, nil
}

// keysOf reads (root, rel) rows as entry paths.
func (s *server) keysOf(q string, args ...any) ([]string, error) {
	rows, err := s.Store.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var root, rel string
		if err := rows.Scan(&root, &rel); err != nil {
			return nil, err
		}
		out = append(out, join(root, rel))
	}
	return out, rows.Err()
}

func (s *server) getPlaylist(w http.ResponseWriter, r *http.Request) {
	p, ok := s.ownPlaylist(w, r)
	if !ok {
		return
	}
	if p.Smart {
		entries, err := s.smartEntries(r.Context(), userID(r), p.ID, string(p.Rule))
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "internal error")
			return
		}
		p.Count = len(entries)
		writeJSON(w, http.StatusOK, map[string]any{"id": p.ID, "name": p.Name, "count": p.Count, "smart": true, "rule": p.Rule, "entries": entries})
		return
	}
	keys, err := s.keysOf(`SELECT root, rel FROM playlist_items WHERE playlist_id=? ORDER BY pos, rel`, p.ID)
	var rows []index.FileRow
	if err == nil {
		rows, err = s.Store.Select(r.Context(),
			`(f.root, f.rel) IN (SELECT root, rel FROM playlist_items WHERE playlist_id=?)`, "", []any{p.ID}, 0, nil)
	}
	var entries []Entry
	if err == nil {
		entries, err = s.inOrder(userID(r), rows, keys)
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	p.Count = len(keys)
	// count is more than there are entries when files have gone.
	writeJSON(w, http.StatusOK, map[string]any{"id": p.ID, "name": p.Name, "count": p.Count, "entries": entries})
}

// putPlaylist renames a playlist ({name}), takes files out ({remove}) or puts
// one behind another ({move, after}; after "" is the front). One that fills
// itself takes a new rule ({rule}) instead of the last two. Only the change is
// named, so files added meanwhile from elsewhere stay.
func (s *server) putPlaylist(w http.ResponseWriter, r *http.Request) {
	p, ok := s.ownPlaylist(w, r)
	if !ok {
		return
	}
	var in struct {
		Name   *string         `json:"name"`
		Remove []string        `json:"remove"`
		Move   string          `json:"move"`
		After  string          `json:"after"`
		Rule   json.RawMessage `json:"rule"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	if in.Name != nil {
		if p.Name = playlistName(*in.Name); p.Name == "" {
			writeErr(w, http.StatusBadRequest, "give the playlist a name of up to 100 characters")
			return
		}
	}
	if p.Smart && (len(in.Remove) > 0 || in.Move != "") {
		writeErr(w, http.StatusConflict, fillsItself)
		return
	}
	rule := string(p.Rule)
	if in.Rule != nil {
		if !p.Smart {
			writeErr(w, http.StatusConflict, "this playlist was filled by hand and takes no rule")
			return
		}
		var err error
		if rule, err = s.checkRule(in.Rule, userID(r)); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	s.inTx(w, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`UPDATE playlists SET name=?, rule=?, updated_at=? WHERE id=?`, p.Name, rule, time.Now().UnixMilli(), p.ID); err != nil {
			return err
		}
		for _, path := range in.Remove {
			root, rel, _ := strings.Cut(path, "/")
			if _, err := tx.Exec(`DELETE FROM playlist_items WHERE playlist_id=? AND root=? AND rel=?`, p.ID, root, rel); err != nil {
				return err
			}
		}
		if in.Move == "" {
			return nil
		}
		return movePlaylistItem(tx, p.ID, in.Move, in.After)
	})
}

// movePlaylistItem puts path right behind after. Positions are spread out
// again each time, so they stay whole numbers without gaps.
func movePlaylistItem(tx *sql.Tx, id int64, path, after string) error {
	pos := func(path string) (int, error) {
		root, rel, _ := strings.Cut(path, "/")
		var n int
		err := tx.QueryRow(`SELECT pos FROM playlist_items WHERE playlist_id=? AND root=? AND rel=?`, id, root, rel).Scan(&n)
		return n, err
	}
	// Twice the place in the list leaves a free number behind every file.
	if _, err := tx.Exec(`UPDATE playlist_items SET pos=o.n FROM
		(SELECT root, rel, 2 * ROW_NUMBER() OVER (ORDER BY pos, rel) AS n FROM playlist_items WHERE playlist_id=?1) o
		WHERE playlist_id=?1 AND playlist_items.root=o.root AND playlist_items.rel=o.rel`, id); err != nil {
		return err
	}
	to := 1
	if after != "" {
		n, err := pos(after)
		if errors.Is(err, sql.ErrNoRows) {
			return requestErr{http.StatusConflict, "the playlist has changed"}
		} else if err != nil {
			return err
		}
		to = n + 1
	}
	root, rel, _ := strings.Cut(path, "/")
	_, err := tx.Exec(`UPDATE playlist_items SET pos=? WHERE playlist_id=? AND root=? AND rel=?`, to, id, root, rel)
	return err
}

func (s *server) deletePlaylist(w http.ResponseWriter, r *http.Request) {
	p, ok := s.ownPlaylist(w, r)
	if !ok {
		return
	}
	s.inTx(w, func(tx *sql.Tx) error {
		_, err := tx.Exec(`DELETE FROM playlists WHERE id=?`, p.ID)
		return err
	})
}

// addPlaylistItems puts files at the end of a playlist; a folder adds the
// audio and video below it in path order. Files already there stay put.
func (s *server) addPlaylistItems(w http.ResponseWriter, r *http.Request) {
	p, ok := s.ownPlaylist(w, r)
	if !ok {
		return
	}
	var in struct {
		Paths []string `json:"paths"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	if p.Smart {
		writeErr(w, http.StatusConflict, fillsItself)
		return
	}
	if len(in.Paths) == 0 {
		writeErr(w, http.StatusBadRequest, "nothing to add")
		return
	}
	list, ok := s.markTargets(w, "", in.Paths, func(f index.FileRow) bool { return f.IsDir || isPlayable(f) })
	if !ok {
		return
	}
	s.inTx(w, func(tx *sql.Tx) error {
		for _, m := range list {
			where, args := `c.root=? AND c.rel=?`, []any{m.root, m.row.Rel}
			if m.row.IsDir {
				where, args = `c.root=? AND c.rel > ? AND c.rel < ? AND `+mediaWhere, []any{m.root, m.row.Rel + "/", m.row.Rel + "0"}
			}
			var n, last int
			if err := tx.QueryRow(`SELECT COALESCE(MAX(pos), 0) FROM playlist_items WHERE playlist_id=?`, p.ID).Scan(&last); err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT OR IGNORE INTO playlist_items(playlist_id, root, rel, pos)
				SELECT ?, root, rel, ? + ROW_NUMBER() OVER (ORDER BY rel) FROM (SELECT c.root, c.rel FROM files c WHERE `+where+` ORDER BY c.rel LIMIT ?)`,
				append(append([]any{p.ID, last}, args...), maxPlaylist+1)...); err != nil {
				return err
			}
			if err := tx.QueryRow(`SELECT COUNT(*) FROM playlist_items WHERE playlist_id=?`, p.ID).Scan(&n); err != nil {
				return err
			}
			if n > maxPlaylist {
				return requestErr{http.StatusBadRequest, "a playlist holds up to " + strconv.Itoa(maxPlaylist) + " files"}
			}
		}
		_, err := tx.Exec(`UPDATE playlists SET updated_at=? WHERE id=?`, time.Now().UnixMilli(), p.ID)
		return err
	})
}

// putRating gives a file or folder 1 to 5 stars; 0 takes them away.
func (s *server) putRating(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	var in struct {
		Path  string `json:"path"`
		Stars int    `json:"stars"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	if in.Stars < 0 || in.Stars > 5 {
		writeErr(w, http.StatusBadRequest, "stars must be 0 to 5")
		return
	}
	list, ok := s.markTargets(w, in.Path, nil, func(index.FileRow) bool { return true })
	if !ok {
		return
	}
	s.inTx(w, func(tx *sql.Tx) error {
		m := list[0]
		if in.Stars == 0 {
			_, err := tx.Exec(`DELETE FROM ratings WHERE user_id=? AND root=? AND rel=?`, uid, m.root, m.row.Rel)
			return err
		}
		_, err := tx.Exec(`INSERT INTO ratings(user_id, root, rel, stars) VALUES(?,?,?,?)
			ON CONFLICT(user_id, root, rel) DO UPDATE SET stars=excluded.stars`, uid, m.root, m.row.Rel, in.Stars)
		return err
	})
}

// history lists what was played, latest first.
func (s *server) history(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	limit, ok := queryLimit(r, 200, 500)
	if !ok {
		writeErr(w, http.StatusBadRequest, "limit must be 1..500")
		return
	}
	const latest = `SELECT h.root, h.rel FROM play_history h JOIN files x ON x.root=h.root AND x.rel=h.rel
		WHERE h.user_id=? ORDER BY h.played_at DESC, h.rel LIMIT ?`
	keys, err := s.keysOf(latest, uid, limit)
	var rows []index.FileRow
	if err == nil {
		rows, err = s.Store.Select(r.Context(), `(f.root, f.rel) IN (`+latest+`)`, "", []any{uid, limit}, 0, nil)
	}
	var entries []Entry
	if err == nil {
		entries, err = s.inOrder(uid, rows, keys)
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries})
}

func (s *server) clearHistory(w http.ResponseWriter, r *http.Request) {
	s.inTx(w, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`DELETE FROM play_history WHERE user_id=?`, userID(r)); err != nil {
			return err
		}
		_, err := tx.Exec(`DELETE FROM listened WHERE user_id=?`, userID(r))
		return err
	})
}
