package api

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"

	"github.com/davidho/media-explorer/internal/media"
	"github.com/davidho/media-explorer/internal/silence"
)

// ---- long silences of songs and voice works, for players that skip them ----

type silenceReply struct {
	State string         `json:"state"` // "ready", "working" or "none"
	Spans []silence.Span `json:"spans"` // [start, end] in ms
}

// getSilences answers where ?path= is silent. A player asks for a file that
// plays with skipping turned on, so what is not known yet is looked for now.
func (s *server) getSilences(w http.ResponseWriter, r *http.Request) {
	root, row, code, msg := s.resolveEntry(r.URL.Query().Get("path"))
	if code != 0 {
		writeErr(w, code, msg)
		return
	}
	if row.IsDir || row.Kind != media.KindAudio || s.Gen == nil || s.Gen.CacheDir == "" {
		writeJSON(w, http.StatusOK, silenceReply{"none", []silence.Span{}}) // never in videos
		return
	}
	if vol, off := s.offlineVolume(root.Name, row.Rel); off {
		writeOffline(w, vol)
		return
	}
	var lufs *float64
	err := s.Store.DB.QueryRow(`SELECT lufs FROM loudness WHERE root=? AND rel=? AND size=? AND mtime=?`,
		row.Root, row.Rel, row.Size, row.MTime).Scan(&lufs)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		internalErr(w, "reading the loudness", err)
		return
	}
	// The level is part of the name: once the loudness is measured, the file is
	// looked through again, or a quiet work would keep a level too high for it.
	noise := silence.Threshold(lufs)
	j := silence.Job{
		Cache: filepath.Join(s.Gen.CacheDir, "silence", fmt.Sprintf("%d-%d-%d%.0f.json", row.ID, row.Size, row.MTime, noise)),
		Noise: noise, DurationMs: row.DurationMs,
	}
	// Only the mount point is asked, so a drive is not woken to find out.
	disk := s.Power.DiskOf(root, row.Rel)
	if !s.Power.Asleep(disk) {
		abs, err := s.absPath(row)
		if err != nil {
			writeErr(w, http.StatusNotFound, "not found")
			return
		}
		j.Source = abs
		power := s.Power
		j.Reading = func() (func(), bool) {
			if power.Asleep(disk) {
				return nil, false
			}
			return power.Own(disk), true
		}
	}
	state, spans := s.Silences.Get(j)
	writeJSON(w, http.StatusOK, silenceReply{state, spans})
}
