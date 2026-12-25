package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/davidho/media-explorer/internal/execx"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/media"
	"github.com/davidho/media-explorer/internal/thumbs"
)

// ---- a cover out of a video ----

const (
	framePreview = 960              // width of the picture shown while choosing
	frameWait    = 60 * time.Second // of one picture; a slow drive may have to wake
)

// frameVideo is the video a cover is taken from, writing the error itself.
func (s *server) frameVideo(w http.ResponseWriter, r *http.Request, p string) (index.FileRow, string, bool) {
	_, f, code, msg := s.resolveEntry(p)
	switch {
	case code != 0:
		writeErr(w, code, msg)
		return f, "", false
	case f.IsDir || f.Kind != media.KindVideo:
		writeErr(w, http.StatusBadRequest, "Choose a video.")
		return f, "", false
	}
	if vol, off := s.offlineVolume(f.Root, f.Rel); off {
		writeOffline(w, vol)
		return f, "", false
	}
	if f.Broken != "" {
		writeErr(w, http.StatusBadRequest, "That file can't be read.")
		return f, "", false
	}
	abs, err := s.absPath(f)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not found")
		return f, "", false
	}
	return s.probeNow(r.Context(), f), abs, true
}

// frameOf is the picture of a video at a time (ms), as JPEG.
func (s *server) frameOf(ctx context.Context, f index.FileRow, abs string, at int64, width int) ([]byte, error) {
	if s.Gen == nil || s.Gen.R == nil {
		return nil, thumbs.ErrNoFrame
	}
	ctx, cancel := context.WithTimeout(execx.Urgent(ctx), frameWait)
	defer cancel()
	// Two at a time: moving the slider asks for many, each calling the last off.
	select {
	case s.frameSem <- struct{}{}:
		defer func() { <-s.frameSem }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	dir, err := os.MkdirTemp("", "me-frame-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	out := filepath.Join(dir, "f.jpg")
	hdr := ""
	if t := s.transfer(ctx, f.ID, f.MTime, abs); t == transferPQ || t == transferHLG {
		hdr = swFilter(transcodeOpts{HDR: true})
	}
	at = max(0, at)
	err = s.Gen.Frame(ctx, abs, at, width, hdr, out)
	if err != nil && hdr != "" && !errors.Is(err, thumbs.ErrNoFrame) && ctx.Err() == nil { // an ffmpeg without zscale
		hdr = ""
		err = s.Gen.Frame(ctx, abs, at, width, hdr, out)
	}
	// The length is often a little more than the last picture.
	for back := int64(500); errors.Is(err, thumbs.ErrNoFrame) && back <= 4000 && at > 0 && ctx.Err() == nil; back *= 2 {
		err = s.Gen.Frame(ctx, abs, max(0, at-back), width, hdr, out)
	}
	if err != nil {
		return nil, err
	}
	return os.ReadFile(out)
}

func frameErr(w http.ResponseWriter, r *http.Request, err error) {
	if r.Context().Err() != nil {
		return // moved on
	}
	slog.Warn("a picture of a video", "err", err)
	writeErr(w, http.StatusUnprocessableEntity, "No picture could be taken there. Try another place in the video.")
}

// coverFrame shows the picture of a video at a time, to choose it by.
func (s *server) coverFrame(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	at, err := strconv.ParseInt(q.Get("at"), 10, 64)
	if err != nil || at < 0 {
		writeErr(w, http.StatusBadRequest, "at must be a time in ms")
		return
	}
	f, abs, ok := s.frameVideo(w, r, q.Get("file"))
	if !ok {
		return
	}
	b, err := s.frameOf(r.Context(), f, abs, at, framePreview)
	if err != nil {
		frameErr(w, r, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "image/jpeg")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "private, max-age=600")
	w.Write(b)
}

// coverFrameBest answers with the time of a picture that makes a good cover.
func (s *server) coverFrameBest(w http.ResponseWriter, r *http.Request) {
	f, abs, ok := s.frameVideo(w, r, r.URL.Query().Get("file"))
	if !ok {
		return
	}
	if s.Gen == nil || s.Gen.R == nil {
		frameErr(w, r, thumbs.ErrNoFrame)
		return
	}
	ctx, cancel := context.WithTimeout(execx.Urgent(r.Context()), 2*frameWait)
	defer cancel()
	at, err := s.Gen.BestFrame(ctx, abs, f.DurationMs)
	if err != nil {
		frameErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"at": at, "durationMs": f.DurationMs})
}
