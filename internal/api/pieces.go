package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/jumps"
	"github.com/davidho/media-explorer/internal/media"
	"github.com/davidho/media-explorer/internal/pieces"
)

// ---- converted media in short pieces ----
//
// GET /api/pieces/{id}?at=ms   the piece that shows this moment
// GET ...&after=ms             the piece after the one that begins there
//
// The rest of the query is what /api/play answered with. v names the player
// (one conversion each) and k is the version of the file it began with: when
// that has changed the answer is 409, never a piece of another version.
// Every piece carries what is needed to decode it. 204: the file has ended.

func (s *server) registerPieces(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/pieces/{id}", s.piece)
	mux.HandleFunc("GET /api/pieces/{id}/{part}", s.hls)
	mux.HandleFunc("POST /api/pieces/leave", s.leavePieces)
}

// pointsCache keeps the jump points of the files played last.
type pointsCache struct {
	mu sync.Mutex
	m  map[string]jumps.Points
}

func (c *pointsCache) get(k string) (jumps.Points, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, ok := c.m[k]
	return p, ok
}

func (c *pointsCache) put(k string, p jumps.Points) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil || len(c.m) >= 64 {
		c.m = map[string]jumps.Points{}
	}
	c.m[k] = p
}

func (s *server) probe(ctx context.Context, args ...string) ([]byte, error) {
	return s.probeCmd(ctx, args...).Output()
}

