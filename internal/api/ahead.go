package api

import (
	"log/slog"
	"net/http"
)

// Pictures made before anybody asks for them (see thumbs.Ahead). Everybody may
// see whether they are, an admin changes it.

func (s *server) registerAhead(in *http.ServeMux) {
	in.HandleFunc("GET /api/ahead", s.getAhead)
	in.Handle("PUT /api/ahead", s.Auth.RequireAdmin(http.HandlerFunc(s.putAhead)))
}

func (s *server) getAhead(w http.ResponseWriter, r *http.Request) {
	if s.Ahead == nil {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	st, err := s.Ahead.State(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	if s.limited != 0 { // it is of the whole library
		st.Left, st.All = 0, 0
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *server) putAhead(w http.ResponseWriter, r *http.Request) {
	if s.Ahead == nil {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	var in struct {
		On bool `json:"on"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	if err := s.Ahead.Turn(r.Context(), in.On); err != nil {
		slog.Warn("pictures ahead", "err", err)
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	s.getAhead(w, r)
}
