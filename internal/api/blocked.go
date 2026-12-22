package api

import (
	"net/http"
	"strings"
	"unicode/utf8"
)

// ---- tags a user never wants to see ----

const maxBlocked = 500

// blockSet holds what a blocklist leaves out: works, files and folders by
// pathKey. Everything below one of them is left out too.
type blockSet map[string]bool

// has reports whether (root, rel) or a folder above it is left out.
func (b blockSet) has(root, rel string) bool {
	if len(b) == 0 {
		return false
	}
	for {
		if b[pathKey(root, rel)] {
			return true
		}
		i := strings.LastIndexByte(rel, '/')
		if i < 0 {
			return false
		}
		rel = rel[:i]
	}
}

// blockedRows lists (root, rel) with a blocked tag, looked up (by either of
// its names) or put on by hand. It takes the user's id three times. CROSS
// JOIN: the few blocked tags are read first, never every tag there is.
const blockedRows = `SELECT h.root, h.rel FROM blocked_tags b CROSS JOIN work_terms h ON h.kind='tag' AND h.name=b.name WHERE b.user_id=?
	UNION SELECT h.root, h.rel FROM blocked_tags b CROSS JOIN work_terms h ON h.kind='tag' AND h.alt=b.name WHERE b.user_id=?
	UNION SELECT h.root, h.rel FROM blocked_tags b CROSS JOIN tags t ON t.name=b.name CROSS JOIN file_tags h ON h.tag_id=t.id WHERE b.user_id=?`

// blocked loads what the user's blocklist leaves out (nothing for uid 0).
func (d *Deps) blocked(uid int64) (blockSet, error) {
	out := blockSet{}
	if uid == 0 {
		return out, nil
	}
	rows, err := d.Store.DB.Query(blockedRows, uid, uid, uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var root, rel string
		if err := rows.Scan(&root, &rel); err != nil {
			return nil, err
		}
		out[pathKey(root, rel)] = true
	}
	return out, rows.Err()
}

// unblockInside takes the marks off the entries of a folder that is left out
// itself: whoever opened it wants to see what is in it.
func (d *Deps) unblockInside(uid int64, root, rel string, entries []Entry) error {
	some := false
	for _, e := range entries {
		some = some || e.Blocked
	}
	if !some {
		return nil
	}
	b, err := d.blocked(uid)
	if err != nil || !b.has(root, rel) {
		return err
	}
	for i := range entries {
		entries[i].Blocked = false
	}
	return nil
}

func (s *server) blockedNames(uid int64) ([]string, error) {
	out := []string{}
	rows, err := s.Store.DB.Query(`SELECT name FROM blocked_tags WHERE user_id=? ORDER BY name`, uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (s *server) writeBlocked(w http.ResponseWriter, uid int64) {
	names, err := s.blockedNames(uid)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tags": names})
}

func (s *server) getBlocked(w http.ResponseWriter, r *http.Request) { s.writeBlocked(w, userID(r)) }

// putBlocked puts one tag on the user's blocklist or takes it off, and
// answers with the list.
func (s *server) putBlocked(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	var in struct {
		Tag     string `json:"tag"`
		Blocked bool   `json:"blocked"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	tag := strings.Join(strings.Fields(in.Tag), " ")
	if tag == "" || utf8.RuneCountInString(tag) > 200 {
		writeErr(w, http.StatusBadRequest, "name a tag")
		return
	}
	var err error
	if in.Blocked {
		var n int
		if err = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM blocked_tags WHERE user_id=?`, uid).Scan(&n); err == nil && n >= maxBlocked {
			writeErr(w, http.StatusBadRequest, "the list is full")
			return
		}
		if err == nil {
			_, err = s.Store.DB.Exec(`INSERT OR IGNORE INTO blocked_tags(user_id, name) VALUES(?,?)`, uid, tag)
		}
	} else {
		_, err = s.Store.DB.Exec(`DELETE FROM blocked_tags WHERE user_id=? AND name=?`, uid, tag)
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	s.writeBlocked(w, uid)
}
