package pieces

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/davidho/media-explorer/internal/jumps"
)

var film struct {
	once   sync.Once
	path   string
	points jumps.Points
}

// testFilm is 40 s with a keyframe every 6 s, made once for all tests.
func testFilm(t *testing.T) (string, jumps.Points) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	film.once.Do(func() {
		dir, _ := os.MkdirTemp("", "pieces")
		p := filepath.Join(dir, "film.mkv")
		out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=160x90:r=24000/1001:d=40", "-f", "lavfi", "-i", "sine=d=40",
			"-c:v", "libx264", "-preset", "veryfast", "-bf", "3", "-g", "144", "-sc_threshold", "0", "-c:a", "aac", p).CombinedOutput()
		if err != nil {
			t.Logf("%v %s", err, out)
			return
		}
		probe := func(ctx context.Context, args ...string) ([]byte, error) {
			return exec.CommandContext(ctx, "ffprobe", args...).Output()
		}
		film.points, _ = jumps.ReadIndex(context.Background(), probe, p)
		film.path = p
	})
	if film.path == "" {
		t.Skip("this ffmpeg can't make the test film")
	}
	return film.path, film.points
}

func TestMain(m *testing.M) {
	code := m.Run()
	if film.path != "" {
		os.RemoveAll(filepath.Dir(film.path))
	}
	os.Exit(code)
}

func args(path string, from int64, codec ...string) [][]string {
	a := []string{"-nostdin", "-v", "error", "-noaccurate_seek", "-ss", strconv.FormatFloat(float64(from)/1000, 'f', 3, 64), "-copyts", "-start_at_zero", "-i", path, "-map", "0:v:0", "-map", "0:a:0"}
	return [][]string{append(append(a, codec...), Output()...)}
}

func setup(t *testing.T) (*Streamer, Spec) {
	path, points := testFilm(t)
	ctx, stop := context.WithCancel(context.Background())
	s, err := New(ctx, filepath.Join(t.TempDir(), "pieces"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stop(); s.Wait() })
	return s, Spec{Key: "k", Copy: true, Points: points, Lead: 140, Slots: make(chan struct{}, 2), Same: func() bool { return true },
		Args: func(from int64) [][]string { return args(path, from, "-c", "copy") }}
}

func get(t *testing.T, s *Streamer, sp Spec, viewer string, at int64) (start, end int64, last bool, body []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	r, err := s.Get(ctx, sp, Request{Viewer: viewer, T: at})
	if err != nil {
		t.Fatalf("at %d: %v", at, err)
	}
	defer r.Close()
	var b bytes.Buffer
	b.Write(r.Head())
	if err := r.Copy(ctx, &b, func() {}); err != nil {
		t.Fatalf("copy %d: %v", at, err)
	}
	if end, last, err = r.End(ctx); err != nil {
		t.Fatal(err)
	}
	return r.Start(), end, last, b.Bytes()
}

func (s *Streamer) running() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, st := range s.streams {
		n += len(st.runs)
	}
	return n
}

func eventually(t *testing.T, what string, f func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if f() {
			return
		}
	}
	t.Fatal("never: " + what)
}

func TestCopyThrough(t *testing.T) {
	s, sp := setup(t)
	if len(sp.Points) != 7 {
		t.Fatal(sp.Points)
	}
	at, n := int64(0), 0
	for {
		start, end, last, body := get(t, s, sp, "a", at)
		if at > 0 && start != at {
			t.Fatalf("piece begins at %d, not %d", start, at)
		}
		out, err := exec.Command("ffprobe", "-v", "error", "-i", write(t, body), "-show_entries", "stream=codec_type", "-of", "csv=p=0").CombinedOutput()
		if err != nil || !strings.Contains(string(out), "video") || !strings.Contains(string(out), "audio") {
			t.Fatalf("piece %d: %v %s", n, err, out)
		}
		n++
		if at = end; last {
			break
		}
	}
	if n != 7 || at < 39_900 || at > 40_200 {
		t.Fatalf("%d pieces to %d", n, at)
	}
	if _, err := s.Get(t.Context(), sp, Request{Viewer: "a", T: at}); err != io.EOF {
		t.Fatalf("after the end: %v", err)
	}
}

