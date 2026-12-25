package colab

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/davidho/media-explorer/internal/hear"
)

// The program Colab runs is the one people run at home.
func TestSameServer(t *testing.T) {
	b, err := os.ReadFile("../../tools/asmr/server.py")
	if errors.Is(err, os.ErrNotExist) {
		t.Skip("tools are not here")
	}
	if strings.ReplaceAll(string(b), "\r\n", "\n") != strings.ReplaceAll(string(serverPy), "\r\n", "\n") {
		t.Fatal("copy tools/asmr/server.py to internal/colab/asmr_server.py")
	}
}

func TestRunner(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	ctx := context.Background()
	r := &Runner{Program: "python", Home: t.TempDir()}
	wav := filepath.Join(t.TempDir(), "part.wav")
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "anullsrc=r=16000:cl=mono", "-t", "1", wav).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	var mu sync.Mutex
	var said []string
	came := make(chan struct{}, 9)
	r.OnReady = func() { came <- struct{}{} }
	answers := map[string]func() (string, error){}
	r.run = func(_ context.Context, args ...string) (string, error) {
		what := args[0]
		if what == "exec" {
			what = strings.TrimSuffix(filepath.Base(args[4]), "-run.py")
		}
		mu.Lock()
		said = append(said, what)
		mu.Unlock()
		if f := answers[what]; f != nil {
			return f()
		}
		return map[string]string{"setup": "pip says\nME-READY\n", "part": `ME-LINES:[{"start":1.5,"end":2,"text":"\u665a\u5b89"}]` + "\n"}[what], nil
	}
	did := func(want string) {
		t.Helper()
		for range 500 { // until a start that goes on is over
			r.mu.Lock()
			over := r.cancel == nil
			r.mu.Unlock()
			if over {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		r.op.Lock()
		defer r.op.Unlock()
		if got := strings.Join(said, " "); got != want {
			t.Fatalf("%q, want %q", got, want)
		}
		said = nil
	}
	// Nobody signed in: nothing is asked.
	if err := r.Start(); !errors.Is(err, hear.ErrUnreachable) {
		t.Fatal(err)
	}
	did("")
	os.WriteFile(r.mark("signed-in"), nil, 0o600)
	if err := r.Start(); !errors.Is(err, hear.ErrStarting) {
		t.Fatal(err)
	}
	<-came
	did("new upload setup")
	if err := r.Start(); err != nil {
		t.Fatal(err)
	}
	got, err := r.Hear(ctx, wav)
	if err != nil || len(got) != 1 || got[0] != (hear.Line{Start: 1500, End: 2000, Text: "晚安"}) {
		t.Fatal(got, err)
	}
	did("upload part")
	// Google ended the session: another takes its place.
	gone := func() (string, error) { return "Session appears to be lost", errors.New("exit status 1") }
	answers["part"] = gone
	if _, err := r.Hear(ctx, wav); !errors.Is(err, hear.ErrStarting) {
		t.Fatal(err)
	}
	did("upload part stop new upload setup")
	// The same again at once: it may be the part, so that counts, and Google is left alone.
	if _, err := r.Hear(ctx, wav); err == nil || errors.Is(err, hear.ErrStarting) || errors.Is(err, hear.ErrUnreachable) {
		t.Fatal(err)
	}
	did("upload part stop")
	if err := r.Start(); !errors.Is(err, hear.ErrUnreachable) || r.Status().Problem != msgOdd {
		t.Fatal(err)
	}
	// A model that fails twice in a row gets another card.
	r.TryNow()
	r.Start()
	did("new upload setup")
	answers["part"] = func() (string, error) { return "ME-FAILED:ValueError\n", nil }
	for _, want := range []string{"upload part", "upload part stop"} {
		if _, err := r.Hear(ctx, wav); err == nil || errors.Is(err, hear.ErrUnreachable) {
			t.Fatal(err)
		}
		did(want)
	}
	// There is no card: left alone, longer each time until a part was done.
	answers["new"] = func() (string, error) {
		return "[colab] Allocation refused (precondition failed).", errors.New("exit status 1")
	}
	r.Start()
	did("new stop")
	st := r.Status()
	if st.Problem != msgLimit || time.Until(time.UnixMilli(st.NextAt)) < 29*time.Minute || st.Ready || st.Step != "" {
		t.Fatalf("%+v", st)
	}
	if err := r.Start(); !errors.Is(err, hear.ErrUnreachable) {
		t.Fatal(err)
	}
	did("")
	// The sign-in ended: it is not tried again by itself.
	r.TryNow()
	answers["new"] = func() (string, error) { return "", errSignIn }
	r.Start()
	did("new stop")
	if st := r.Status(); st.SignedIn || st.Problem != msgSignIn || st.NextAt != 0 {
		t.Fatalf("%+v", st)
	}
	// Signed out while a card is asked for: it is given back once it is there.
	os.WriteFile(r.mark("signed-in"), nil, 0o600)
	asked, goOn := make(chan struct{}), make(chan struct{})
	answers["new"] = func() (string, error) { close(asked); <-goOn; return "", nil }
	r.Start()
	<-asked
	r.SignOut()
	if r.SignedIn() {
		t.Fatal("still signed in")
	}
	close(goOn)
	for range 300 {
		mu.Lock()
		n := len(said)
		mu.Unlock()
		if n == 3 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	did("new stop logout")
	// One that can't be stopped stays written down.
	os.WriteFile(r.mark("session"), nil, 0o600)
	answers["stop"] = func() (string, error) { return "no network", errors.New("exit status 1") }
	r.stop(ctx)
	if _, err := os.Stat(r.mark("session")); err != nil {
		t.Fatal(err)
	}
	delete(answers, "stop")
	r.stop(ctx)
	if _, err := os.Stat(r.mark("session")); err == nil {
		t.Fatal("still written down")
	}
	if err := r.Code("x"); !errors.Is(err, ErrNoSignIn) {
		t.Fatal(err)
	}
	if s := end("wss://x?token=" + strings.Repeat("aB3", 30)); strings.Contains(s, "aB3") {
		t.Fatal(s)
	}
}
