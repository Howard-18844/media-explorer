// Package colab has the ASMR model listen on a graphics card of Google Colab,
// through Google's own command-line tool and one Google account, for while the
// computer at home is off. Google may end a session or give none at any time:
// a session that ended is started anew, and after a refusal it is left alone
// for a while. Nothing here ever pays.
package colab

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/davidho/media-explorer/internal/hear"
)

//go:embed tool.py
var toolPy []byte

//go:embed setup.py
var setupPy string

//go:embed part.py
var partPy string

// The same file as tools/asmr/server.py; a test compares them.
//
//go:embed asmr_server.py
var serverPy []byte

const (
	session   = "media-explorer"
	idleStop  = 5 * time.Minute // without work before the card is given back
	firstRest = 15 * time.Minute
	mostRest  = 4 * time.Hour
	codeWait  = 10 * time.Minute // for the user to sign in

	stepCard  = "Asking Google for a graphics card."
	stepModel = "Putting the model on it, which takes a few minutes."

	msgLimit   = "Google gives this account no free graphics card right now. It is tried again later."
	msgNew     = "Google gave no graphics card. If this account has never used Colab, open colab.research.google.com once and accept its terms."
	msgOdd     = "Google Colab did not work as expected. It is tried again later."
	msgSignIn  = "Sign in to Google again."
	msgBadCode = "Google did not accept the code. Start the sign-in again."
)

var (
	// ErrBadCode: the sign-in did not work.
	ErrBadCode = errors.New(msgBadCode)
	// ErrNoSignIn: a code came without a sign-in waiting for it.
	ErrNoSignIn = errors.New("Start the sign-in again.")

	errSignIn = errors.New("signed out")
	errOdd    = errors.New("the tool failed")
)

// Runner holds at most one session. Program "" means the tool is not installed.
type Runner struct {
	Program string // the Python that has the tool
	Home    string // its files: the sign-in and the session
	FFmpeg  string // "": "ffmpeg"
	OnReady func() // a session is there; nil: nobody is told

	// run is the tool; tests replace it. It answers all the tool said.
	run func(ctx context.Context, args ...string) (string, error)

	op sync.Mutex // one thing at a time on the session

	mu       sync.Mutex
	open     bool               // there may be a session
	ready    bool               // with the model in it
	closed   bool               // the server is ending
	cancel   context.CancelFunc // of a start that goes on; nil: none does
	stops    int                // that did not work, in a row
	lost     int                // sessions that ended at a part, in a row
	failed   int                // parts the model failed at, in a row
	step     string
	problem  string
	rest     time.Duration
	restTill time.Time
	used     time.Time
	parts    int
	signing  *signIn
}

type signIn struct {
	in     io.WriteCloser
	done   chan error
	cancel context.CancelFunc
}

// Status is what the settings show.
type Status struct {
	Program  bool   `json:"program"`
	SignedIn bool   `json:"signedIn"`
	Ready    bool   `json:"ready"`             // a session runs, with the model
	Step     string `json:"step,omitempty"`    // what is being done to get there
	Problem  string `json:"problem,omitempty"` // why there is none
	NextAt   int64  `json:"nextAt,omitempty"`  // when it is tried again (ms)
}

func (r *Runner) Status() Status {
	in := r.SignedIn()
	r.mu.Lock()
	defer r.mu.Unlock()
	s := Status{Program: r.Program != "", SignedIn: in, Ready: r.ready, Step: r.step, Problem: r.problem}
	if time.Now().Before(r.restTill) {
		s.NextAt = r.restTill.UnixMilli()
	}
	return s
}

func (r *Runner) mark(name string) string { return filepath.Join(r.Home, name) }

// SignedIn reports whether an account was signed in.
func (r *Runner) SignedIn() bool {
	_, err := os.Stat(r.mark("signed-in"))
	return err == nil && r.Program != ""
}

func (r *Runner) command(ctx context.Context, args ...string) (*exec.Cmd, error) {
	if err := os.MkdirAll(r.Home, 0o700); err != nil {
		return nil, err
	}
	tool := r.mark("tool.py")
	if err := os.WriteFile(tool, toolPy, 0o600); err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, r.Program, append([]string{tool}, args...)...)
	cmd.WaitDelay = 5 * time.Second
	cmd.Dir = r.Home
	// Only what it needs: this server's own settings are no business of it.
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + r.Home, "LANG=C.UTF-8", "PYTHONUNBUFFERED=1", "NO_COLOR=1",
		"PYTHON_KEYRING_BACKEND=keyrings.alt.file.PlaintextKeyring", "COLAB_CLI_REQUEST_TIMEOUT=120"}
	return cmd, nil
}

