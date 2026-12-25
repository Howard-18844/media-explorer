package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"

	"github.com/davidho/media-explorer/internal/auth"
	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/media"
	"github.com/davidho/media-explorer/internal/pathsafe"
)

type lsResponse struct {
	Path    string  `json:"path"`
	Entries []Entry `json:"entries"`
	// Series is "on" when this folder is shown as a series, "off" when someone
	// chose folders instead.
	Series string `json:"series,omitempty"`
	// Truncated: there are more files below than are listed.
	Truncated bool `json:"truncated,omitempty"`
}

// resolveDir maps a client path to a root and rel, verifying that a non-root
// path is an indexed directory. On failure it returns an HTTP status.
func (s *server) resolveDir(p string) (root config.Root, rel string, code int, msg string) {
	root, rel, err := s.Roots.Split(p)
	switch {
	case errors.Is(err, pathsafe.ErrOutsideRoot):
		return root, "", http.StatusBadRequest, "invalid path"
	case errors.Is(err, pathsafe.ErrUnknownRoot):
		if p == "" {
			return root, "", http.StatusBadRequest, "path is required"
		}
		return root, "", http.StatusNotFound, "not found"
	case err != nil:
		return root, "", http.StatusBadRequest, "invalid path"
	}
	if rel == "" {
		return root, "", 0, ""
	}
	row, err := s.Store.Lookup(root.Name, rel)
	if errors.Is(err, sql.ErrNoRows) {
		return root, "", http.StatusNotFound, "not found"
	}
	if err != nil {
		return root, "", http.StatusInternalServerError, "internal error"
	}
	if !row.IsDir {
		return root, "", http.StatusBadRequest, "not a directory"
	}
	return root, rel, 0, ""
}

func join(root, rel string) string {
	if rel == "" {
		return root
	}
	return root + "/" + rel
}