// points are the jump points of the video at abs, nil when they are not known.
// They are read from the file's own list when nobody did so before; reading
// the whole file is left to when nobody uses the app.
func (s *server) points(ctx context.Context, row index.FileRow, abs string) jumps.Points {
	if row.Kind != media.KindVideo {
		return nil
	}
	ver, err := version(abs)
	if err != nil {
		return nil
	}
	key := abs + "|" + ver
	if p, ok := s.pointsMem.get(key); ok {
		return p
	}
	store := jumps.Store{DB: s.Store.DB}
	// What is kept belongs to the indexed version of the original file.
	own := jumps.Fresh(row, abs)
	if own {
		k, ok, err := store.Get(row)
		if err != nil {
			slog.Warn("jump points", "err", err)
		} else if ok {
			s.pointsMem.put(key, k.Points)
			return k.Points
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	p, err := jumps.ReadIndex(ctx, s.probe, abs)
	if err != nil {
		return nil
	}
	s.pointsMem.put(key, p)
	if own {
		if err := store.Put(row, jumps.Known{Points: p, Indexed: true}); err != nil {
			slog.Warn("jump points", "err", err)
		}
	}
	return p
}

// version tells one state of a file from another.
func version(abs string) (string, error) {
	st, err := os.Stat(abs)
	if err != nil {
		return "", err
	}
	return strconv.FormatInt(st.Size(), 36) + "-" + strconv.FormatInt(st.ModTime().UnixNano(), 36), nil
}

// adts: broadcast files hold AAC in a form MP4 does not.
func adts(row index.FileRow, acodec string) bool {
	switch strings.ToLower(path.Ext(row.Name)) {
	case ".ts", ".m2ts", ".mts":
		return acodec == "aac"
	}
	return false
}

// viewerName is what a page calls itself in ?v=; it names a stream and is
// written into playlists, so nothing longer or stranger gets through.
var viewerName = regexp.MustCompile(`^[a-z0-9]{0,32}$`)

// badPieceQuery names the parameter of a piece request that is not allowed.
func badPieceQuery(q url.Values) string {
	switch {
	case !viewerName.MatchString(q.Get("v")):
		return "invalid v"
	case q.Get("mode") != "" && q.Get("mode") != "remux":
		return "invalid mode"
	case q.Get("vcopy") != "" && q.Get("vcopy") != "0" && q.Get("vcopy") != "1":
		return "invalid vcopy"
	}
	if _, ok := audioParam(q); !ok {
		return "invalid audio"
	}
	return ""
}

// pieceOpts reads which stream is wanted.
func pieceOpts(row index.FileRow, q url.Values) (o transcodeOpts, msg string) {
	if msg = badPieceQuery(q); msg != "" {
		return o, msg
	}
	o = transcodeOpts{Pieces: true, AudioOnly: row.Kind == media.KindAudio, VCopy: q.Get("vcopy") == "1"}
	o.Audio, _ = audioParam(q)
	if q.Get("mode") == "remux" {
		o.VCopy, o.ACopy = true, true
	}
	switch v := q.Get("q"); v {
	case "", "original":
	case "1080", "720":
		o.Height, _ = strconv.Atoi(v)
	default:
		return o, "invalid q"
	}
	if o.Height > 0 && (o.AudioOnly || o.VCopy) {
		return o, "q needs vcopy=0"
	}
	return o, ""
}

// pieceSpec prepares the stream asked for, writing the error response itself
// on failure.
func (s *server) pieceSpec(w http.ResponseWriter, r *http.Request) (sp pieces.Spec, ver string, row index.FileRow, ok bool) {
	row, ok = s.rowByID(w, r)
	if !ok {
		return
	}
	ok = false
	if s.Pieces == nil {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	if !isPlayable(row) {
		writeErr(w, http.StatusBadRequest, "not an audio or video file")
		return
	}
	q := r.URL.Query()
	o, msg := pieceOpts(row, q)
	if msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	full := !o.AudioOnly && !o.VCopy
	if full && s.transcodeSem == nil {
		writeErr(w, http.StatusConflict, "transcoding is turned off on this server")
		return
	}
	if vol, off := s.offlineVolume(row.Root, row.Rel); off {
		writeOffline(w, vol)
		return
	}
	abs, err := s.absPath(row)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	if ver, err = version(abs); err != nil {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	if k := q.Get("k"); k != "" && k != ver {
		writeErr(w, http.StatusConflict, "changed")
		return
	}
	vcodec, acodec, _ := s.codecs(row.ID)
	_, track, found := s.wantedAudio(w, r, row, abs)
	if !found {
		return
	}
	if track != "" {
		acodec = track
	}
	o.HEVC, o.ADTS = vcodec == "hevc", o.ACopy && adts(row, acodec)
	sp = pieces.Spec{
		Key:   fmt.Sprintf("%d|%s|%s|v%t|a%t|%d", row.ID, abs, ver, o.VCopy, o.ACopy, o.Height),
		Copy:  !full,
		Slots: s.remuxSem,
		Same:  func() bool { v, err := version(abs); return err == nil && v == ver },
	}
	if o.Audio > 0 {
		sp.Key += fmt.Sprintf("|a%d", o.Audio)
	}
	transfer := ""
	if full {
		sp.Slots = s.transcodeSem
		transfer = s.transfer(r.Context(), row.ID, row.MTime, abs)
	} else {
		sp.Points = s.points(r.Context(), row, abs)
		sp.Lead = seekLead(row.Name)
	}
	sp.Args = func(from int64) [][]string {
		return transcodeAttempts(abs, float64(from)/1000, o, s.VAAPI, vcodec, transfer)
	}
	return sp, ver, row, true
}

// seekLead: ffmpeg aims 0.13 s before the moment it is told when pictures are
// not stored in the order they are shown, as only MP4 says when each is shown.
func seekLead(name string) int64 {
	switch strings.ToLower(path.Ext(name)) {
	case ".mp4", ".m4v", ".mov", ".ts", ".m2ts", ".mts":
		return 2
	}
	return 140
}

func viewerOf(r *http.Request) string {
	return strconv.FormatInt(userID(r), 10) + "/" + r.URL.Query().Get("v")
}

// moment reads a time in ms.
func moment(q url.Values, name string) (int64, bool) {
	v, err := strconv.ParseInt(q.Get(name), 10, 64)
	return v, err == nil && v >= 0 && v < math.MaxInt32*100
}

func (s *server) piece(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	at, ok := moment(q, "at")
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid at")
		return
	}
	after, next := int64(0), q.Has("after")
	if next {
		if after, ok = moment(q, "after"); !ok {
			writeErr(w, http.StatusBadRequest, "invalid after")
			return
		}
	}
	sp, ver, _, ok := s.pieceSpec(w, r)
	if !ok {
		return
	}
	w.Header().Set("X-Version", ver)
	if next {
		end, last, known := s.Pieces.End(r.Context(), sp.Key, after)
		if last {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if known {
			at = end
		}
	}
	s.sendPiece(w, r, sp, pieces.Request{Viewer: viewerOf(r), T: at}, true)
}

// sendPiece answers with one piece, as it is being made.
func (s *server) sendPiece(w http.ResponseWriter, r *http.Request, sp pieces.Spec, q pieces.Request, head bool) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	rd, err := s.Pieces.Get(r.Context(), sp, q)
	switch {
	case r.Context().Err() != nil:
		return
	case errors.Is(err, io.EOF):
		w.WriteHeader(http.StatusNoContent)
		return
	case errors.Is(err, pieces.ErrBusy):
		writeErr(w, http.StatusTooManyRequests, "another video is being converted; try again when it finishes")
		return
	case errors.Is(err, pieces.ErrChanged):
		writeErr(w, http.StatusConflict, "changed")
		return
	case errors.Is(err, context.Canceled):
		// Another request of the same player took over.
		writeErr(w, http.StatusTooManyRequests, "stopped for a newer request")
		return
	case err != nil:
		writeErr(w, http.StatusUnprocessableEntity, "this file could not be converted for the browser")
		return
	}
	defer rd.Close()
	h.Set("Content-Type", rd.Mime())
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Piece-Start", strconv.FormatInt(rd.Start(), 10))
	h.Set("X-Offset", strconv.Itoa(pieces.Offset))
	w.WriteHeader(http.StatusOK)
	if head {
		if _, err := w.Write(rd.Head()); err != nil {
			return
		}
	}
	flush := func() {
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	}
	if err := rd.Copy(r.Context(), w, flush); err != nil {
		// The connection is broken off, so the player knows it is not all.
		panic(http.ErrAbortHandler)
	}
}

// leavePieces: a player was closed, so nothing more is made for it.
func (s *server) leavePieces(w http.ResponseWriter, r *http.Request) {
	if msg := badPieceQuery(r.URL.Query()); msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	if s.Pieces != nil {
		s.Pieces.Leave(viewerOf(r))
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- the same pieces as an HLS playlist, for iPhones ----

func (s *server) hls(w http.ResponseWriter, r *http.Request) {
	part := r.PathValue("part")
	if part != "index.m3u8" && part != "head.mp4" && part != "piece.m4s" {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	sp, ver, row, ok := s.pieceSpec(w, r)
	if !ok {
		return
	}
	// Apart from the pieces of other browsers: these are fetched by the times
	// the playlist gives, so all of them have to be cut there.
	sp.Key += "|hls"
	q := r.URL.Query()
	req := pieces.Request{Viewer: viewerOf(r), Tol: 100}
	switch part {
	case "index.m3u8":
		list, ok := hlsPlaylist(sp, row, q, ver)
		if !ok {
			writeErr(w, http.StatusUnprocessableEntity, "this file's jump points are not known yet")
			return
		}
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		w.Header().Set("Cache-Control", "no-store")
		io.WriteString(w, list)
	case "head.mp4":
		if req.T, ok = moment(q, "at"); !ok {
			req.T = 0
		}
		rd, err := s.Pieces.Get(r.Context(), sp, req)
		if err != nil {
			writeErr(w, http.StatusUnprocessableEntity, "this file could not be converted for the browser")
			return
		}
		defer rd.Close()
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(rd.Head())
	case "piece.m4s":
		if req.T, ok = moment(q, "at"); !ok {
			writeErr(w, http.StatusBadRequest, "invalid at")
			return
		}
		s.sendPiece(w, r, sp, req, false)
	}
}

// hlsPlaylist lists all pieces of the file with their lengths. ok is false when
// where they begin is not known.
func hlsPlaylist(sp pieces.Spec, row index.FileRow, q url.Values, ver string) (string, bool) {
	var starts []int64
	if sp.Copy && row.Kind == media.KindVideo {
		starts = pieces.Cuts(sp.Points)
	} else {
		for t := int64(0); t < row.DurationMs; t += pieces.Length {
			starts = append(starts, t)
		}
	}
	for len(starts) > 1 && starts[len(starts)-1] > row.DurationMs-100 {
		starts = starts[:len(starts)-1]
	}
	if len(starts) == 0 || row.DurationMs <= 0 {
		return "", false
	}
	own := url.Values{"k": {ver}}
	for _, k := range []string{"mode", "vcopy", "q", "v", "audio"} {
		if q.Has(k) {
			own.Set(k, q.Get(k))
		}
	}
	longest := int64(0)
	var b strings.Builder
	for i, t := range starts {
		end := row.DurationMs
		if i+1 < len(starts) {
			end = starts[i+1]
		}
		longest = max(longest, end-t)
		own.Set("at", strconv.FormatInt(t, 10))
		fmt.Fprintf(&b, "#EXTINF:%.3f,\npiece.m4s?%s\n", float64(end-t)/1000, own.Encode())
	}
	own.Del("at")
	return fmt.Sprintf("#EXTM3U\n#EXT-X-VERSION:7\n#EXT-X-TARGETDURATION:%d\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-INDEPENDENT-SEGMENTS\n#EXT-X-MAP:URI=\"head.mp4?%s\"\n",
		(longest+999)/1000, own.Encode()) + b.String() + "#EXT-X-ENDLIST\n", true
}
