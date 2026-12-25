package api

import (
	"database/sql"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/davidho/media-explorer/internal/auth"
	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/db"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/pathsafe"
	"github.com/davidho/media-explorer/internal/volumes"
)

// ---- accounts limited to some folders ----
//
// Such an account is answered by a server of its own: the same handlers, with
// a database that leaves out what it may not see (db.Scoped), and only the
// roots and drives its folders are on. A new handler is limited without doing
// anything, as long as it asks s.Store.DB. What handlers get elsewhere (events,
// services with a database of their own) must ask sees.

// shared is what every such server has in common with the main one: limits on
// how much runs at once, links, and what is kept in memory by user or file.
type shared struct {
	links tickets    // files opened to outside players
	zips  zips       // ZIP downloads: links and how many run
	trMu  sync.Mutex // one translation sent at a time, so a name is never sent twice

	pointsMem pointsCache   // jump points of files being played
	pickMu    sync.Mutex    // one line written to the picks log at a time
	transMu   sync.Mutex    // one request queues translations at a time
	refusing  sync.Mutex    // one possible series refused at a time
	possible  possibleCache // the possible series, for a while
	plays     nowPlaying     // the file each user plays, for the log
	home      homeCache     // the rows of Home, by user
	drawn     surpriseCache // what "Surprise me" draws from, by user
	heard     lastSaves     // where each file a user plays was last saved
	transfers transferCache // HDR transfer function per file version

	limits atomic.Int64 // counts changes of what accounts may see
	scopes scopes

	endMu sync.Mutex
	ended chan struct{} // closed when sessions end (users.go)
}

// whenEnded is closed the next time some session ends.
func (s *shared) whenEnded() <-chan struct{} {
	s.endMu.Lock()
	defer s.endMu.Unlock()
	if s.ended == nil {
		s.ended = make(chan struct{})
	}
	return s.ended
}

// sessionsEnded wakes every event stream to look whether its own session is
// still there.
func (s *shared) sessionsEnded() {
	s.endMu.Lock()
	defer s.endMu.Unlock()
	if s.ended != nil {
		close(s.ended)
		s.ended = nil
	}
}

type scopes struct {
	mu sync.Mutex
	m  map[int64]*scoped
}

type scoped struct {
	db      *sql.DB
	folders []auth.Place
	srv     *server
	handler http.Handler
}

// forUser is the server that answers u.
func (s *server) forUser(u auth.User) (*server, http.Handler, error) {
	if !u.Limited || u.IsAdmin {
		return s, nil, nil
	}
	folders, err := s.Auth.Folders(u.ID)
	if err != nil {
		return nil, nil, err
	}
	s.scopes.mu.Lock()
	defer s.scopes.mu.Unlock()
	c := s.scopes.m[u.ID]
	if c != nil && slices.Equal(c.folders, folders) {
		return c.srv, c.handler, nil
	}
	n := &scoped{folders: folders}
	if c != nil {
		n.db = c.db // it reads the limits each time
	} else if n.db, err = db.Scoped(s.Store.DB, u.ID); err != nil {
		return nil, nil, err
	}
	n.srv = s.limitedTo(u.ID, n.db, folders)
	n.handler = n.srv.routes()
	if s.scopes.m == nil {
		s.scopes.m = map[int64]*scoped{}
	}
	s.scopes.m[u.ID] = n
	return n.srv, n.handler, nil
}

func (s *server) limitedTo(user int64, d *sql.DB, folders []auth.Place) *server {
	c := *s
	c.limited = user
	c.whole = s.Store
	c.Store = index.Store{DB: d}
	var roots []config.Root
	for _, r := range s.Roots.List() {
		if slices.ContainsFunc(folders, func(p auth.Place) bool { return p.Root == r.Name }) {
			roots = append(roots, r)
		}
	}
	c.Roots = pathsafe.New(roots)
	c.Libs.DB, c.Libs.Roots, c.Libs.Index = d, c.Roots, c.Store
	if s.Vols != nil {
		c.Vols = seenVolumes{s.Vols, &c}
	}
	return &c
}

// scope hands a request to the server for who is signed in; next answers
// everybody without a limit.
func (s *server) scope(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, _ := auth.UserFrom(r.Context())
		_, h, err := s.forUser(u)
		if err != nil {
			internalErr(w, "limiting an account", err)
			return
		}
		if h == nil {
			h = next
		}
		h.ServeHTTP(w, r)
	})
}

// forLink is the server for a link user made, which works without a session.
func (s *server) forLink(user int64) (*server, error) {
	u, err := s.Auth.User(user)
	if err != nil {
		return nil, err
	}
	c, _, err := s.forUser(u)
	return c, err
}

// forgetScope ends what a user's server keeps open; for a deleted account.
func (s *server) forgetScope(user int64) {
	s.scopes.mu.Lock()
	c := s.scopes.m[user]
	delete(s.scopes.m, user)
	s.scopes.mu.Unlock()
	if c != nil {
		go c.db.Close() // waits for what is being read
	}
}

func (s *server) closeScopes() {
	s.scopes.mu.Lock()
	defer s.scopes.mu.Unlock()
	for id, c := range s.scopes.m {
		delete(s.scopes.m, id)
		c.db.Close()
	}
}

// sees reports whether the user of d may see a place. Anything unclear is no.
func (d *Deps) sees(root, rel string) bool {
	if d.limited == 0 {
		return true
	}
	var ok bool
	err := d.Store.DB.QueryRow(`SELECT `+db.Sees("?1", "?2", "?3"), d.limited, root, rel).Scan(&ok)
	return err == nil && ok
}

// onlySeen is a further condition for a table that is not hidden: that the
// file of alias's row is one a limited account may see.
func (d *Deps) onlySeen(alias string) string {
	if d.limited == 0 {
		return ""
	}
	return ` AND EXISTS(SELECT 1 FROM files seen WHERE seen.root=` + alias + `.root AND seen.rel=` + alias + `.rel)`
}

// indexedBy names the index a query must use. The files of a limited account
// are a view, where that can't be said; SQLite then picks one by itself.
func (d *Deps) indexedBy(name string) string {
	if d.limited != 0 {
		return ""
	}
	return " INDEXED BY " + name
}

// seenVolumes are the drives a limited account has a folder on.
type seenVolumes struct {
	VolumeSource
	s *server
}

func (v seenVolumes) List() []volumes.Volume {
	return slices.DeleteFunc(slices.Clone(v.VolumeSource.List()), func(x volumes.Volume) bool { return !v.s.sees(x.Root, x.Rel) })
}
