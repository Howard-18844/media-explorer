package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/davidho/media-explorer/internal/auth"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/loudness"
	"github.com/davidho/media-explorer/internal/pathsafe"
)

// ---- sound: settings that follow the user, and how loud a work is ----

func (s *server) registerSound(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/sound", s.getSound)
	mux.HandleFunc("PUT /api/sound", s.putSound)
	mux.HandleFunc("GET /api/loudness", s.getLoudness)
	mux.HandleFunc("GET /api/silences", s.getSilences) // silence.go
}

// soundParts are the parts of the sound settings and the JSON each one is
// written as. web/src/lib/soundSettings.ts describes what is inside; the
// player checks every number again when it reads them.
var soundParts = map[string]byte{
	"skip": '{', "volumeCap": '0', "balanceDb": '0', "eq": '{', "subs": '{', "match": '{', "hearing": '{', "loops": '{', "silence": '{',
}

const (
	soundKey = "sound"
	soundMax = 64 << 10 // all parts of a user together
)

type soundReply struct {
	User  string                     `json:"user"` // whose settings: a browser keeps a copy and may be shared
	Sound map[string]json.RawMessage `json:"sound"`
}

type queryer interface {
	QueryRow(query string, args ...any) *sql.Row
}

func loadSound(q queryer, uid int64) (map[string]json.RawMessage, error) {
	var v string
	err := q.QueryRow(`SELECT value FROM user_settings WHERE user_id=? AND key=?`, uid, soundKey).Scan(&v)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	out := map[string]json.RawMessage{}
	if v != "" && json.Unmarshal([]byte(v), &out) != nil || out == nil {
		out = map[string]json.RawMessage{} // malformed: start over
	}
	return out, nil
}

func (s *server) getSound(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFrom(r.Context())
	if !ok {
		writeErr(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	m, err := loadSound(s.Store.DB, u.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, soundReply{User: u.Username, Sound: m})
}

// putSound replaces the parts that are sent and leaves the others alone, so
// two devices changing different things don't undo each other. null removes a
// part.
func (s *server) putSound(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFrom(r.Context())
	if !ok {
		writeErr(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var in map[string]json.RawMessage
	if !decodeBody(w, r, &in, true) {
		return
	}
	for k, v := range in {
		want, known := soundParts[k]
		if !known {
			writeErr(w, http.StatusBadRequest, "unknown sound setting "+k)
			return
		}
		if got := jsonKind(v); got != want && got != 'n' {
			writeErr(w, http.StatusBadRequest, "wrong kind of value for "+k)
			return
		}
	}
	tx, err := s.Store.DB.Begin()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	defer tx.Rollback()
	m, err := loadSound(tx, u.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	for k, v := range in {
		if jsonKind(v) == 'n' {
			delete(m, k)
		} else {
			m[k] = v
		}
	}
	b, err := json.Marshal(m)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if len(b) > soundMax {
		writeErr(w, http.StatusRequestEntityTooLarge, "too many sound settings")
		return
	}
	_, err = tx.Exec(`INSERT INTO user_settings(user_id,key,value) VALUES(?,?,?)
		ON CONFLICT(user_id,key) DO UPDATE SET value=excluded.value`, u.ID, soundKey, string(b))
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	if _, changed := in["match"]; changed {
		s.kickLoudness(r.Context())
	}
	writeJSON(w, http.StatusOK, soundReply{User: u.Username, Sound: m})
}

// jsonKind is '{', '0' for a number, 'n' for null, or 0 for anything else.
func jsonKind(v json.RawMessage) byte {
	v = bytes.TrimSpace(v)
	switch {
	case len(v) == 0 || string(v) == "null":
		return 'n'
	case v[0] == '{':
		return '{'
	case v[0] == '-' || v[0] >= '0' && v[0] <= '9':
		return '0'
	}
	return 0
}

func (s *server) meter() *loudness.Meter {
	m := &loudness.Meter{Store: s.Store, Roots: s.Roots, Q: s.Q}
	if s.Vols != nil {
		m.Live = s.Vols
	}
	m.Resting = func(f index.FileRow) bool {
		root, _, err := s.Roots.Split(f.Root)
		return err == nil && s.Power.Asleep(s.Power.DiskOf(root, f.Rel))
	}
	return m
}

func (s *server) kickLoudness(ctx context.Context) {
	if err := s.meter().Kick(ctx); err != nil {
		slog.Warn("could not queue measuring the loudness", "err", err)
	}
}

// getLoudness answers how loud the work holding ?path= is. Asked for a file
// (it is about to play), what is missing is measured once the app is idle.
func (s *server) getLoudness(w http.ResponseWriter, r *http.Request) {
	root, rel, err := s.Roots.Split(r.URL.Query().Get("path"))
	switch {
	case errors.Is(err, pathsafe.ErrUnknownRoot) && r.URL.Query().Get("path") != "":
		writeErr(w, http.StatusNotFound, "not found")
		return
	case err != nil || rel == "":
		writeErr(w, http.StatusBadRequest, "invalid path")
		return
	}
	f, err := s.Store.Lookup(root.Name, rel)
	if errors.Is(err, sql.ErrNoRows) {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	if !f.IsDir && !isPlayable(f) {
		writeErr(w, http.StatusBadRequest, "not an audio or video file")
		return
	}
	if vol, off := s.offlineVolume(f.Root, f.Rel); off {
		writeOffline(w, vol)
		return
	}
	work, err := s.meter().Of(r.Context(), f, !f.IsDir)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, work)
}
