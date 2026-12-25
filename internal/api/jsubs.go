package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/jsubs"
	"github.com/davidho/media-explorer/internal/media"
)

// ---- subtitles of JAV videos from the web (see jsubs) ----

const javWait = 4 * time.Minute // some twenty requests, some seconds apart

func (s *server) registerJAVSubs(in *http.ServeMux) {
	in.Handle("GET /api/subs/jav", s.adminOnly(s.getJAVSubs))
	in.Handle("PUT /api/subs/jav", s.adminOnly(s.putJAVSubs))
	in.Handle("POST /api/subs/jav", s.adminOnly(s.lookJAVSubs))
}

// javHas is what the worker asks: whether a video has subtitles of any kind but
// those it found itself.
func (s *server) javHas(f index.FileRow) (bool, error) {
	if _, off := s.offlineVolume(f.Root, f.Rel); off { // looked for once its drive is back
		return true, nil
	}
	return s.hasSubsBut(map[string][2][]index.FileRow{}, f, true)
}

func (s *server) getJAVSubs(w http.ResponseWriter, r *http.Request) {
	if s.JAVSubs == nil {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	st, err := s.JAVSubs.State(r.Context())
	if err != nil {
		if r.Context().Err() == nil {
			internalErr(w, "subtitles from the web", err)
		}
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *server) putJAVSubs(w http.ResponseWriter, r *http.Request) {
	if s.JAVSubs == nil {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	var in struct {
		On bool `json:"on"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	if err := s.JAVSubs.Turn(in.On); err != nil {
		internalErr(w, "subtitles from the web", err)
		return
	}
	s.getJAVSubs(w, r)
}

// lookJAVSubs looks for the subtitles of one video now.
func (s *server) lookJAVSubs(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path string `json:"path"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	_, f, ok := s.subMedia(w, in.Path)
	if !ok {
		return
	}
	if s.JAVSubs == nil || f.Kind != media.KindVideo {
		writeErr(w, http.StatusBadRequest, "Choose a video.")
		return
	}
	code, err := s.JAVSubs.Code(f)
	if err != nil {
		internalErr(w, "subtitles from the web", err)
		return
	}
	if code == "" {
		writeErr(w, http.StatusNotFound, "This video has no JAV code in its name.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), javWait)
	defer cancel()
	id, err := s.JAVSubs.Look(ctx, f, code)
	switch {
	case r.Context().Err() != nil:
	case errors.Is(err, jsubs.ErrNone):
		writeErr(w, http.StatusNotFound, err.Error())
	case errors.Is(err, jsubs.ErrRefused), errors.Is(err, context.DeadlineExceeded):
		writeErr(w, http.StatusBadGateway, jsubs.ErrRefused.Error())
	case err != nil:
		internalErr(w, "subtitles from the web", err)
	default:
		writeJSON(w, http.StatusOK, map[string]string{"id": "a" + strconv.FormatInt(id, 10)})
	}
}
