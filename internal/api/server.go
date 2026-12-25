// Package api is the HTTP surface: auth endpoints, JSON browse endpoints and
// (in media.go) file/thumbnail serving.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os/exec"
	"strings"
	"time"

	"github.com/davidho/media-explorer/internal/auth"
	"github.com/davidho/media-explorer/internal/colab"
	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/covers"
	"github.com/davidho/media-explorer/internal/dupes"
	"github.com/davidho/media-explorer/internal/events"
	"github.com/davidho/media-explorer/internal/execx"
	"github.com/davidho/media-explorer/internal/fileops"
	"github.com/davidho/media-explorer/internal/hear"
	"github.com/davidho/media-explorer/internal/helpers"
	"github.com/davidho/media-explorer/internal/idle"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/jsubs"
	"github.com/davidho/media-explorer/internal/jobs"
	"github.com/davidho/media-explorer/internal/libraries"
	"github.com/davidho/media-explorer/internal/logbook"
	"github.com/davidho/media-explorer/internal/lyrics"
	"github.com/davidho/media-explorer/internal/metadata"
	"github.com/davidho/media-explorer/internal/pathsafe"
	"github.com/davidho/media-explorer/internal/pieces"
	"github.com/davidho/media-explorer/internal/power"
	"github.com/davidho/media-explorer/internal/services"
	"github.com/davidho/media-explorer/internal/silence"
	"github.com/davidho/media-explorer/internal/subs"
	"github.com/davidho/media-explorer/internal/subsearch"
	"github.com/davidho/media-explorer/internal/thumbs"
	"github.com/davidho/media-explorer/internal/volumes"
)

// VolumeSource reports drive state; *volumes.Monitor satisfies it.
type VolumeSource interface {
	List() []volumes.Volume
	Online(root, name string) bool
}

// Deps are the collaborators the handlers need.
type Deps struct {
	Auth    *auth.Service
	Store   index.Store
	Roots   pathsafe.Roots
	Gen     *thumbs.Gen
	Q       *jobs.Queue
	Bus     *events.Bus
	Health  func() map[string]any
	Version string
	UI      fs.FS // built web UI served at "/" (may be nil)
	Libs    libraries.Store
	Vols    VolumeSource // nil: every volume is online
	// VAAPI: the GPU can decode and encode, so video transcodes try it first.
	VAAPI bool
	// TranscodeLimit is how many video re-encodes may run at once; 0 turns
	// video transcoding off (audio-only conversion still works).
	TranscodeLimit int
	// Meta looks up details of ASMR and JAV works; nil: turned off.
	Meta *metadata.Service
	// Covers keeps covers from DLsite; nil: none.
	Covers *covers.Service
	// Rescan indexes one folder now, for a file just put there; nil: it waits
	// for the watcher.
	Rescan func(ctx context.Context, root config.Root, rel string) error
	// AdultFolders are words (lower case) in the names of folders of ASMR and
	// JAV works, for SFW mode.
	AdultFolders []string
	// Idle is told when someone uses the app; nil: nothing waits for that.
	Idle *idle.Gate
	// Power knows which drives rest; nil: none does.
	Power *power.Monitor
	// Services holds the proxy and the keys of outside services; nil: none.
	Services *services.Store
	// Lyrics asks LRCLIB when a person searches; nil: newServer makes one.
	Lyrics *lyrics.Client
	// Translator translates names; nil: none.
	Translator Translator
	// Subs translates subtitles; nil: none.
	Subs *subs.Translator
	// Lines reads subtitles for searching in them; nil: nothing is read.
	Lines *subsearch.Indexer
	// Hear makes subtitles from the sound; nil: none.
	Hear *hear.Worker
	// Colab does its ASMR while the computer at home is off; nil: never.
	Colab *colab.Runner
	// JAVSubs looks for subtitles of JAV videos on the web; nil: none.
	JAVSubs *jsubs.Worker
	// Checker tries the proxy and the services; nil: none.
	Checker Checker
	// Pieces streams converted media in short pieces; nil: only in one go.
	Pieces *pieces.Streamer
	// Helpers keeps copies of videos that play directly; nil: none are used.
	Helpers *helpers.Maker
	// Ahead makes pictures before anybody asks for them; nil: none are.
	Ahead *thumbs.Ahead
	// Log keeps what is done; nil: nothing is kept.
	Log *logbook.Book
	// Files renames, moves and deletes; Dupes finds copies. nil: turned off.
	Files *fileops.Service
	Dupes *dupes.Service
	// DataDir is where verdicts on picks are written; "": they are not.
	DataDir string
	// Silences finds long silences in sound files; nil: one is made.
	Silences *silence.Finder

	// limited is the account this server is for when it sees only some
	// folders, else 0; whole is then the index with everything (scope.go).
	limited int64
	whole   index.Store
	tagMem  *tagWorth // see rankTags
}