func write(t *testing.T, b []byte) string {
	p := filepath.Join(t.TempDir(), "p.mp4")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestJump(t *testing.T) {
	s, sp := setup(t)
	for _, known := range []bool{true, false} {
		sp.Key = strconv.FormatBool(known)
		if !known {
			sp.Points = nil
		}
		start, end, _, _ := get(t, s, sp, "a", 26_000)
		if start < 23_900 || start > 24_100 || end < 29_900 || end > 30_100 {
			t.Fatalf("known %v: %d to %d", known, start, end)
		}
		// Back to what another run has to make, up to where the first began.
		at := int64(13_000)
		for i := 0; i < 2; i++ {
			_, at, _, _ = get(t, s, sp, "a", at)
		}
		if at != start {
			t.Fatalf("the runs don't meet: %d and %d", at, start)
		}
	}
	// Past the end there is nothing.
	if _, err := s.Get(t.Context(), sp, Request{Viewer: "a", T: 90_000}); err != io.EOF {
		// A copy lands on the last keyframe: also fine, as long as it answers.
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestConvertedMeets(t *testing.T) {
	s, sp := setup(t)
	path, _ := testFilm(t)
	sp.Copy, sp.Points = false, nil
	sp.Args = func(from int64) [][]string {
		a := args(path, from, "-c:v", "libx264", "-preset", "ultrafast", "-force_key_frames", Keyframes(from), "-c:a", "aac")[0]
		var out []string
		for _, x := range a {
			if x != "-noaccurate_seek" {
				out = append(out, x)
			}
		}
		return [][]string{out}
	}
	start, end, _, _ := get(t, s, sp, "a", 17_500)
	if start < 17_500 || start > 17_560 || end < 20_000 || end > 20_090 {
		t.Fatalf("%d to %d", start, end)
	}
	first, next, _, _ := get(t, s, sp, "a", 12_100)
	_, next, _, _ = get(t, s, sp, "a", next)
	if first < 12_100 || first > 12_145 || next < end-90 || next > end+90 {
		t.Fatalf("begins %d; next cut %d, other run %d", first, next, end)
	}
}

func TestOneRunPerViewer(t *testing.T) {
	s, sp := setup(t)
	s.Ahead = 1000 // so runs wait instead of ending
	get(t, s, sp, "a", 0)
	get(t, s, sp, "b", 1)
	if n := s.running(); n != 1 {
		t.Fatalf("two at the same spot: %d runs", n)
	}
	get(t, s, sp, "a", 25_000)
	if n := s.running(); n != 2 {
		t.Fatalf("one jumped away: %d runs", n)
	}
	s.Leave("a")
	eventually(t, "the run of who left ends", func() bool { return s.running() == 1 })
	s.Leave("b")
	eventually(t, "all end", func() bool { return s.running() == 0 && len(sp.Slots) == 0 })
	// Rapid jumps leave one.
	for i := 0; i < 8; i++ {
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
		if r, err := s.Get(ctx, sp, Request{Viewer: "a", T: int64(30_000 - i*3500)}); err == nil {
			r.Close()
		}
		cancel()
	}
	get(t, s, sp, "a", 14_000)
	eventually(t, "one is left", func() bool { return s.running() == 1 && len(sp.Slots) == 1 })
}

func TestGivesWayAndParks(t *testing.T) {
	s, sp := setup(t)
	sp.Slots = make(chan struct{}, 1)
	s.Ahead = 13_000
	get(t, s, sp, "a", 0)
	other := sp
	other.Key = "other"
	get(t, s, other, "b", 0) // a is far enough ahead to give way
	if len(sp.Slots) != 1 {
		t.Fatal(len(sp.Slots))
	}
	s.mu.Lock()
	s.Parked = 50 * time.Millisecond
	for _, st := range s.streams {
		st.changed()
	}
	s.mu.Unlock()
	eventually(t, "a run nobody needs ends", func() bool { return s.running() == 0 && len(sp.Slots) == 0 })
	if at, _, _, _ := get(t, s, other, "b", 0); at > 100 {
		t.Fatal(at)
	}
	// Busy: nobody gives way.
	sp.Slots <- struct{}{}
	s.SlotWait = 50 * time.Millisecond
	if _, err := s.Get(t.Context(), sp, Request{Viewer: "c", T: 30_000}); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	<-sp.Slots
}

func TestLimitAndTidy(t *testing.T) {
	s, sp := setup(t)
	s.Limit = 1
	at := int64(0)
	for i := 0; i < 5; i++ {
		_, at, _, _ = get(t, s, sp, "a", at)
	}
	if start, _, _, _ := get(t, s, sp, "a", 0); start > 100 {
		t.Fatal("a deleted piece is made again")
	}
	s.Leave("a")
	eventually(t, "ended", func() bool { return s.running() == 0 })
	s.tidy(time.Now().Add(time.Hour))
	if left, _ := os.ReadDir(s.dir); len(left) != 0 || s.bytes != 0 {
		t.Fatalf("%v, %d bytes", left, s.bytes)
	}
}

func TestChangedAndFailed(t *testing.T) {
	s, sp := setup(t)
	same := true
	sp.Same = func() bool { return same }
	get(t, s, sp, "a", 0)
	same = false
	r, err := s.Get(t.Context(), sp, Request{Viewer: "a", T: 30_000})
	if err == nil {
		_, _, err = r.End(t.Context())
		r.Close()
	}
	if err == nil {
		t.Fatal("a changed file must not go on")
	}
	bad := sp
	bad.Key = "bad"
	bad.Args = func(int64) [][]string { return [][]string{{"-i", "nowhere.mkv", "-f", "null", "-"}} }
	if _, err := s.Get(t.Context(), bad, Request{Viewer: "a"}); !errors.Is(err, ErrFailed) {
		t.Fatal(err)
	}
	if n := len(sp.Slots); n != 0 {
		eventually(t, "slots free", func() bool { return len(sp.Slots) == 0 })
	}
}

func TestDamagedStream(t *testing.T) {
	for _, b := range [][]byte{nil, make([]byte, 8), []byte("\x00\x00\x00\x09moov1"), []byte("\x00\x00\x00\x01mdat\xff\xff\xff\xff\xff\xff\xff\xff")} {
		w := &writer{s: &Streamer{}, r: &run{st: &stream{news: make(chan struct{})}}}
		_ = w.copy(t.Context(), bytes.NewReader(b))
	}
}
