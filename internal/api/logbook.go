package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/davidho/media-explorer/internal/auth"
	"github.com/davidho/media-explorer/internal/fileops"
	"github.com/davidho/media-explorer/internal/logbook"
)

// ---- the log of actions, for admins ----

// notLogged are requests that change something without anybody doing anything:
// the page keeps up to date, reads by POST, or sends a file in pieces.
var notLogged = map[string]bool{
	"POST /api/active": true, "POST /api/adult": true, "POST /api/lengths": true, "POST /api/warm/{id}": true, "POST /api/ticket/{id}": true,
	"POST /api/translate": true, "POST /api/pieces/leave": true, "PUT /api/upload/{id}": true, "PUT /api/upload/": true,
	"POST /api/files/up/plan": true, "POST /api/files/purge/plan": true, "POST /api/files/names": true, "PUT /api/settings": true,
	"POST /api/subs/online": true, "POST /api/work/by-cover": true, "POST /api/services/check": true, "POST /api/hear/test": true,
}

// Of what a request says only these are written down, never a password, a key
// or a login code. onKeys name what it is about, withKeys what it is set to.
var (
	onKeys   = map[string]bool{"path": true, "paths": true}
	withKeys = map[string]bool{"name": true, "to": true, "stars": true, "favorite": true, "watched": true, "on": true, "lang": true, "username": true,
		"model": true, "source": true, "note": true, "limitGB": true, "chosen": true, "letSleep": true, "tag": true, "tags": true, "add": true, "remove": true, "follow": true, "blocked": true,
		"isAdmin": true, "limited": true, "folders": true}
)

const (
	logBody = 256 << 10 // of a request that is looked into
	logOn   = 20        // files listed for one action
	logText = 300
)

func short(s string) string {
	if len(s) > logText {
		return strings.ToValidUTF8(s[:logText], "") + "…"
	}
	return s
}

// describe takes what the log keeps out of a JSON body.
func describe(body []byte, e *logbook.Entry) {
	var v any
	if json.Unmarshal(body, &v) != nil {
		return
	}
	on := func(s string) {
		if s == "" {
			return
		}
		if e.Count++; len(e.On) < logOn {
			e.On = append(e.On, short(s))
		}
	}
	var walk func(v any, depth int)
	walk = func(v any, depth int) {
		if depth > 4 {
			return
		}
		switch v := v.(type) {
		case []any:
			for _, x := range v {
				walk(x, depth+1)
			}
		case map[string]any:
			for k, x := range v {
				list, isList := x.([]any)
				s, isText := x.(string)
				switch {
				case onKeys[k] && isText:
					on(s)
				case onKeys[k] && isList:
					for _, p := range list {
						if s, ok := p.(string); ok {
							on(s)
						} else {
							walk(p, depth+1)
						}
					}
				case withKeys[k] && e.With[k] == nil:
					switch {
					case isText && s != "":
						x = short(s)
					case isList:
						var words []string
						for _, w := range list {
							if s, ok := w.(string); ok {
								words = append(words, s)
							}
						}
						x = short(strings.Join(words, ", "))
					}
					switch x.(type) {
					case string, bool, float64:
						if x != "" {
							if e.With == nil {
								e.With = map[string]any{}
							}
							e.With[k] = x
						}
					}
				default:
					walk(x, depth+1)
				}
			}
		}
	}
	walk(v, 0)
	if e.Count <= len(e.On) {
		e.Count = 0
	}
}

// peek keeps the start of a body as it is read.
type peek struct {
	io.ReadCloser
	kept bytes.Buffer
	over bool
}

func (p *peek) Read(b []byte) (int, error) {
	n, err := p.ReadCloser.Read(b)
	if p.over = p.over || p.kept.Len()+n > logBody; !p.over {
		p.kept.Write(b[:n])
	}
	return n, err
}

// answer watches how a request ends.
type answer struct {
	http.ResponseWriter
	code int
	said bytes.Buffer // of an error
}

func (a *answer) Unwrap() http.ResponseWriter { return a.ResponseWriter }

func (a *answer) WriteHeader(code int) {
	if a.code == 0 {
		a.code = code
	}
	a.ResponseWriter.WriteHeader(code)
}

func (a *answer) Write(b []byte) (int, error) {
	if a.code == 0 {
		a.code = http.StatusOK
	}
	if a.code >= 400 && a.said.Len() < 4096 {
		a.said.Write(b[:min(len(b), 4096-a.said.Len())])
	}
	return a.ResponseWriter.Write(b)
}