type server struct {
	Deps
	*shared
	hb           time.Duration                                       // SSE heartbeat interval
	frameSem     chan struct{}                                       // pictures being taken from videos
	probeSem     chan struct{}                                       // running keyframe probes
	remuxSem     chan struct{}                                       // running remuxes and audio conversions
	transcodeSem chan struct{}                                       // running video re-encodes; nil when turned off
	remuxCmd     func(ctx context.Context, args ...string) *exec.Cmd // ffmpeg; tests replace it
	probeCmd     func(ctx context.Context, args ...string) *exec.Cmd // ffprobe; tests replace it
}

const maxBody = 1 << 20

// New builds the API handler. Public: GET/POST /api/setup, POST /api/login,
// GET /api/health. Everything else under /api/ requires a session.
func New(d Deps) *API {
	s := newServer(d)
	return &API{s.handler(), s}
}

// API is the handler with what it keeps open.
type API struct {
	http.Handler
	s *server
}

// Close ends the databases of limited accounts; call it once nothing is
// answered any more.
func (a *API) Close() {
	a.s.Silences.Close()
	a.s.closeScopes()
}

func newServer(d Deps) *server {
	var tsem chan struct{}
	if d.TranscodeLimit > 0 {
		tsem = make(chan struct{}, d.TranscodeLimit)
	}
	d.whole = d.Store
	d.tagMem = &tagWorth{}
	if d.Lyrics == nil {
		d.Lyrics = &lyrics.Client{} // one for every account: one request at a time
	}
	if d.Silences == nil { // one for every account: one file at a time
		d.Silences = &silence.Finder{R: execx.OS{Nice: 15}}
	}
	s := &server{transcodeSem: tsem, Deps: d, shared: &shared{}, hb: 25 * time.Second, remuxSem: make(chan struct{}, maxRemux), probeSem: make(chan struct{}, maxProbe), frameSem: make(chan struct{}, 2), remuxCmd: defaultRemuxCmd, probeCmd: defaultProbeCmd}
	if d.Subs != nil {
		d.Subs.Read = s.readTrack
	}
	if d.Lines != nil {
		d.Lines.Plan, d.Lines.Read = s.linePlan, s.lineTracks
	}
	if d.JAVSubs != nil {
		d.JAVSubs.Has = s.javHas
		if d.JAVSubs.Site != nil {
			d.JAVSubs.Site.Text = toUTF8
		}
	}
	if d.Hear != nil {
		d.Hear.Source = s.hearSource
		d.Hear.Watching = func() bool { return len(s.transcodeSem) > 0 } // a video is being converted
	}
	return s
}

func (s *server) handler() http.Handler {
	d := s.Deps
	in := s.routes()
	top := http.NewServeMux()
	top.HandleFunc("GET /api/setup", s.getSetup)
	top.HandleFunc("POST /api/setup", s.loggedIn("POST /api/setup", s.postSetup))
	top.HandleFunc("POST /api/login", s.loggedIn("POST /api/login", s.postLogin))
	top.HandleFunc("GET /api/open/{token}/{name}", s.open) // the token is the permission
	top.HandleFunc("GET /api/zip/{token}/{name}", s.openZip)
	if d.Health != nil {
		top.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, d.Health())
		})
	}

	top.Handle("/api/", d.Auth.Middleware(used(d.Idle, s.scope(in))))
	top.Handle("/", uiHandler(d.UI))
	return top
}

// routes are the requests that take a session.
func (s *server) routes() http.Handler {
	in := http.NewServeMux()
	in.HandleFunc("POST /api/logout", s.logout)
	in.HandleFunc("GET /api/me", s.me)
	in.HandleFunc("POST /api/active", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	in.HandleFunc("GET /api/roots", s.roots)
	in.HandleFunc("GET /api/tree", s.tree)
	in.HandleFunc("GET /api/ls", s.ls)
	in.HandleFunc("GET /api/settings", s.getSettings)
	in.HandleFunc("PUT /api/settings", s.putSettings)
	s.registerLibraries(in)
	s.registerMedia(in)
	s.registerDocs(in)
	in.HandleFunc("POST /api/zip", s.postZip)
	in.HandleFunc("GET /api/zip", s.getZip)
	in.HandleFunc("GET /api/offline/manifest", s.manifest) // offline.go
	s.registerWatch(in)
	s.registerMarks(in)
	s.registerLists(in)
	s.registerWorks(in)
	s.registerJAVSubs(in)
	s.registerSearch(in)
	s.registerLines(in)
	s.registerWorkPage(in)
	s.registerCovers(in)
	s.registerServices(in)
	s.registerSubtitles(in)
	s.registerFiles(in)
	s.registerSubs(in)
	s.registerHear(in)
	s.registerSound(in)
	s.registerPieces(in)
	s.registerHelpers(in)
	s.registerHome(in)
	s.registerPick(in)
	s.registerSurprise(in)
	s.registerSeries(in)
	s.registerSchedule(in)
	s.registerAhead(in)
	s.registerLog(in)
	s.registerBookmarks(in)
	s.registerUsers(in)
	s.registerFollows(in)
	in.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, http.StatusNotFound, "not found")
	})
	return s.logged(in)
}