func (r *Runner) tool(ctx context.Context, args ...string) (string, error) {
	if r.run != nil {
		return r.run(ctx, args...)
	}
	cmd, err := r.command(ctx, args...)
	if err != nil {
		return "", err
	}
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err = cmd.Run() // without a sign-in it asks for a code and gets none
	if ctx.Err() != nil {
		return out.String(), ctx.Err()
	}
	if strings.Contains(out.String(), "Enter the authorization code") || strings.Contains(out.String(), "RefreshError") {
		return "", errSignIn
	}
	return out.String(), err
}

var linkRe = regexp.MustCompile(`https://accounts\.google\.com/\S+`)

// SignIn starts signing in and answers the page on which the user does it.
func (r *Runner) SignIn() (string, error) {
	if !r.op.TryLock() { // still signing out, say
		return "", errOdd
	}
	defer r.op.Unlock()
	r.dropSignIn()
	ctx, cancel := context.WithTimeout(context.Background(), codeWait)
	cmd, err := r.command(ctx, "logout")
	if err == nil {
		cmd.Run() // or it would not ask
		os.Remove(r.mark("signed-in"))
		cmd, err = r.command(ctx, "sessions")
	}
	if err != nil {
		cancel()
		return "", err
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return "", err
	}
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	if err := cmd.Start(); err != nil {
		cancel()
		return "", err
	}
	s := &signIn{in: in, done: make(chan error, 1), cancel: cancel}
	go func() {
		err := cmd.Wait()
		pw.Close()
		cancel()
		s.done <- err
	}()
	link := make(chan string, 1)
	go func() {
		defer close(link)
		sc := bufio.NewScanner(pr)
		sc.Buffer(nil, 1<<20)
		sent := false
		for sc.Scan() {
			if l := linkRe.FindString(sc.Text()); l != "" && !sent {
				link <- l
				sent = true
			}
		}
		io.Copy(io.Discard, pr)
	}()
	select {
	case l := <-link:
		if l == "" {
			cancel()
			return "", errOdd
		}
		r.mu.Lock()
		r.signing = s
		r.mu.Unlock()
		return l, nil
	case <-time.After(time.Minute):
		cancel()
		return "", errOdd
	}
}

func (r *Runner) dropSignIn() {
	r.mu.Lock()
	s := r.signing
	r.signing = nil
	r.mu.Unlock()
	if s != nil {
		s.cancel()
	}
}

// Code ends the sign-in with what Google showed the user.
func (r *Runner) Code(code string) error {
	r.mu.Lock()
	s := r.signing
	r.signing = nil
	r.mu.Unlock()
	if s == nil {
		return ErrNoSignIn
	}
	defer s.cancel()
	io.WriteString(s.in, code+"\n")
	s.in.Close()
	select {
	case err := <-s.done:
		if err != nil {
			return ErrBadCode
		}
	case <-time.After(2 * time.Minute):
		return ErrBadCode
	}
	if err := os.WriteFile(r.mark("signed-in"), nil, 0o600); err != nil {
		return err
	}
	r.mu.Lock()
	r.problem, r.rest, r.restTill = "", 0, time.Time{}
	r.mu.Unlock()
	return nil
}

// SignOut forgets the account. Giving the card back may take a while when one
// is just being asked for, so that is not waited for.
func (r *Runner) SignOut() {
	r.dropSignIn()
	r.mu.Lock()
	if r.cancel != nil {
		r.cancel()
	}
	r.mu.Unlock()
	r.signedOut("")
	go func() {
		r.op.Lock()
		defer r.op.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		r.stop(ctx)
		if _, err := r.tool(ctx, "logout"); err != nil {
			slog.Warn("signing out of Google Colab", "err", err)
		}
	}()
}

func (r *Runner) signedOut(problem string) {
	os.Remove(r.mark("signed-in"))
	r.mu.Lock()
	r.problem, r.rest, r.restTill = problem, 0, time.Time{}
	r.mu.Unlock()
}

// TryNow forgets that Google refused lately: somebody asks for it.
func (r *Runner) TryNow() {
	r.mu.Lock()
	r.restTill = time.Time{}
	r.mu.Unlock()
}