func (a *answer) failed() string {
	if a.code < 400 {
		return ""
	}
	var said struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(a.said.Bytes(), &said) == nil && said.Error != "" {
		return short(said.Error)
	}
	return http.StatusText(a.code)
}

// nowPlaying tells when a play begins: the first place saved for a file by a
// user, or the first after a break. Others may play on other devices meanwhile.
type nowPlaying struct {
	mu   sync.Mutex
	last map[[2]string]time.Time // by user and path
}

const playGap = 30 * time.Minute

func (p *nowPlaying) starts(user, path string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	if p.last == nil {
		p.last = map[[2]string]time.Time{}
	}
	if len(p.last) > 1000 {
		maps.DeleteFunc(p.last, func(_ [2]string, at time.Time) bool { return now.Sub(at) > playGap })
	}
	k := [2]string{user, path}
	at, known := p.last[k]
	p.last[k] = now
	return !known || now.Sub(at) > playGap
}

// logged writes down what is done through next: every request that changes
// something, and downloads. Playing is told by its place being saved.
func (s *server) logged(next *http.ServeMux) http.Handler {
	if s.Log == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, do := next.Handler(r)
		reads := r.Method == http.MethodGet || r.Method == http.MethodHead
		if reads && do != "GET /api/zip" || notLogged[do] || do == "/api/" || do == "" {
			next.ServeHTTP(w, r)
			return
		}
		u, _ := auth.UserFrom(r.Context())
		e := logbook.Entry{User: u.Username, IP: clientIP(r), Do: do}
		if q := r.URL.Query(); q.Get("path") != "" {
			for _, p := range q["path"][:min(len(q["path"]), logOn)] {
				e.On = append(e.On, short(p))
			}
			if n := len(q["path"]); n > logOn {
				e.Count = n
			}
			if n := q.Get("name"); n != "" {
				e.With = map[string]any{"name": short(n)}
			}
		}
		// What an id stands for is looked up first: afterwards it may be gone.
		if parts := strings.Split(r.URL.Path, "/"); strings.Contains(do, "{id}") && len(parts) > 3 {
			if name := s.nameOfID(do, parts[3]); name != "" {
				e.On = append(e.On, name)
			}
		}
		var body *peek
		if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") && r.Body != nil {
			body = &peek{ReadCloser: r.Body}
			r.Body = body
		}
		a := &answer{ResponseWriter: w}
		p := &pending{e: e}
		ended := false
		defer func() { // a download that was stopped ends in a panic
			if !ended && !p.taken {
				p.e.Failed = "stopped before the end"
				s.Log.Add(p.e)
			}
		}()
		next.ServeHTTP(a, r.WithContext(context.WithValue(r.Context(), pendingKey{}, p)))
		ended = true
		e = p.e
		if p.taken {
			return
		}
		if body != nil && !body.over {
			describe(body.kept.Bytes(), &e)
		}
		if e.Failed = a.failed(); do == "PUT /api/progress" {
			if e.Failed != "" || len(e.On) == 0 || !s.shared.plays.starts(e.User, e.On[0]) {
				return
			}
			e.Do = "play"
		}
		s.Log.Add(e)
	})
}

// pending is the entry of a request being answered. Who takes it writes it down.
type pending struct {
	e     logbook.Entry
	taken bool
}

type pendingKey struct{}

// about adds what a request turned out to be about.
func about(r *http.Request, path string) {
	if p, _ := r.Context().Value(pendingKey{}).(*pending); p != nil {
		p.e.On = append(p.e.On, short(path))
	}
}

