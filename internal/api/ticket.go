package api

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/davidho/media-explorer/internal/auth"
	"github.com/davidho/media-explorer/internal/idle"
	"github.com/davidho/media-explorer/internal/media"
)

// ---- links for other players ----
//
// An outside player (MX Player on Android) can't sign in. It gets a link that
// opens one file for a while, instead of the user's session.

const (
	ticketLife = 12 * time.Hour // long enough to pause a film overnight
	ticketMax  = 1000           // live links; the oldest go first
)

type ticket struct {
	file  int64
	user  int64 // who made it: it ends with their account
	until time.Time
}

type tickets struct {
	mu  sync.Mutex
	m   map[string]ticket
	now func() time.Time // tests replace it
}

func (t *tickets) clock() time.Time {
	if t.now != nil {
		return t.now()
	}
	return time.Now()
}

func (t *tickets) issue(file, user int64) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	tok := hex.EncodeToString(b)
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.clock()
	if t.m == nil {
		t.m = map[string]ticket{}
	}
	oldest, first := "", time.Time{}
	for k, v := range t.m {
		if now.After(v.until) {
			delete(t.m, k)
		} else if oldest == "" || v.until.Before(first) {
			oldest, first = k, v.until
		}
	}
	if len(t.m) >= ticketMax {
		delete(t.m, oldest)
	}
	t.m[tok] = ticket{file: file, user: user, until: now.Add(ticketLife)}
	return tok, nil
}

// drop ends every link a user made.
func (t *tickets) drop(user int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for k, v := range t.m {
		if v.user == user {
			delete(t.m, k)
		}
	}
}

// file answers which file a link is for, and whose it is.
func (t *tickets) file(tok string) (file, user int64, ok bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	v, ok := t.m[tok]
	if !ok || t.clock().After(v.until) {
		return 0, 0, false
	}
	return v.file, v.user, true
}

// postTicket answers with a link that opens one media or subtitle file. The
// file's own name ends the link, so the player knows its type.
func (s *server) postTicket(w http.ResponseWriter, r *http.Request) {
	row, ok := s.rowByID(w, r)
	if !ok {
		return
	}
	pdf := !row.IsDir && strings.EqualFold(path.Ext(row.Name), ".pdf") // for a phone with no viewer of its own
	if !isPlayable(row) && row.Kind != media.KindSubtitle && !pdf {
		writeErr(w, http.StatusBadRequest, "not a media or subtitle file")
		return
	}
	if vol, off := s.offlineVolume(row.Root, row.Rel); off {
		writeOffline(w, vol)
		return
	}
	me, _ := auth.UserFrom(r.Context())
	tok, err := s.links.issue(row.ID, me.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"url": "/api/open/" + tok + "/" + url.PathEscape(row.Name)})
}

// open serves the file of a link. It is the one media route without a session.
func (s *server) open(w http.ResponseWriter, r *http.Request) {
	id, user, ok := s.links.file(r.PathValue("token"))
	var of *server
	if ok {
		var err error
		of, err = s.forLink(user)
		ok = err == nil
	}
	if !ok {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	of.serveFile(&playing{w, s.Idle}, r, id)
}

// playing counts a file sent to another player as use of the app for as long
// as it is taking data.
type playing struct {
	http.ResponseWriter
	gate *idle.Gate
}

func (p *playing) Unwrap() http.ResponseWriter { return p.ResponseWriter }

func (p *playing) Write(b []byte) (int, error) {
	p.gate.Touch()
	return p.ResponseWriter.Write(b)
}
