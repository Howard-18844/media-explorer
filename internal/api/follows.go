package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/davidho/media-explorer/internal/metadata"
	"github.com/davidho/media-explorer/internal/works"
)

// ---- followed voice actors and circles, and their new works on DLsite ----

const (
	maxFollows  = 100 // of one user
	newFound    = 14 * 24 * time.Hour
	newReleased = 30 * 24 * time.Hour
)

func (s *server) registerFollows(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/follows", s.getFollows)
	mux.HandleFunc("PUT /api/follows", s.putFollow)
	mux.HandleFunc("GET /api/releases", s.getReleases)
}

type follow struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

// followSeen leaves out, for a limited account, a name it followed that is on
// nothing it may see now. f is the follows row.
func (s *server) followSeen() string {
	if s.limited == 0 {
		return ""
	}
	return ` AND EXISTS(SELECT 1 FROM work_terms t WHERE t.kind=f.kind AND t.name=f.name)`
}

func (s *server) getFollows(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Store.DB.Query(`SELECT f.kind, f.name FROM follows f WHERE f.user_id=?`+s.followSeen()+
		` ORDER BY f.kind, f.name COLLATE NOCASE`, userID(r))
	if err != nil {
		internalErr(w, "follows", err)
		return
	}
	defer rows.Close()
	out := []follow{}
	for rows.Next() {
		var f follow
		if err := rows.Scan(&f.Kind, &f.Name); err != nil {
			internalErr(w, "follows", err)
			return
		}
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		internalErr(w, "follows", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"follows": out})
}