// logResult has work on files written down as it turned out, which can be long
// after the request was answered: what was really changed, and what was not.
func (s *server) logResult(r *http.Request, f func(context.Context) *fileops.Result) func(context.Context) *fileops.Result {
	p, _ := r.Context().Value(pendingKey{}).(*pending)
	if p == nil {
		return f
	}
	p.taken = true
	e := p.e
	return func(ctx context.Context) *fileops.Result {
		res := f(ctx)
		if res == nil || len(res.Done)+len(res.Failed) == 0 { // nothing done, or it asked something back
			return res
		}
		e.On, e.Count, e.With = nil, 0, nil
		on := func(p string) {
			if e.Count++; p != "" && len(e.On) < logOn {
				e.On = append(e.On, short(p))
			}
		}
		for _, c := range res.Done {
			if c.From != "" {
				on(c.From)
			} else {
				on(c.To)
			}
		}
		if len(res.Done) == 1 && res.Done[0].From != "" && res.Done[0].To != "" {
			to := path.Base(res.Done[0].To)
			if to == path.Base(res.Done[0].From) {
				to = path.Dir(res.Done[0].To)
			}
			e.With = map[string]any{"to": short(to)}
		}
		if n := len(res.Failed); n > 0 {
			e.Failed = short(res.Failed[0].Error)
			if len(res.Done) > 0 || n > 1 {
				if e.With == nil {
					e.With = map[string]any{}
				}
				e.With["failed"], e.With["done"] = n, len(res.Done)
			}
			if len(res.Done) == 0 {
				for _, x := range res.Failed {
					on(x.Path)
				}
			}
		}
		if e.Count <= len(e.On) {
			e.Count = 0
		}
		s.Log.Add(e)
		return res
	}
}

// nameOfID is what a list, series, library or account is called.
func (s *server) nameOfID(do, id string) string {
	q := map[string]string{"playlists": "SELECT name FROM playlists WHERE id=?", "series": "SELECT name FROM series WHERE id=?", "libraries": "SELECT name FROM libraries WHERE id=?",
		"users": "SELECT username FROM users WHERE id=?", "bookmarks": "SELECT root||'/'||rel FROM bookmarks WHERE id=?", "searches": "SELECT name FROM saved_searches WHERE id=?"}
	parts := strings.Split(do, "/")
	if len(parts) < 3 || q[parts[2]] == "" {
		return ""
	}
	var name string
	_ = s.whole.DB.QueryRow(q[parts[2]], id).Scan(&name)
	return short(name)
}

// loggedIn writes down a login or the first setup. A name that is no account
// is not kept: it may be a password typed into the wrong box.
func (s *server) loggedIn(do string, next http.HandlerFunc) http.HandlerFunc {
	if s.Log == nil {
		return next
	}
	return func(w http.ResponseWriter, r *http.Request) {
		body := &peek{ReadCloser: r.Body}
		r.Body = body
		a := &answer{ResponseWriter: w}
		next(a, r)
		if do == "POST /api/login" && a.failed() == strings.TrimPrefix(auth.ErrCodeNeeded.Error(), "auth: ") {
			return // the page asks for the code next
		}
		if a.code == http.StatusBadRequest && do == "POST /api/login" {
			return // not from the page: no name and password at all
		}
		var in struct {
			Username string `json:"username"`
		}
		_ = json.Unmarshal(body.kept.Bytes(), &in)
		e := logbook.Entry{IP: clientIP(r), Do: do, Failed: a.failed()}
		_ = s.whole.DB.QueryRow(`SELECT username FROM users WHERE username=?`, strings.TrimSpace(in.Username)).Scan(&e.User)
		s.Log.Add(e)
	}
}

func (s *server) registerLog(in *http.ServeMux) {
	in.Handle("GET /api/log", s.adminOnly(s.getLog))
	in.Handle("GET /api/log/file", s.adminOnly(s.logFile))
}

func (s *server) getLog(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := logbook.Filter{User: q.Get("user"), Text: strings.ToLower(strings.TrimSpace(q.Get("q"))), Failed: q.Get("failed") != "", Before: q.Get("before"), Limit: 100}
	if d := q.Get("do"); d != "" {
		f.Do = strings.Split(d, ",")
	}
	if d := q.Get("or"); d != "" {
		f.Or = strings.Split(d, ",")
	}
	list, more, err := s.Log.Read(r.Context(), f)
	var users []string
	if err == nil && f.Before == "" {
		users, err = s.Log.Users(r.Context())
	}
	if err != nil {
		if r.Context().Err() == nil {
			internalErr(w, "reading the log of actions", err)
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"on": s.Log != nil, "entries": list, "more": more, "users": users})
}

// logFile is all of it, a line of JSON for each action.
func (s *server) logFile(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "application/x-ndjson")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape("media-explorer-log-"+time.Now().Format("2006-01-02")+".jsonl"))
	if err := s.Log.Copy(r.Context(), w); err != nil && r.Context().Err() == nil && !errors.Is(err, http.ErrHandlerTimeout) {
		slog.Warn("sending the log of actions stopped", "err", err)
	}
}
