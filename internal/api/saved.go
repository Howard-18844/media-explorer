package api

import (
	"encoding/json"
	"net/http"
	"strconv"
)

// ---- searches kept under a name ----

const (
	maxSaved     = 200
	maxSavedSize = 16 << 10
)

type savedSearch struct {
	ID     int64           `json:"id"`
	Name   string          `json:"name"`
	Search json.RawMessage `json:"search"`
}

func (s *server) listSaved(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Store.DB.Query(`SELECT id, name, search FROM saved_searches WHERE user_id=? ORDER BY name`, userID(r))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	defer rows.Close()
	out := []savedSearch{}
	for rows.Next() {
		var v savedSearch
		var text string
		if err := rows.Scan(&v.ID, &v.Name, &text); err != nil {
			writeErr(w, http.StatusInternalServerError, "internal error")
			return
		}
		v.Search = json.RawMessage(text)
		out = append(out, v)
	}
	if rows.Err() != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// putSaved keeps a search under a name; the same name again replaces it. The
// server only stores it: what it means is the page's business.
func (s *server) putSaved(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	var in struct {
		Name   string          `json:"name"`
		Search json.RawMessage `json:"search"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	name := playlistName(in.Name)
	if name == "" {
		writeErr(w, http.StatusBadRequest, "give the search a name of up to 100 characters")
		return
	}
	var object map[string]any
	if len(in.Search) > maxSavedSize || json.Unmarshal(in.Search, &object) != nil || object == nil {
		writeErr(w, http.StatusBadRequest, "nothing to keep")
		return
	}
	var n int
	err := s.Store.DB.QueryRow(`SELECT COUNT(*) FROM saved_searches WHERE user_id=? AND name<>?`, uid, name).Scan(&n)
	if err == nil && n >= maxSaved {
		writeErr(w, http.StatusBadRequest, "too many saved searches: delete one first")
		return
	}
	out := savedSearch{Name: name, Search: in.Search}
	if err == nil {
		err = s.Store.DB.QueryRow(`INSERT INTO saved_searches(user_id, name, search) VALUES(?,?,?)
			ON CONFLICT(user_id, name) DO UPDATE SET name=excluded.name, search=excluded.search RETURNING id`, uid, name, string(in.Search)).Scan(&out.ID)
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) deleteSaved(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusNotFound, "no such search")
		return
	}
	res, err := s.Store.DB.Exec(`DELETE FROM saved_searches WHERE id=? AND user_id=?`, id, userID(r))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeErr(w, http.StatusNotFound, "no such search")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