func (s *server) roots(w http.ResponseWriter, r *http.Request) {
	out := []map[string]string{}
	u, _ := auth.UserFrom(r.Context())
	for _, rt := range s.Roots.List() {
		m := map[string]string{"name": rt.Name}
		if u.IsAdmin { // where it really is on the server's disks
			if m["path"] = rt.Shown; rt.Shown == "" {
				m["path"] = rt.Path
			}
		}
		out = append(out, m)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) tree(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	type node struct {
		Name        string `json:"name"`
		Path        string `json:"path"`
		HasChildren bool   `json:"hasChildren"`
		Drive       bool   `json:"drive,omitempty"`  // a volume of a removable root
		Online      *bool  `json:"online,omitempty"` // drives only
	}
	out := []node{}
	if p == "" { // top level: the roots themselves
		for _, rt := range s.Roots.List() {
			var has bool
			err := s.Store.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM files WHERE root=? AND parent_rel='' AND is_dir=1)`, rt.Name).Scan(&has)
			if err != nil {
				writeErr(w, http.StatusInternalServerError, "internal error")
				return
			}
			out = append(out, node{Name: rt.Name, Path: rt.Name, HasChildren: has})
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	root, rel, code, msg := s.resolveDir(p)
	if code != 0 {
		writeErr(w, code, msg)
		return
	}
	rows, err := s.Store.DB.Query(`SELECT f.name, f.rel,
			EXISTS(SELECT 1 FROM files c WHERE c.root=f.root AND c.parent_rel=f.rel AND c.is_dir=1)
		FROM files f WHERE f.root=? AND f.parent_rel=? AND f.is_dir=1`, root.Name, rel)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	defer rows.Close()
	for rows.Next() {
		var n node
		var crel string
		if err := rows.Scan(&n.Name, &crel, &n.HasChildren); err != nil {
			writeErr(w, http.StatusInternalServerError, "internal error")
			return
		}
		n.Path = join(root.Name, crel)
		if root.Removable && rel == "" && !strings.HasPrefix(n.Name, ".") { // hidden folders are not volumes
			on := s.online(root.Name, n.Name)
			n.Drive, n.Online = true, &on
		}
		out = append(out, n)
	}
	if rows.Err() != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	sort.SliceStable(out, func(i, j int) bool { return media.NaturalLess(out[i].Name, out[j].Name) })
	writeJSON(w, http.StatusOK, out)
}

func lessBy(sortKey string, a, b index.FileRow) (less, tie bool) {
	switch sortKey {
	case "size":
		return a.Size < b.Size, a.Size == b.Size
	case "mtime":
		return a.MTime < b.MTime, a.MTime == b.MTime
	case "kind":
		return a.Kind < b.Kind, a.Kind == b.Kind
	case "added":
		return a.AddedAt < b.AddedAt, a.AddedAt == b.AddedAt
	case "duration":
		return a.DurationMs < b.DurationMs, a.DurationMs == b.DurationMs
	case "resolution":
		pa, pb := int64(a.Width)*int64(a.Height), int64(b.Width)*int64(b.Height)
		return pa < pb, pa == pb
	}
	return media.NaturalLess(a.Name, b.Name), false
}

// validSort reports whether key is a sort key of /api/ls and library views.
func validSort(key string) bool {
	switch key {
	case "name", "size", "mtime", "kind", "added", "duration", "resolution", "count", "tags":
		return true
	}
	return false
}

// sortRows sorts rows by sortKey, ties name-ascending; with dirsFirst,
// directories come before files. l supplies child counts and tags for the
// "count" and "tags" keys. Tags sort by first tag, untagged rows last in
// either order.
func sortRows(rows []index.FileRow, sortKey string, desc, dirsFirst bool, l *listing) {
	var tagOf map[int64]string
	if sortKey == "tags" {
		tagOf = make(map[int64]string, len(rows))
		for _, f := range rows {
			if t := l.firstTag(f); t != "" {
				tagOf[f.ID] = strings.ToLower(t)
			}
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if dirsFirst && a.IsDir != b.IsDir {
			return a.IsDir
		}
		var less, tie bool
		switch sortKey {
		case "count":
			ca, cb := l.count[a.ID], l.count[b.ID]
			less, tie = ca < cb, ca == cb
		case "tags":
			ta, tb := tagOf[a.ID], tagOf[b.ID]
			if (ta == "") != (tb == "") {
				return tb == "" // untagged last, whatever the order
			}
			less, tie = ta < tb, ta == tb
		default:
			less, tie = lessBy(sortKey, a, b)
		}
		if tie {
			return media.NaturalLess(a.Name, b.Name) // ties always name-ascending
		}
		if sortKey == "name" {
			if desc {
				return media.NaturalLess(b.Name, a.Name)
			}
			return less
		}
		if desc {
			return !less
		}
		return less
	})
}

func (s *server) ls(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	sortKey, order := q.Get("sort"), q.Get("order")
	if sortKey == "" {
		sortKey = "name"
	}
	if order == "" {
		order = "asc"
	}
	if !validSort(sortKey) {
		writeErr(w, http.StatusBadRequest, "invalid sort")
		return
	}
	if order != "asc" && order != "desc" {
		writeErr(w, http.StatusBadRequest, "invalid order")
		return
	}
	p := q.Get("path")
	root, rel, code, msg := s.resolveDir(p)
	if code != 0 {
		writeErr(w, code, msg)
		return
	}
	if vol, off := s.offlineVolume(root.Name, rel); off {
		writeOffline(w, vol)
		return
	}
	rows, err := s.Store.Children(root.Name, rel)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	entries, err := buildEntries(s.Deps, userID(r), rows, sortSpec{Key: sortKey, Desc: order == "desc", DirsFirst: true})
	if err == nil {
		err = s.unblockInside(userID(r), root.Name, rel, entries)
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	state := ""
	if rel != "" {
		row, err := s.Store.Lookup(root.Name, rel)
		if err == nil {
			state, err = s.seriesState(row)
		}
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "internal error")
			return
		}
	}
	writeJSON(w, http.StatusOK, lsResponse{Path: p, Entries: entries, Series: state})
}

// ---- settings ----

// UserSettings are the per-user UI preferences.
type UserSettings struct {
	HoverSound   bool    `json:"hoverSound"`
	HoverDelayMs int     `json:"hoverDelayMs"`
	HoverVolume  float64 `json:"hoverVolume"`
	TileSize     int     `json:"tileSize"`
	View         string  `json:"view"`
	AudioLang    string  `json:"audioLang,omitempty"` // of the sound track chosen last
	TagLang      string  `json:"tagLang"`             // the names of tags: zh, en or ja
}

func defaultSettings() UserSettings {
	return UserSettings{HoverSound: false, HoverDelayMs: 300, HoverVolume: 0.6, TileSize: 160, View: "grid", TagLang: "zh"}
}

func (s *server) loadSettings(uid int64) (UserSettings, error) {
	st := defaultSettings()
	rows, err := s.Store.DB.Query(`SELECT key, value FROM user_settings WHERE user_id=?`, uid)
	if err != nil {
		return st, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return st, err
		}
		// A malformed stored value falls back to the default.
		switch k {
		case "hoverSound":
			_ = json.Unmarshal([]byte(v), &st.HoverSound)
		case "hoverDelayMs":
			_ = json.Unmarshal([]byte(v), &st.HoverDelayMs)
		case "hoverVolume":
			_ = json.Unmarshal([]byte(v), &st.HoverVolume)
		case "tileSize":
			_ = json.Unmarshal([]byte(v), &st.TileSize)
		case "view":
			_ = json.Unmarshal([]byte(v), &st.View)
		case "tagLang":
			_ = json.Unmarshal([]byte(v), &st.TagLang)
		case audioLangKey:
			_ = json.Unmarshal([]byte(v), &st.AudioLang)
		}
	}
	return st, rows.Err()
}

func (s *server) getSettings(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFrom(r.Context())
	if !ok {
		writeErr(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	st, err := s.loadSettings(u.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *server) putSettings(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFrom(r.Context())
	if !ok {
		writeErr(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var in struct {
		HoverSound   *bool    `json:"hoverSound"`
		HoverDelayMs *int     `json:"hoverDelayMs"`
		HoverVolume  *float64 `json:"hoverVolume"`
		TileSize     *int     `json:"tileSize"`
		View         *string  `json:"view"`
		AudioLang    *string  `json:"audioLang"`
		TagLang      *string  `json:"tagLang"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	set := map[string]any{}
	if in.HoverSound != nil {
		set["hoverSound"] = *in.HoverSound
	}
	if v := in.HoverDelayMs; v != nil {
		if *v < 0 || *v > 2000 {
			writeErr(w, http.StatusBadRequest, "hoverDelayMs must be 0..2000")
			return
		}
		set["hoverDelayMs"] = *v
	}
	if v := in.HoverVolume; v != nil {
		if !(*v >= 0 && *v <= 1) {
			writeErr(w, http.StatusBadRequest, "hoverVolume must be 0..1")
			return
		}
		set["hoverVolume"] = *v
	}
	if v := in.TileSize; v != nil {
		if *v < 96 || *v > 384 {
			writeErr(w, http.StatusBadRequest, "tileSize must be 96..384")
			return
		}
		set["tileSize"] = *v
	}
	if v := in.View; v != nil {
		if *v != "grid" && *v != "details" {
			writeErr(w, http.StatusBadRequest, "view must be grid or details")
			return
		}
		set["view"] = *v
	}
	if v := in.TagLang; v != nil {
		if *v != "zh" && *v != "en" && *v != "ja" {
			writeErr(w, http.StatusBadRequest, "tagLang must be zh, en or ja")
			return
		}
		set["tagLang"] = *v
	}
	if v := in.AudioLang; v != nil {
		l := normLang(*v)
		if l != "" && !langCode.MatchString(l) {
			writeErr(w, http.StatusBadRequest, "audioLang must be a language code")
			return
		}
		set[audioLangKey] = l
	}
	tx, err := s.Store.DB.Begin()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	defer tx.Rollback()
	for k, v := range set {
		b, _ := json.Marshal(v)
		if _, err := tx.Exec(`INSERT INTO user_settings(user_id,key,value) VALUES(?,?,?)
			ON CONFLICT(user_id,key) DO UPDATE SET value=excluded.value`, u.ID, k, string(b)); err != nil {
			writeErr(w, http.StatusInternalServerError, "internal error")
			return
		}
	}
	if err := tx.Commit(); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	st, err := s.loadSettings(u.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, st)
}
