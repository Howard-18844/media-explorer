package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/davidho/media-explorer/internal/recommend"
	"github.com/davidho/media-explorer/internal/works"
)

// ---- "What should I play?" ----

const (
	verdictWeight = 2.0
	maxAnswers    = 12
)

func (s *server) registerPick(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/pick", s.pick)
	mux.HandleFunc("POST /api/pick/feedback", s.pickFeedback)
	mux.Handle("GET /api/pick/export", s.Auth.RequireAdmin(http.HandlerFunc(s.pickExport)))
}

func (s *server) pickLog() string { return filepath.Join(s.DataDir, "feedback", "picks.jsonl") }

type picked struct {
	Entry Entry         `json:"entry"`
	Why   recommend.Why `json:"why"`
}

// pick answers with the next question, or with the works chosen. Nothing is
// kept: the page sends every answer each time, so going back is dropping one.
func (s *server) pick(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Answers []recommend.Answer `json:"answers"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	if len(in.Answers) > maxAnswers {
		writeErr(w, http.StatusBadRequest, "too many answers")
		return
	}
	out, err := s.choose(userID(r), in.Answers)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) choose(uid int64, answers []recommend.Answer) (map[string]any, error) {
	sh, err := s.loadOwned(uid)
	if err != nil {
		return nil, err
	}
	extra, err := s.feedback(uid)
	if err != nil {
		return nil, err
	}
	filter, err := s.homeFilter(uid)
	if err != nil {
		return nil, err
	}
	in := s.within(filter.Default)
	at := map[string]works.Key{}
	var keys []works.Key
	for _, x := range sh.works {
		if k, ok := s.copyOf(sh, x.Key, in); ok {
			if _, off := s.offlineVolume(k.Root, k.Rel); !off { // it is to be played now
				at[x.Key] = k
				keys = append(keys, k)
			}
		}
	}
	times, err := works.PlayTimes(s.Store.DB, works.Pairs(keys...))
	if err != nil {
		return nil, err
	}
	for i := range sh.works {
		sh.works[i].PlayMs = times[at[sh.works[i].Key]]
	}
	taste := recommend.Learn(sh.works, extra)
	ranked := recommend.Rank(sh.works, taste, recommend.Seed{User: uid, Day: time.Now()})
	here := ranked[:0]
	for _, p := range ranked {
		if _, ok := at[p.Work.Key]; ok {
			here = append(here, p)
		}
	}
	q, picks := recommend.Next(here, taste, answers)
	if q != nil {
		return map[string]any{"question": q}, nil
	}
	chosen := make([]works.Key, len(picks))
	for i, p := range picks {
		chosen[i] = at[p.Work.Key]
	}
	entries, err := s.entriesOf(uid, chosen)
	if err != nil {
		return nil, err
	}
	out := []picked{}
	for i, p := range picks {
		if e, ok := entries[chosen[i]]; ok {
			out = append(out, picked{e, p.Why})
		}
	}
	return map[string]any{"picks": out}, nil
}

// pickFeedback moves the taste by a verdict on a pick and writes it down, one
// line each, with the user as a number only.
func (s *server) pickFeedback(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path    string             `json:"path"`
		Good    bool               `json:"good"`
		Answers []recommend.Answer `json:"answers"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	if len(in.Answers) > maxAnswers {
		writeErr(w, http.StatusBadRequest, "too many answers")
		return
	}
	root, row, code, msg := s.resolveEntry(in.Path)
	if code != 0 {
		writeErr(w, code, msg)
		return
	}
	uid := userID(r)
	sh, err := s.loadOwned(uid)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	key := sh.workOf(root.Name, row.Rel)
	if key == "" {
		writeErr(w, http.StatusNotFound, "not a work")
		return
	}
	work := sh.works[sh.at[key]]
	by := verdictWeight
	if !in.Good {
		by = -by
	}
	terms := work.Terms()
	for _, t := range terms {
		if _, err = s.Store.DB.Exec(`INSERT INTO taste_terms(user_id, kind, name, weight) VALUES(?,?,?,?)
			ON CONFLICT(user_id, kind, name) DO UPDATE SET weight=weight+excluded.weight`, uid, t.Kind, t.Name, by); err != nil {
			writeErr(w, http.StatusInternalServerError, "internal error")
			return
		}
	}
	if err := s.logPick(map[string]any{"at": time.Now().UTC().Format(time.RFC3339), "user": uid,
		"answers": in.Answers, "code": work.Code, "terms": terms, "good": in.Good}); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) logPick(v any) error {
	if s.DataDir == "" { // nowhere to write
		return nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	s.pickMu.Lock()
	defer s.pickMu.Unlock()
	if err := os.MkdirAll(filepath.Dir(s.pickLog()), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(s.pickLog(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(append(b, '\n'))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

func (s *server) pickExport(w http.ResponseWriter, r *http.Request) {
	var b []byte
	if s.DataDir != "" {
		s.pickMu.Lock()
		var err error
		b, err = os.ReadFile(s.pickLog())
		s.pickMu.Unlock()
		if err != nil && !os.IsNotExist(err) {
			writeErr(w, http.StatusInternalServerError, "internal error")
			return
		}
	}
	w.Header().Set("Content-Type", "application/jsonl")
	w.Header().Set("Content-Disposition", `attachment; filename="picks.jsonl"`)
	w.Write(b)
}