// Start sees to a session with the model in it. That takes some minutes, so it
// goes on by itself: hear.ErrStarting until it is there (then OnReady is
// called), hear.ErrUnreachable when there can be none now.
func (r *Runner) Start() error {
	in := r.SignedIn()
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case r.ready:
		return nil
	case r.cancel != nil:
		return hear.ErrStarting
	case !in || r.closed || time.Now().Before(r.restTill):
		return hear.ErrUnreachable
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	r.step = stepCard
	go func() {
		r.op.Lock()
		err := r.start(ctx)
		r.op.Unlock()
		cancel()
		r.mu.Lock()
		r.cancel, r.step = nil, ""
		r.mu.Unlock()
		if err == nil && r.OnReady != nil {
			r.OnReady()
		}
	}()
	return hear.ErrStarting
}

func (r *Runner) start(ctx context.Context) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	// Known to be ours before it is there, so it is given back whatever happens.
	if err := os.WriteFile(r.mark("session"), nil, 0o600); err != nil {
		return err
	}
	// Not ended half way: there could be a session nobody knows of.
	nctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Minute)
	out, err := r.tool(nctx, "new", "-s", session, "--gpu", "T4")
	cancel()
	if err == nil && ctx.Err() == nil {
		r.mu.Lock()
		r.open, r.used, r.step = true, time.Now(), stepModel
		r.mu.Unlock()
		out, err = r.setUp(ctx)
		if err == nil && strings.Contains(out, "ME-READY") {
			r.mu.Lock()
			r.ready, r.used, r.problem = true, time.Now(), ""
			r.mu.Unlock()
			return nil
		}
	}
	if ctx.Err() != nil {
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		r.stop(sctx)
		return ctx.Err()
	}
	return r.refused(ctx, out, err)
}

func (r *Runner) setUp(ctx context.Context) (string, error) {
	server := r.mark("asmr_server.py")
	if err := os.WriteFile(server, serverPy, 0o600); err != nil {
		return "", err
	}
	if out, err := r.tool(ctx, "upload", "-s", session, server, "content/asmr_server.py"); err != nil {
		return out, err
	}
	sctx, cancel := context.WithTimeout(ctx, 25*time.Minute)
	defer cancel()
	return r.exec(sctx, "setup-run.py", setupPy, 900)
}

// exec runs code in the session; quiet is how many seconds it may say nothing.
func (r *Runner) exec(ctx context.Context, name, code string, quiet int) (string, error) {
	file := r.mark(name)
	if err := os.WriteFile(file, []byte(code), 0o600); err != nil {
		return "", err
	}
	return r.tool(ctx, "exec", "-s", session, "-f", file, "--timeout", strconv.Itoa(quiet))
}

// refused gives the session back and leaves Google alone for a while.
func (r *Runner) refused(ctx context.Context, out string, err error) error {
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancel()
	r.stop(sctx)
	if errors.Is(err, errSignIn) {
		r.signedOut(msgSignIn)
		return hear.ErrUnreachable
	}
	problem := msgOdd
	switch {
	case strings.Contains(out, "Allocation refused"), strings.Contains(out, "rejected accelerator"), strings.Contains(out, "ME-NOCARD"):
		problem = msgLimit
	case strings.Contains(out, "while allocating"):
		problem = msgNew
	default:
		slog.Warn("Google Colab did not work", "err", err, "said", end(out))
	}
	r.mu.Lock()
	r.rest = min(max(2*r.rest, firstRest), mostRest)
	r.problem, r.restTill = problem, time.Now().Add(r.rest)
	r.mu.Unlock()
	return hear.ErrUnreachable
}

var secretRe = regexp.MustCompile(`[A-Za-z0-9_\-.=%/+]{40,}`)

// end is the end of what the tool said, without anything that may be a key.
func end(s string) string {
	s = secretRe.ReplaceAllString(strings.ToValidUTF8(strings.TrimSpace(s), ""), "…")
	if len(s) > 600 {
		s = strings.ToValidUTF8(s[len(s)-600:], "")
	}
	return s
}

// stop gives the graphics card back.
func (r *Runner) stop(ctx context.Context) {
	r.mu.Lock()
	r.open, r.ready = false, false
	r.mu.Unlock()
	if _, err := os.Stat(r.mark("session")); err != nil {
		return
	}
	out, err := r.tool(ctx, "stop", "-s", session)
	gone := err == nil || errors.Is(err, errSignIn) || strings.Contains(strings.ToLower(out), "not found")
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stops++; gone || r.stops >= 10 { // Google ends what is not used by itself
		os.Remove(r.mark("session"))
		r.stops = 0
	}
}

