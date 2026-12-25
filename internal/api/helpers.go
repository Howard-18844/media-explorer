package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"strconv"

	"github.com/davidho/media-explorer/internal/helpers"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/media"
)

// ---- helper copies (see package helpers) ----

func (s *server) registerHelpers(mux *http.ServeMux) {
	admin := func(h http.HandlerFunc) http.Handler { return s.Auth.RequireAdmin(h) }
	mux.HandleFunc("GET /api/helpers", s.getHelpers)
	mux.Handle("PUT /api/helpers", admin(s.putHelpers))
	mux.Handle("DELETE /api/helpers", admin(s.clearHelpers))
	mux.HandleFunc("GET /api/helpers/file/{id}", s.helperFile)
}

type helpersState struct {
	helpers.Settings
	UsedBytes int64 `json:"usedBytes"`
	Count     int   `json:"count"`
}

func (s *server) getHelpers(w http.ResponseWriter, r *http.Request) {
	if s.Helpers == nil {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	var out helpersState
	var err error
	if out.Settings, err = s.Helpers.Settings(); err == nil {
		if s.limited == 0 { // it is of the whole library
			out.UsedBytes, out.Count, err = s.Helpers.Used()
		}
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) putHelpers(w http.ResponseWriter, r *http.Request) {
	if s.Helpers == nil {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	var in helpers.Settings
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&in); err != nil || in.LimitGB < 1 || in.LimitGB > 100_000 {
		writeErr(w, http.StatusBadRequest, "the limit is 1 GB or more")
		return
	}
	if err := s.Helpers.SetSettings(r.Context(), in); err != nil {
		slog.Warn("helper copies", "err", err)
		writeErr(w, http.StatusInternalServerError, "could not save; a copy may be playing right now")
		return
	}
	s.getHelpers(w, r)
}

func (s *server) clearHelpers(w http.ResponseWriter, r *http.Request) {
	if s.Helpers == nil {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	if err := s.Helpers.Clear(); err != nil {
		slog.Warn("helper copies", "err", err)
		writeErr(w, http.StatusInternalServerError, "could not remove them all; one may be playing right now")
		return
	}
	s.getHelpers(w, r)
}

// helperURL notes that the video was opened, and answers where its copy plays
// from; "" when there is none. The copy made next is queued either way.
func (s *server) helperURL(r *http.Request, row index.FileRow, video string, hevc bool) string {
	if s.Helpers == nil || row.Kind != media.KindVideo {
		return ""
	}
	if err := s.Helpers.Opened(row); err != nil {
		slog.Warn("helper copies", "err", err)
	}
	// Looking for the next one goes through many videos: playing does not wait for it.
	go func(ctx context.Context) {
		if err := s.Helpers.Kick(ctx); err != nil {
			slog.Warn("helper copies", "err", err)
		}
	}(context.WithoutCancel(r.Context()))
	if _, ok := s.Helpers.Find(row); !ok || !videoOK(video, hevc) {
		return ""
	}
	// The version keeps the browser from mixing up two copies in its cache.
	return "/api/helpers/file/" + strconv.FormatInt(row.ID, 10) + "?k=" + strconv.FormatInt(row.MTime, 36)
}

// helperFile sends the copy of a video, in full or the range asked for. It is
// asked for by the video's own id, so the same things stand in the way.
func (s *server) helperFile(w http.ResponseWriter, r *http.Request) {
	row, ok := s.rowByID(w, r)
	if !ok {
		return
	}
	if vol, off := s.offlineVolume(row.Root, row.Rel); off {
		writeOffline(w, vol)
		return
	}
	// A root that was taken out of the settings shows nothing, copies included.
	if _, _, err := s.Roots.Split(row.Root); err != nil {
		writeErr(w, http.StatusForbidden, "forbidden")
		return
	}
	var p string
	if s.Helpers != nil {
		p, ok = s.Helpers.Find(row)
	}
	if s.Helpers == nil || !ok {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	f, err := os.Open(p)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	w.Header().Set("Content-Type", helpers.ContentType(p))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, "", st.ModTime(), f)
}