// putFollow follows or unfollows a name. Only a name on a work can be followed.
func (s *server) putFollow(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Kind string `json:"kind"`
		Name string `json:"name"`
		On   bool   `json:"on"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	if in.Kind != metadata.KindActor && in.Kind != metadata.KindMaker || in.Name == "" {
		writeErr(w, http.StatusBadRequest, "follow a voice actor or a circle")
		return
	}
	uid := userID(r)
	if !in.On {
		if _, err := s.Store.DB.Exec(`DELETE FROM follows WHERE user_id=? AND kind=? AND name=?`, uid, in.Kind, in.Name); err != nil {
			internalErr(w, "unfollowing", err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var known bool
	if err := s.Store.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM work_terms WHERE kind=? AND name=?)`, in.Kind, in.Name).Scan(&known); err != nil {
		internalErr(w, "following", err)
		return
	}
	if !known {
		writeErr(w, http.StatusNotFound, "no work has this name")
		return
	}
	// In one statement, so two at once can't pass the limit.
	res, err := s.Store.DB.Exec(`INSERT INTO follows(user_id, kind, name, added_at) SELECT ?1,?2,?3,?4
		WHERE (SELECT COUNT(*) FROM follows WHERE user_id=?1)<?5 ON CONFLICT DO NOTHING`,
		uid, in.Kind, in.Name, time.Now().UnixMilli(), maxFollows)
	if err != nil {
		internalErr(w, "following", err)
		return
	}
	var has bool
	if err := s.Store.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM follows WHERE user_id=? AND kind=? AND name=?)`, uid, in.Kind, in.Name).Scan(&has); err != nil {
		internalErr(w, "following", err)
		return
	}
	if !has {
		writeErr(w, http.StatusConflict, "you follow 100 names already")
		return
	}
	// Following what is followed already asks for nothing.
	if n, _ := res.RowsAffected(); n > 0 && s.Meta != nil {
		s.Meta.Followed()
	}
	w.WriteHeader(http.StatusNoContent)
}

type release struct {
	Code     string   `json:"code"`
	Title    string   `json:"title"`
	Circle   string   `json:"circle,omitempty"`
	Released string   `json:"released,omitempty"`
	Cover    string   `json:"cover,omitempty"`
	AllAges  bool     `json:"allAges"` // false: adult, or not known
	Names    []string `json:"names"`   // the followed ones it is listed for
	Owned    string   `json:"owned,omitempty"`
	Entry    *Entry   `json:"entry,omitempty"`
	New      bool     `json:"new"`
}

// getReleases lists the works of what this user follows, newest first.
func (s *server) getReleases(w http.ResponseWriter, r *http.Request) {
	out := []*release{}
	if s.Meta == nil {
		writeJSON(w, http.StatusOK, map[string]any{"releases": out, "note": metaOff})
		return
	}
	limit, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil || limit < 1 || limit > 200 {
		limit = 60
	}
	// The facts are of every work. A limited account gets those of works it can
	// see; else they would tell what else is here.
	facts := ""
	if s.limited != 0 {
		facts = ` AND EXISTS(SELECT 1 FROM works w WHERE w.code=r.code AND w.state='ok')`
	}
	rows, err := s.Store.DB.Query(`SELECT r.code, r.title, r.circle, r.released, r.cover, r.found_at, o.name, COALESCE(k.age,'')='all'
		FROM follows f JOIN release_of o ON o.kind=f.kind AND o.name=f.name JOIN releases r ON r.code=o.code
		LEFT JOIN work_facts k ON k.code=r.code`+facts+`
		WHERE f.user_id=?`+s.followSeen()+`
		ORDER BY r.released DESC, r.found_at DESC, length(r.code) DESC, r.code DESC, f.added_at`, userID(r))
	if err != nil {
		internalErr(w, "releases", err)
		return
	}
	defer rows.Close()
	byCode := map[string]*release{}
	now := time.Now()
	lately := now.Add(-newReleased).Format("2006-01-02")
	for rows.Next() {
		var x release
		var cover, name string
		var found int64
		if err := rows.Scan(&x.Code, &x.Title, &x.Circle, &x.Released, &cover, &found, &name, &x.AllAges); err != nil {
			internalErr(w, "releases", err)
			return
		}
		if had := byCode[x.Code]; had != nil {
			had.Names = append(had.Names, name)
			continue
		}
		if len(out) == limit {
			continue
		}
		if cover != "" {
			x.Cover = "/api/work/cover?p=" + url.QueryEscape(cover) + "&" + ratedParam(x.AllAges)
		}
		x.Names = []string{name}
		x.New = now.Sub(time.UnixMilli(found)) < newFound && x.Released >= lately // "" sorts before any day
		byCode[x.Code] = &x
		out = append(out, &x)
	}
	if err := rows.Err(); err != nil {
		internalErr(w, "releases", err)
		return
	}
	rows.Close()
	if err := s.ownedReleases(userID(r), byCode); err != nil {
		internalErr(w, "releases", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"releases": out})
}

// ownedReleases marks those that are here, preferring a copy that is online.
func (s *server) ownedReleases(uid int64, byCode map[string]*release) error {
	codes := make([]string, 0, len(byCode))
	for c := range byCode {
		codes = append(codes, c)
	}
	b, err := json.Marshal(codes)
	if err != nil {
		return err
	}
	rows, err := s.Store.DB.Query(`SELECT w.code, w.root, w.rel FROM works w JOIN files f ON f.root=w.root AND f.rel=w.rel
		WHERE w.state='ok' AND w.code IN (SELECT value FROM json_each(?)) ORDER BY w.root, w.rel`, string(b))
	if err != nil {
		return err
	}
	defer rows.Close()
	at := map[string]works.Key{}
	for rows.Next() {
		var code string
		var k works.Key
		if err := rows.Scan(&code, &k.Root, &k.Rel); err != nil {
			return err
		}
		if had, ok := at[code]; ok {
			if _, off := s.offlineVolume(had.Root, had.Rel); !off {
				continue
			}
		}
		at[code] = k
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	keys := make([]works.Key, 0, len(at))
	for _, k := range at {
		keys = append(keys, k)
	}
	entries, err := s.entriesOf(uid, keys)
	if err != nil {
		return err
	}
	for code, k := range at {
		x := byCode[code]
		x.Owned = join(k.Root, k.Rel)
		if e, ok := entries[k]; ok {
			x.Entry = &e
		}
	}
	return nil
}
