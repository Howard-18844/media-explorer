package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/davidho/media-explorer/internal/auth"
	"github.com/davidho/media-explorer/internal/events"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/media"
	"github.com/davidho/media-explorer/internal/thumbs"
	"github.com/davidho/media-explorer/internal/volumes"
)

const immutableCache = "private, max-age=31536000, immutable"

// mimeOverrides take precedence over the platform mime table.
var mimeOverrides = map[string]string{
	".mkv":  "video/x-matroska",
	".ts":   "video/mp2t",
	".m4v":  "video/mp4",
	".heic": "image/heic",
	".heif": "image/heif",
	".flac": "audio/flac",
	".m4a":  "audio/mp4",
	".srt":  "application/x-subrip",
	".vtt":  "text/vtt",
	".ass":  "text/plain; charset=utf-8",
	".ssa":  "text/plain; charset=utf-8",
	".pdf":  "application/pdf",
}

func contentType(name string) string {
	ext := strings.ToLower(path.Ext(name))
	if t, ok := mimeOverrides[ext]; ok {
		return t
	}
	if t := mime.TypeByExtension(ext); t != "" {
		return t
	}
	return "application/octet-stream"
}

// registerMedia adds the file/thumbnail/art/events routes. The mux is already
// behind the auth middleware.
func (s *server) registerMedia(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/file/{id}", s.file)
	mux.HandleFunc("POST /api/ticket/{id}", s.postTicket)
	mux.HandleFunc("POST /api/warm/{id}", s.warm)
	mux.HandleFunc("GET /api/thumb/{id}", s.thumb)
	mux.HandleFunc("GET /api/art/{id}", s.art)
	mux.HandleFunc("GET /api/sprite/{id}", s.sprite)
	mux.HandleFunc("GET /api/preview/{id}", s.preview)
	mux.HandleFunc("GET /api/seek/{id}", s.seekSheet)
	mux.HandleFunc("GET /api/events", s.events)
}

// rowByID loads the {id} row, writing the error response itself on failure.
func (s *server) rowByID(w http.ResponseWriter, r *http.Request) (index.FileRow, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return index.FileRow{}, false
	}
	return s.rowOf(w, id)
}

// rowOf loads row id, writing the error response itself on failure.
func (s *server) rowOf(w http.ResponseWriter, id int64) (index.FileRow, bool) {
	row, err := s.Store.Get(id)
	if errors.Is(err, sql.ErrNoRows) {
		writeErr(w, http.StatusNotFound, "not found")
		return row, false
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return row, false
	}
	return row, true
}

func (s *server) file(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return
	}
	s.serveFile(w, r, id)
}

// serveFile sends the original file id, in full or the range asked for.
func (s *server) serveFile(w http.ResponseWriter, r *http.Request, id int64) {
	row, ok := s.rowOf(w, id)
	if !ok {
		return
	}
	if row.IsDir {
		writeErr(w, http.StatusBadRequest, "is a directory")
		return
	}
	if vol, off := s.offlineVolume(row.Root, row.Rel); off {
		writeOffline(w, vol)
		return
	}
	f, st, code, msg := s.openRow(row)
	if code != 0 {
		writeErr(w, code, msg)
		return
	}
	defer f.Close()
	h := w.Header()
	h.Set("Content-Type", contentType(row.Name))
	h.Set("X-Content-Type-Options", "nosniff")
	// Stop a user's .html/.svg from running script on our origin. Only the
	// scriptable types are sandboxed, so PDFs and media still render inline.
	switch strings.ToLower(path.Ext(row.Name)) {
	case ".html", ".htm", ".xhtml":
		h.Set("Content-Security-Policy", "sandbox")
		h.Set("Content-Disposition", "attachment")
	case ".svg", ".xml":
		h.Set("Content-Security-Policy", "sandbox")
	case ".pdf": // shown in a frame by our own page, and by nobody else's
		h.Set("Content-Security-Policy", "frame-ancestors 'self'")
	}
	http.ServeContent(w, r, row.Name, st.ModTime(), f)
}

