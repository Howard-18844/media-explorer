package api

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/fileops"
	"github.com/davidho/media-explorer/internal/volumes"
)

// ---- uploading files into a folder, in pieces (admins) ----

func (s *server) registerUpload(admin func(string, http.HandlerFunc)) {
	if s.Files != nil && s.DataDir != "" {
		s.Files.KeepUploads(fileops.UploadsFile(s.DataDir))
	}
	admin("POST /api/upload", s.uploadBegin)
	admin("GET /api/upload/{id}", s.uploadOffset)
	admin("PUT /api/upload/{id}", s.uploadPiece)
	admin("POST /api/upload/{id}/finish", s.uploadFinish)
	admin("DELETE /api/upload/{id}", s.uploadCancel)
}

// uploadStall is how long a piece may bring nothing; a variable for tests.
var uploadStall = time.Minute

// uploadErr answers for an upload that can't go on. The page tries again after
// 503 and 409, and gives up otherwise (5xx apart).
func uploadErr(w http.ResponseWriter, err error) {
	var at *fileops.OffsetError
	var no fileops.Refusal
	switch {
	case errors.As(err, &at):
		writeJSON(w, http.StatusConflict, map[string]any{"error": "offset", "offset": at.Offset})
	case errors.Is(err, fileops.ErrNoUpload):
		writeErr(w, http.StatusNotFound, err.Error())
	case errors.Is(err, fileops.ErrOffline):
		writeErr(w, http.StatusConflict, "offline")
	case errors.Is(err, fileops.ErrTooBig):
		writeErr(w, http.StatusRequestEntityTooLarge, err.Error())
	case errors.Is(err, fileops.ErrBusy), errors.Is(err, fileops.ErrTorn), errors.Is(err, fileops.ErrDamaged):
		writeErr(w, http.StatusServiceUnavailable, err.Error())
	case errors.Is(err, fileops.ErrDiskFull), errors.Is(err, fileops.ErrNoSpace):
		writeErr(w, http.StatusInsufficientStorage, err.Error())
	case errors.As(err, &no):
		writeErr(w, http.StatusBadRequest, string(no))
	case fileops.Lasting(err):
		writeErr(w, http.StatusForbidden, fileops.Explain(err))
	default:
		writeErr(w, http.StatusInternalServerError, fileops.Explain(err))
	}
}

// freeOn is what the drive that holds rel has room for, 0 when not known.
func (s *server) freeOn(root config.Root, rel string) uint64 {
	if s.Vols == nil {
		return 0
	}
	name := volumes.VolumeOf(root, rel)
	for _, v := range s.Vols.List() {
		if v.Root == root.Name && v.Name == name {
			return v.Free
		}
	}
	return 0
}

func (s *server) uploadBegin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path     string `json:"path"` // the folder
		Name     string `json:"name"`
		Size     int64  `json:"size"`
		Modified int64  `json:"modified"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	root, rel, code, msg := s.resolveDir(in.Path)
	if code != 0 {
		writeErr(w, code, msg)
		return
	}
	id, offset, err := s.Files.BeginUpload(userID(r), root, rel, in.Name, in.Size, in.Modified, s.freeOn(root, rel))
	if err != nil {
		uploadErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "offset": offset})
}

func (s *server) uploadOffset(w http.ResponseWriter, r *http.Request) {
	offset, err := s.Files.UploadOffset(userID(r), r.PathValue("id"))
	if err != nil {
		uploadErr(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"offset": offset})
}

// pieceBody gives each read of a body a while of its own, until the piece is
// called off.
type pieceBody struct {
	io.ReadCloser
	rc  *http.ResponseController
	off *atomic.Bool
}

func (s pieceBody) Read(p []byte) (int, error) {
	_ = s.rc.SetReadDeadline(time.Now().Add(uploadStall))
	// Looked at after: calling off must not be undone by the line above.
	if s.off.Load() {
		_ = s.rc.SetReadDeadline(time.Unix(1, 0))
		return 0, os.ErrDeadlineExceeded
	}
	return s.ReadCloser.Read(p)
}

func (s *server) uploadPiece(w http.ResponseWriter, r *http.Request) {
	offset, err := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	if err != nil || offset < 0 {
		writeErr(w, http.StatusBadRequest, "offset is missing")
		return
	}
	sum, err := strconv.ParseUint(r.URL.Query().Get("crc"), 16, 32)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "crc is missing")
		return
	}
	if r.ContentLength > fileops.MaxPiece {
		writeErr(w, http.StatusRequestEntityTooLarge, "request body too large")
		return
	}
	rc := http.NewResponseController(w)
	body := pieceBody{http.MaxBytesReader(w, r.Body, fileops.MaxPiece), rc, &atomic.Bool{}}
	ctx, cancel := context.WithCancel(r.Context()) // ends the wait for a turn
	defer cancel()
	// A later piece of the same upload ends this one: its connection is gone.
	abort := func() {
		body.off.Store(true)
		cancel()
		_ = rc.SetReadDeadline(time.Unix(1, 0))
	}
	now, err := s.Files.WriteUpload(ctx, userID(r), r.PathValue("id"), offset, uint32(sum), body, abort)
	if err != nil {
		uploadErr(w, err) // the deadline stays: nothing more is waited for
		return
	}
	_ = rc.SetReadDeadline(time.Time{})
	writeJSON(w, http.StatusOK, map[string]any{"offset": now})
}

func (s *server) uploadFinish(w http.ResponseWriter, r *http.Request) {
	up, err := s.Files.FinishUpload(userID(r), r.PathValue("id"))
	if err != nil {
		uploadErr(w, err)
		return
	}
	about(r, up.Path)
	// As a saved cover: the watcher finds it too, but perhaps much later.
	if s.Rescan != nil {
		done := make(chan error, 1)
		go func() { done <- s.Rescan(context.WithoutCancel(r.Context()), up.Root, up.Dir) }()
		select {
		case err := <-done:
			if err != nil {
				slog.Warn("indexing an uploaded file", "err", err)
			}
		case <-time.After(saveWait):
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"path": up.Path})
}

func (s *server) uploadCancel(w http.ResponseWriter, r *http.Request) {
	if err := s.Files.CancelUpload(userID(r), r.PathValue("id")); err != nil {
		uploadErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