// Hear has one part written down, on a session that Start got ready. When
// Google ended it meanwhile, another is started.
func (r *Runner) Hear(ctx context.Context, wav string) ([]hear.Line, error) {
	r.op.Lock()
	defer r.op.Unlock()
	r.mu.Lock()
	ready := r.ready
	r.mu.Unlock()
	if !ready {
		return nil, r.Start()
	}
	sound := strings.TrimSuffix(wav, filepath.Ext(wav)) + ".flac" // half the size, and nothing is lost
	ffmpeg := r.FFmpeg
	if ffmpeg == "" {
		ffmpeg = "ffmpeg"
	}
	if err := exec.CommandContext(ctx, ffmpeg, "-nostdin", "-v", "error", "-y", "-i", wav, sound).Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	defer os.Remove(sound)
	out, err := r.part(ctx, sound)
	r.mu.Lock()
	r.used = time.Now()
	r.mu.Unlock()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if _, answer, ok := strings.Cut(out, "ME-LINES:"); ok && err == nil {
		r.mu.Lock()
		r.lost, r.failed, r.rest = 0, 0, 0
		r.mu.Unlock()
		return lines(answer)
	}
	if errors.Is(err, errSignIn) {
		return nil, r.refused(ctx, out, err)
	}
	sctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if _, what, ok := strings.Cut(out, "ME-FAILED:"); ok {
		r.mu.Lock()
		r.failed++
		again := r.failed >= 2 // the card may be what is wrong
		if again {
			r.failed = 0
		}
		r.mu.Unlock()
		if again {
			r.stop(sctx)
		}
		return nil, errors.New("the model failed on Colab: " + strings.TrimSpace(what))
	}
	r.mu.Lock()
	r.lost++
	lost := r.lost
	r.mu.Unlock()
	if lost >= 2 { // twice in a row at the same part: it may be the part
		r.refused(ctx, out, err)
		return nil, errOdd
	}
	slog.Info("the Google Colab session ended, another is started")
	r.stop(sctx)
	return nil, r.Start()
}

func (r *Runner) part(ctx context.Context, sound string) (string, error) {
	r.mu.Lock()
	r.parts++ // a name of its own: one that was given up may still be read
	name := "part-" + strconv.Itoa(r.parts) + ".flac"
	r.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	if out, err := r.tool(ctx, "upload", "-s", session, sound, "content/"+name); err != nil {
		return out, err
	}
	return r.exec(ctx, "part-run.py", strings.ReplaceAll(partPy, "@PART@", name), 600)
}

func lines(answer string) ([]hear.Line, error) {
	var said []struct {
		Start float64 `json:"start"`
		End   float64 `json:"end"`
		Text  string  `json:"text"`
	}
	if err := json.NewDecoder(strings.NewReader(answer)).Decode(&said); err != nil {
		return nil, err
	}
	out := []hear.Line{}
	for _, s := range said {
		out = append(out, hear.Line{Start: int64(s.Start * 1000), End: int64(s.End * 1000), Text: s.Text})
	}
	return out, nil
}

// Run gives the card back when nothing uses it, until ctx ends, and then too.
func (r *Runner) Run(ctx context.Context) {
	if r.Program == "" {
		return
	}
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		if r.op.TryLock() {
			r.mu.Lock()
			// Not open but written down: left from before a restart, or not stopped yet.
			idle := !r.open || time.Since(r.used) > idleStop
			r.mu.Unlock()
			if idle {
				sctx, cancel := context.WithTimeout(ctx, time.Minute)
				r.stop(sctx)
				cancel()
			}
			r.op.Unlock()
		}
		select {
		case <-ctx.Done():
			r.dropSignIn()
			r.mu.Lock()
			r.closed = true
			if r.cancel != nil {
				r.cancel()
			}
			r.mu.Unlock()
			// While a card is being asked for, what is written down stays, for the next start.
			for range 20 {
				if r.op.TryLock() {
					sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					r.stop(sctx)
					cancel()
					r.op.Unlock()
					return
				}
				time.Sleep(100 * time.Millisecond)
			}
			return
		case <-tick.C:
		}
	}
}
