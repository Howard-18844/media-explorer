package api

import (
	"io"
	"net/http"
	"os"
	"strconv"
)

// ---- reading ahead of play ----
//
// Opening a work's page is a good sign it is about to be played. Reading the
// parts a player asks for first wakes the drive and leaves them in memory.

const (
	warmEnds  = 1 << 20 // a player reads the header, and often an index at the end
	warmPlace = 8 << 20 // a few seconds of a film from where it goes on
)

// warmSem keeps quick browsing from piling reads up on the drives; what finds
// no room is skipped.
var warmSem = make(chan struct{}, 2)

type span struct{ off, n int64 }

// warmSpans are the parts of a file of size bytes to read when it will be
// played from part (0..1) of its length.
func warmSpans(size int64, part float64) []span {
	if size <= 0 {
		return nil
	}
	if size <= 2*warmEnds+warmPlace {
		return []span{{0, size}}
	}
	out := []span{{0, warmEnds}, {size - warmEnds, warmEnds}}
	if part > 0 && part < 1 {
		off := int64(part * float64(size))
		return append(out, span{off, min(warmPlace, size-off)})
	}
	return append(out, span{warmEnds, warmPlace})
}

func warmFile(abs string, part float64) error {
	f, err := os.Open(abs)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	for _, p := range warmSpans(st.Size(), part) {
		if _, err := io.Copy(io.Discard, io.NewSectionReader(f, p.off, p.n)); err != nil {
			return err
		}
	}
	return nil
}

// warm answers POST /api/warm/{id}?ms= at once and reads in the background.
func (s *server) warm(w http.ResponseWriter, r *http.Request) {
	row, ok := s.rowByID(w, r)
	if !ok {
		return
	}
	if !isPlayable(row) {
		writeErr(w, http.StatusBadRequest, "not an audio or video file")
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
	part := 0.0
	if ms, err := strconv.ParseInt(r.URL.Query().Get("ms"), 10, 64); err == nil && ms > 0 && row.DurationMs > 0 {
		part = float64(ms) / float64(row.DurationMs)
	}
	select {
	case warmSem <- struct{}{}:
		go func() {
			defer func() { <-warmSem }()
			_ = warmFile(abs, part) // only a head start: playing reports what is wrong
		}()
	default:
	}
	w.WriteHeader(http.StatusNoContent)
}