// asks are requests that only read; they are sent as POST for the length of
// what they ask about.
var asks = map[string]bool{"/api/adult": true, "/api/lengths": true}

// used notes that someone is using the app. The page says so itself, with
// POST /api/active on a touch or a key, and playback by saving its place: an
// open page that nobody looks at also asks for things, above all whenever
// background work has found something.
func used(g *idle.Gate, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !asks[r.URL.Path] {
			g.Touch()
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

// writeOffline answers 409 for content on an offline volume.
func writeOffline(w http.ResponseWriter, vol string) {
	writeJSON(w, http.StatusConflict, map[string]string{"error": "offline", "volume": vol})
}

// decodeBody reads a size-limited JSON body into v.
func decodeBody(w http.ResponseWriter, r *http.Request, v any, strict bool) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	dec := json.NewDecoder(r.Body)
	if strict {
		dec.DisallowUnknownFields()
	}
	if err := dec.Decode(v); err != nil {
		var mb *http.MaxBytesError
		if errors.As(err, &mb) {
			writeErr(w, http.StatusRequestEntityTooLarge, "request body too large")
		} else {
			writeErr(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		}
		return false
	}
	if _, err := dec.Token(); err != io.EOF {
		writeErr(w, http.StatusBadRequest, "invalid JSON: trailing data")
		return false
	}
	return true
}

func (s *server) getSetup(w http.ResponseWriter, r *http.Request) {
	need, err := s.Auth.NeedsSetup()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"needsSetup": need})
}

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func clientIP(r *http.Request) string {
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil && host != "" {
		return host
	}
	if r.RemoteAddr == "" {
		return "unknown"
	}
	return r.RemoteAddr
}

func (s *server) authFail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, auth.ErrBadCredentials):
		writeErr(w, http.StatusUnauthorized, "invalid username or password")
	case errors.Is(err, auth.ErrManyCodes):
		writeErr(w, http.StatusTooManyRequests, strings.TrimPrefix(err.Error(), "auth: "))
	case errors.Is(err, auth.ErrThrottled):
		writeErr(w, http.StatusTooManyRequests, "too many attempts, try again in a minute")
	case errors.Is(err, auth.ErrCodeNeeded), errors.Is(err, auth.ErrWrongCode): // needsCode: the page asks for one
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": strings.TrimPrefix(err.Error(), "auth: "), "needsCode": true})
	case errors.Is(err, auth.ErrWeakPassword), errors.Is(err, auth.ErrBadUsername):
		writeErr(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, auth.ErrSetupDone):
		writeErr(w, http.StatusConflict, "setup already completed")
	default:
		slog.Error("auth request failed", "err", err)
		writeErr(w, http.StatusInternalServerError, "internal error")
	}
}

func (s *server) postSetup(w http.ResponseWriter, r *http.Request) {
	var c credentials
	if !decodeBody(w, r, &c, false) {
		return
	}
	tok, csrf, _, err := s.Auth.CreateFirstAdmin(c.Username, c.Password)
	if err != nil {
		s.authFail(w, err)
		return
	}
	auth.SetCookie(w, r, tok)
	writeJSON(w, http.StatusOK, map[string]string{"csrf": csrf})
}

func (s *server) postLogin(w http.ResponseWriter, r *http.Request) {
	var c struct {
		credentials
		Code string `json:"code"` // two-step login
	}
	if !decodeBody(w, r, &c, false) {
		return
	}
	tok, csrf, _, err := s.Auth.LoginCode(c.Username, c.Password, c.Code, clientIP(r))
	if err != nil {
		s.authFail(w, err)
		return
	}
	auth.SetCookie(w, r, tok)
	writeJSON(w, http.StatusOK, map[string]string{"csrf": csrf})
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(auth.CookieName); err == nil {
		if err := s.Auth.Logout(c.Value); err != nil {
			writeErr(w, http.StatusInternalServerError, "internal error")
			return
		}
		s.sessionsEnded()
	}
	auth.ClearCookie(w, r)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *server) me(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFrom(r.Context())
	c, cerr := r.Cookie(auth.CookieName)
	if !ok || cerr != nil {
		writeErr(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	csrf, err := s.Auth.CSRF(c.Value)
	if err != nil {
		writeErr(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	otp, spare, err := s.Auth.OTPState(u.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"username": u.Username, "isAdmin": u.IsAdmin, "csrf": csrf, "otp": otp, "otpCodes": spare})
}
