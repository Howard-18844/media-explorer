package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"
	"unicode/utf8"

	"github.com/davidho/media-explorer/internal/recommend"
	"github.com/davidho/media-explorer/internal/works"
)

// ---- "What should I play?" ----

const (
	verdictWeight = 2.0
	maxAnswers    = 10
	maxAnswerText = 200 // characters in one string of an answer
	maxPickTerms  = 30  // tags in one answer, terms in one log line
)

func (s *server) registerPick(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/pick", s.pick)
	mux.HandleFunc("POST /api/pick/feedback", s.pickFeedback)
	mux.Handle("GET /api/pick/export", s.Auth.RequireAdmin(http.HandlerFunc(s.pickExport)))
}

// picksRotateAt is how big the log gets before it becomes the one older file;
// a variable so tests can shrink it.
var picksRotateAt int64 = 20 << 20

// badAnswers names what is too much in answers, which are kept in the log.
func badAnswers(answers []recommend.Answer) string {
	if len(answers) > maxAnswers {
		return "too many answers"
	}
	for _, a := range answers {
		if len(a.Tags) > maxPickTerms {
			return "too many tags"
		}
		for _, v := range append([]string{a.Q, a.A}, a.Tags...) {
			if utf8.RuneCountInString(v) > maxAnswerText {
				return "an answer is too long"
			}
		}
	}
	return ""
}

func (s *server) olderPickLog() string { return filepath.Join(s.DataDir, "feedback", "picks.1.jsonl") }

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
	if msg := badAnswers(in.Answers); msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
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
		var keys []works.Key
		for _, l := range q.Examples {
			for _, k := range l {
				keys = append(keys, at[k])
			}
		}
		entries, err := s.entriesOf(uid, keys)
		if err != nil {
			return nil, err
		}
		examples := make([][]Entry, len(q.Choices)) // in the order of the choices
		for i, l := range q.Examples {
			examples[i] = []Entry{}
			for _, k := range l {
				if e, ok := entries[at[k]]; ok {
					examples[i] = append(examples[i], e)
				}
			}
		}
		return map[string]any{"question": q, "examples": examples}, nil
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
	if msg := badAnswers(in.Answers); msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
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
		"answers": in.Answers, "code": work.Code, "terms": terms[:min(len(terms), maxPickTerms)], "good": in.Good}); err != nil {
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
	if st, err := os.Stat(s.pickLog()); err == nil && st.Size() >= picksRotateAt {
		// An export reading it can keep it from moving (Windows): try again next time.
		if err := os.Rename(s.pickLog(), s.olderPickLog()); err != nil {
			slog.Warn("rotating the picks log", "err", err)
		}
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

// pickExport streams the older log and then the current one, as far as each
// went when asked, without holding up new lines for a slow client.
func (s *server) pickExport(w http.ResponseWriter, r *http.Request) {
	var parts []io.Reader
	if s.DataDir != "" {
		s.pickMu.Lock()
		var err error
		for _, p := range []string{s.olderPickLog(), s.pickLog()} {
			var f *os.File
			var st os.FileInfo
			if f, err = os.Open(p); os.IsNotExist(err) {
				err = nil
				continue
			} else if err != nil {
				break
			}
			defer f.Close()
			if st, err = f.Stat(); err != nil {
				break
			}
			parts = append(parts, io.LimitReader(f, st.Size()))
		}
		s.pickMu.Unlock()
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "internal error")
			return
		}
	}
	w.Header().Set("Content-Type", "application/jsonl")
	w.Header().Set("Content-Disposition", `attachment; filename="picks.jsonl"`)
	_, _ = io.Copy(w, io.MultiReader(parts...))
}