// serveVariant serves a cached image variant, or queues it (or, for an
// unprobed video, its probe) and answers 202.
func (s *server) serveVariant(w http.ResponseWriter, r *http.Request, f index.FileRow, v thumbs.Variant) {
	if s.Gen.Exists(f, v) {
		// Open and Stat first: headers (especially immutable) are only set
		// once we know the body will be served.
		file, err := os.Open(s.Gen.Path(f, v))
		switch {
		case err == nil:
			defer file.Close()
			st, serr := file.Stat()
			if serr != nil {
				w.Header().Set("Cache-Control", "no-store")
				writeErr(w, http.StatusInternalServerError, "internal error")
				return
			}
			if !st.IsDir() {
				key := thumbs.Key(f.Root, f.Rel, f.Size, f.MTime)
				h := w.Header()
				h.Set("Content-Type", "image/webp")
				h.Set("ETag", `"`+strings.TrimSuffix(filepath.Base(s.Gen.Path(f, v)), ".webp")+`"`)
				if k := r.URL.Query().Get("k"); k != "" && k == key[:8] {
					h.Set("Cache-Control", immutableCache)
				} else {
					h.Set("Cache-Control", "no-cache")
				}
				http.ServeContent(w, r, "", st.ModTime(), file)
				return
			}
		case !errors.Is(err, os.ErrNotExist):
			w.Header().Set("Cache-Control", "no-store")
			writeErr(w, http.StatusInternalServerError, "internal error")
			return
		}
		// vanished between Exists and Open: regenerate
	}
	if s.Gen.Failed(f, v) {
		w.Header().Set("Cache-Control", "no-store")
		writeErr(w, http.StatusNotFound, "thumbnail unavailable")
		return
	}
	// A file on an offline volume cannot be read, so nothing is queued; the
	// client gets the usual pending answer and reloads when the drive returns.
	if _, off := s.offlineVolume(f.Root, f.Rel); !off {
		if err := s.enqueueVariant(f, v); err != nil {
			writeErr(w, http.StatusInternalServerError, "internal error")
			return
		}
	}
	// Until it is made, a video keeps the picture it had. Never cached for
	// good: the URL is already the new picture's.
	if old := s.Gen.Earlier(f, v); old != "" {
		if file, err := os.Open(old); err == nil {
			defer file.Close()
			if st, err := file.Stat(); err == nil {
				w.Header().Set("Content-Type", "image/webp")
				w.Header().Set("ETag", `"`+strings.TrimSuffix(filepath.Base(old), ".webp")+`"`)
				w.Header().Set("Cache-Control", "no-cache")
				http.ServeContent(w, r, "", st.ModTime(), file)
				return
			}
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusAccepted, map[string]bool{"pending": true})
}

func sizeParam(w http.ResponseWriter, r *http.Request) (string, bool) {
	v := r.URL.Query().Get("v")
	if v != "256" && v != "512" {
		writeErr(w, http.StatusBadRequest, "v must be 256 or 512")
		return "", false
	}
	return v, true
}

func (s *server) thumb(w http.ResponseWriter, r *http.Request) {
	row, ok := s.rowByID(w, r)
	if !ok {
		return
	}
	v, ok := sizeParam(w, r)
	if !ok {
		return
	}
	if row.IsDir || (row.Kind != media.KindImage && row.Kind != media.KindVideo) {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	s.serveVariant(w, r, row, thumbs.Variant(v))
}

func (s *server) art(w http.ResponseWriter, r *http.Request) {
	row, ok := s.rowByID(w, r)
	if !ok {
		return
	}
	v, ok := sizeParam(w, r)
	if !ok {
		return
	}
	if row.IsDir || row.Kind != media.KindAudio || !row.HasEmbeddedArt {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	s.serveVariant(w, r, row, thumbs.Variant("art"+v))
}

func (s *server) sprite(w http.ResponseWriter, r *http.Request) {
	row, ok := s.rowByID(w, r)
	if !ok {
		return
	}
	if row.IsDir || row.Kind != media.KindVideo {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	s.serveVariant(w, r, row, thumbs.Sprite)
}

// seekSheet serves the small pictures for the seek bar, made only for videos
// somebody opens.
func (s *server) seekSheet(w http.ResponseWriter, r *http.Request) {
	row, ok := s.rowByID(w, r)
	if !ok {
		return
	}
	// Without a length there is no telling where the frames would be.
	if row.IsDir || row.Kind != media.KindVideo || row.DurationMs <= 0 {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	s.serveVariant(w, r, row, thumbs.Seek)
}

func (s *server) preview(w http.ResponseWriter, r *http.Request) {
	row, ok := s.rowByID(w, r)
	if !ok {
		return
	}
	if row.IsDir || row.Kind != media.KindImage {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	if media.BrowserImage(row.Name) {
		writeErr(w, http.StatusBadRequest, "use /api/file for browser-native images")
		return
	}
	switch strings.ToLower(strings.TrimPrefix(path.Ext(row.Name), ".")) {
	case "heic", "heif", "cr2", "nef", "arw", "dng":
	default:
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	if vol, off := s.offlineVolume(row.Root, row.Rel); off {
		writeOffline(w, vol)
		return
	}
	s.serveVariant(w, r, row, thumbs.V2048)
}

// seesEvent reports whether an event is of a place the user may see. Events
// without one hold only a number.
func (s *server) seesEvent(ev events.Event) bool {
	if s.limited == 0 {
		return true
	}
	switch d := ev.Data.(type) {
	case string:
		root, rel, _ := strings.Cut(d, "/")
		return s.sees(root, rel)
	case volumes.Volume:
		return s.sees(d.Root, d.Rel)
	case int64, thumbs.Ready:
		return true
	}
	return false
}

// events streams bus events as SSE with a comment heartbeat.
func (s *server) events(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	limits := s.shared.limits.Load()
	// Its limits may have changed since this server was chosen for it.
	if me, ok := auth.UserFrom(r.Context()); ok {
		if u, err := s.Auth.User(me.ID); err != nil || u.Limited != (s.limited != 0) {
			writeErr(w, http.StatusServiceUnavailable, "try again")
			return
		}
	}
	// The session was looked at before the stream; it is again whenever one has
	// ended and at every heartbeat. A page signed out gets 401 when it connects
	// again, after which an EventSource gives up.
	ended := s.whenEnded()
	cookie, cerr := r.Cookie(auth.CookieName)
	signedOut := func() bool {
		if cerr != nil || s.Auth == nil {
			return false
		}
		_, err := s.Auth.CSRF(cookie.Value)
		return errors.Is(err, auth.ErrNoSession)
	}
	if signedOut() {
		writeErr(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	ch, unsub := s.Bus.Subscribe()
	defer unsub()
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	fl.Flush()
	hb := s.hb
	if hb <= 0 {
		hb = 25 * time.Second
	}
	tick := time.NewTicker(hb)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ended:
			ended = s.whenEnded()
			if signedOut() {
				return
			}
		case ev, open := <-ch:
			// What accounts may see has changed: the page connects again, and is
			// then answered with its new limits.
			if !open || s.shared.limits.Load() != limits {
				return
			}
			if !s.seesEvent(ev) {
				continue
			}
			data, err := json.Marshal(ev.Data)
			if err != nil {
				continue
			}
			if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, data); err != nil {
				return
			}
			fl.Flush()
		case <-tick.C:
			if signedOut() {
				return
			}
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			fl.Flush()
		}
	}
}
