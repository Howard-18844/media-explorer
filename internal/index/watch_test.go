package index

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/idle"
	"github.com/davidho/media-explorer/internal/pathsafe"
	"github.com/fsnotify/fsnotify"
)

func eventually(t *testing.T, d time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

type watchRun struct {
	w     *Watcher
	calls atomic.Int32
	done  chan error
}

// startWatcher launches a Watcher on the env and waits until its startup walk is done.
func startWatcher(t *testing.T, e *env, rescan time.Duration, mutate func(*Watcher)) *watchRun {
	t.Helper()
	wr := &watchRun{done: make(chan error, 1)}
	w := NewWatcher(e.sc, 50*time.Millisecond, 50*time.Millisecond, rescan, nil)
	w.scanDir = func(ctx context.Context, r config.Root, rel string, rec bool) error {
		wr.calls.Add(1)
		return e.sc.ScanDir(ctx, r, rel, rec)
	}
	ready := make(chan struct{})
	var once sync.Once
	w.onReady = func() { once.Do(func() { close(ready) }) }
	if mutate != nil {
		mutate(w)
	}
	wr.w = w
	ctx, cancel := context.WithCancel(context.Background())
	go func() { wr.done <- w.Run(ctx) }()
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		t.Fatal("watcher never became ready")
	}
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-wr.done:
			if err != nil {
				t.Errorf("Run returned %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("Run did not stop after cancel")
		}
	})
	return wr
}

func (e *env) hasRow(t *testing.T, rel string) bool {
	return e.count(t, `SELECT count(*) FROM files WHERE root=? AND rel=?`, e.root.Name, rel) == 1
}

func TestWatcher_NewFileIndexed(t *testing.T) {
	e := setup(t)
	startWatcher(t, e, time.Hour, nil)
	e.write(t, "a.jpg", "x")
	eventually(t, time.Second, "a.jpg row", func() bool { return e.hasRow(t, "a.jpg") })
}

func TestWatcher_DebouncesBurst(t *testing.T) {
	e := setup(t)
	wr := startWatcher(t, e, time.Hour, nil)
	for i := 0; i < 50; i++ {
		e.write(t, "f"+string(rune('a'+i%26))+string(rune('a'+i/26))+".jpg", "x")
	}
	eventually(t, 2*time.Second, "all rows", func() bool {
		return e.count(t, `SELECT count(*) FROM files WHERE kind='image'`) == 50
	})
	time.Sleep(200 * time.Millisecond)
	if n := wr.calls.Load(); n > 3 {
		t.Fatalf("ScanDir called %d times, want <= 3", n)
	}
}

func TestWatcher_WaitsForStableSize(t *testing.T) {
	e := setup(t)
	startWatcher(t, e, time.Hour, nil)
	p := filepath.Join(e.dir, "v.mp4")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	for i := 0; i < 10; i++ {
		time.Sleep(20 * time.Millisecond)
		f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		f.WriteString(strings.Repeat("x", 1024))
		f.Close()
		if n := e.probeJobs(t); n != 0 {
			t.Fatalf("probe job queued while file still growing (i=%d)", i)
		}
	}
	eventually(t, 2*time.Second, "one probe job", func() bool { return e.probeJobs(t) >= 1 })
	time.Sleep(300 * time.Millisecond)
	if n := e.probeJobs(t); n != 1 {
		t.Fatalf("probe jobs = %d, want exactly 1", n)
	}
}

func TestWatcher_NewSubdirWatched(t *testing.T) {
	e := setup(t)
	startWatcher(t, e, time.Hour, nil)
	if err := os.Mkdir(filepath.Join(e.dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	eventually(t, time.Second, "sub row", func() bool { return e.hasRow(t, "sub") })
	time.Sleep(150 * time.Millisecond) // let the new watch be established
	e.write(t, "sub/x.jpg", "x")
	eventually(t, 2*time.Second, "sub/x.jpg row", func() bool { return e.hasRow(t, "sub/x.jpg") })
}

func TestWatcher_RemovedFileDropped(t *testing.T) {
	e := setup(t)
	p := e.write(t, "a.jpg", "x")
	e.scan(t)
	startWatcher(t, e, time.Hour, nil)
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	eventually(t, time.Second, "row removed", func() bool { return !e.hasRow(t, "a.jpg") })
}

func TestWatcher_FallsBackWhenAddFails(t *testing.T) {
	e := setup(t)
	var warns atomic.Int32
	var reason atomic.Value
	wr := startWatcher(t, e, 100*time.Millisecond, func(w *Watcher) {
		w.add = func(string) error { return syscall.ENOSPC }
		w.Warn = func(s string) { warns.Add(1); reason.Store(s) }
	})
	d := wr.w.Degraded()
	if d == "" || !strings.HasPrefix(d, "file watching limited: ") || !strings.HasSuffix(d, "; relying on periodic rescan") {
		t.Fatalf("Degraded() = %q", d)
	}
	e.write(t, "late.jpg", "x")
	eventually(t, 2*time.Second, "rescan indexes late.jpg", func() bool { return e.hasRow(t, "late.jpg") })
	if n := warns.Load(); n != 1 {
		t.Fatalf("Warn called %d times, want 1", n)
	}
	if reason.Load().(string) != d {
		t.Fatalf("warn text %q != degraded %q", reason.Load(), d)
	}
}

func TestWatcher_NotExistAddIsNotDegraded(t *testing.T) {
	e := setup(t)
	wr := startWatcher(t, e, time.Hour, func(w *Watcher) {
		w.add = func(string) error { return os.ErrNotExist }
	})
	if d := wr.w.Degraded(); d != "" {
		t.Fatalf("Degraded() = %q, want empty", d)
	}
}

// A folder the app may not read (e.g. "System Volume Information" or
// lost+found on a drive) is skipped like the scanner skips it; it must not
// switch off live watching for everything else.
func TestWatcher_PermissionDeniedAddIsNotDegraded(t *testing.T) {
	e := setup(t)
	wr := startWatcher(t, e, time.Hour, func(w *Watcher) {
		w.add = func(string) error { return syscall.EACCES }
	})
	if d := wr.w.Degraded(); d != "" {
		t.Fatalf("Degraded() = %q, want empty", d)
	}
}

func TestWatcher_ErrorsChannelDegradesAndRescans(t *testing.T) {
	e := setup(t)
	wr := startWatcher(t, e, time.Hour, nil)
	e.write(t, "z.jpg", "x")
	eventually(t, time.Second, "z row", func() bool { return e.hasRow(t, "z.jpg") })
	wr.w.handleError(fsnotify.ErrEventOverflow)
	if wr.w.Degraded() == "" {
		t.Fatal("expected degraded after watcher error")
	}
}

func TestWatcher_RunStopsOnCancel(t *testing.T) {
	e := setup(t)
	w := NewWatcher(e.sc, 0, 0, 0, nil)
	if w.Debounce != 2*time.Second || w.StableWait != 2*time.Second || w.RescanInterval != time.Hour {
		t.Fatalf("defaults wrong: %v %v %v", w.Debounce, w.StableWait, w.RescanInterval)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Run did not return")
	}
}

func TestWatcher_SymlinkedRootWatched(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	e := setup(t)
	e.root.Path = link
	e.sc.Roots = pathsafe.New([]config.Root{e.root})
	startWatcher(t, e, time.Hour, nil)
	if err := os.WriteFile(filepath.Join(real, "a.jpg"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	eventually(t, 2*time.Second, "a.jpg via symlinked root", func() bool { return e.hasRow(t, "a.jpg") })
}

func TestWatcher_NoConcurrentScansSameDir(t *testing.T) {
	e := setup(t)
	var cur, maxAll atomic.Int32
	var mu sync.Mutex
	perKey := map[string]int{}
	maxKey := 0
	startWatcher(t, e, time.Hour, func(w *Watcher) {
		w.scanDir = func(ctx context.Context, r config.Root, rel string, rec bool) error {
			n := cur.Add(1)
			for {
				m := maxAll.Load()
				if n <= m || maxAll.CompareAndSwap(m, n) {
					break
				}
			}
			mu.Lock()
			perKey[rel]++
			if perKey[rel] > maxKey {
				maxKey = perKey[rel]
			}
			mu.Unlock()
			time.Sleep(40 * time.Millisecond)
			err := e.sc.ScanDir(ctx, r, rel, rec)
			mu.Lock()
			perKey[rel]--
			mu.Unlock()
			cur.Add(-1)
			return err
		}
	})
	for i := 0; i < 5; i++ {
		d := filepath.Join(e.dir, "d"+string(rune('a'+i)))
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(d, "x.jpg"), []byte("x"), 0o644)
	}
	eventually(t, 3*time.Second, "all rows", func() bool {
		return e.count(t, `SELECT count(*) FROM files WHERE kind='image'`) == 5
	})
	time.Sleep(300 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if maxKey != 1 || maxAll.Load() != 1 {
		t.Fatalf("concurrency: per-key max %d, overall max %d, want 1/1", maxKey, maxAll.Load())
	}
}

func TestWatcher_InitialScanAllNeverOverlapsEventScans(t *testing.T) {
	e := setup(t)
	var cur, maxAll atomic.Int32
	enter := func() {
		n := cur.Add(1)
		for {
			m := maxAll.Load()
			if n <= m || maxAll.CompareAndSwap(m, n) {
				break
			}
		}
	}
	wr := startWatcher(t, e, time.Hour, func(w *Watcher) {
		w.scanDir = func(ctx context.Context, r config.Root, rel string, rec bool) error {
			enter()
			defer cur.Add(-1)
			time.Sleep(20 * time.Millisecond)
			return e.sc.ScanDir(ctx, r, rel, rec)
		}
		w.scanAll = func(ctx context.Context) error {
			enter()
			defer cur.Add(-1)
			time.Sleep(150 * time.Millisecond)
			return e.sc.ScanAll(ctx)
		}
	})
	done := make(chan error, 3)
	for i := 0; i < 3; i++ {
		go func() { done <- wr.w.ScanAll(context.Background()) }()
	}
	for i := 0; i < 3; i++ {
		d := filepath.Join(e.dir, "d"+string(rune('a'+i)))
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(d, "x.jpg"), []byte("x"), 0o644)
	}
	for i := 0; i < 3; i++ {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	eventually(t, 3*time.Second, "all rows", func() bool {
		return e.count(t, `SELECT count(*) FROM files WHERE kind='image'`) == 3
	})
	time.Sleep(300 * time.Millisecond)
	if m := maxAll.Load(); m != 1 {
		t.Fatalf("overall scan concurrency %d, want 1", m)
	}
}

func TestWatcher_WatchTreeAddsLateRoot(t *testing.T) {
	e := setup(t)
	e.dir = filepath.Join(t.TempDir(), "late")
	e.root.Path = e.dir
	e.sc.Roots = pathsafe.New([]config.Root{e.root})
	wr := startWatcher(t, e, time.Hour, nil)
	if err := os.Mkdir(e.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	wr.w.WatchTree(e.dir)
	ch, unsub := e.bus.Subscribe()
	defer unsub()
	e.write(t, "a.jpg", "x")
	select {
	case ev := <-ch:
		if ev.Type != "dir" || ev.Data != "media" {
			t.Fatalf("event %+v", ev)
		}
	case <-time.After(wr.w.Debounce + time.Second):
		t.Fatal("no dir event for a file in the late root")
	}
}

func TestWatcher_RescanSerialised(t *testing.T) {
	e := setup(t)
	e.write(t, "a/x.jpg", "x")
	var cur, maxAll, dirScans atomic.Int32
	enter := func() func() {
		n := cur.Add(1)
		for m := maxAll.Load(); n > m && !maxAll.CompareAndSwap(m, n); m = maxAll.Load() {
		}
		time.Sleep(20 * time.Millisecond)
		return func() { cur.Add(-1) }
	}
	w := NewWatcher(e.sc, 0, 0, 0, nil)
	w.scanDir = func(ctx context.Context, r config.Root, rel string, rec bool) error {
		defer enter()()
		dirScans.Add(1)
		if rel != "a" || !rec {
			t.Errorf("scanDir(%q, %v)", rel, rec)
		}
		return e.sc.ScanDir(ctx, r, rel, rec)
	}
	w.scanAll = func(ctx context.Context) error {
		defer enter()()
		return e.sc.ScanAll(ctx)
	}
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(2)
		go func() { defer wg.Done(); w.ScanAll(context.Background()) }()
		go func() {
			defer wg.Done()
			if err := w.Rescan(context.Background(), e.root, "a"); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if m, n := maxAll.Load(), dirScans.Load(); m != 1 || n != 3 {
		t.Fatalf("scan concurrency %d, Rescan scans %d; want 1, 3", m, n)
	}
	e.rel(t, "a/x.jpg")
}

// A full scan stops while someone uses the app, and changed folders are still
// scanned meanwhile. The first scan of all does not wait.
func TestScanAll_WaitsWhileTheAppIsUsed(t *testing.T) {
	e := setup(t)
	e.write(t, "a/x.jpg", "x")
	e.write(t, "b/y.jpg", "x")
	w := NewWatcher(e.sc, 0, 0, 0, nil)
	w.Idle = idle.New(time.Hour)
	w.Idle.Touch()
	if err := w.ScanAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	e.rel(t, "a/x.jpg")

	// In use from the start: it does not begin.
	e.write(t, "a/new.jpg", "x")
	e.write(t, "b/new.jpg", "x")
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if err := w.ScanAll(ctx); err == nil {
		t.Fatal("scanned while the app was in use")
	}
	if n := e.count(t, `SELECT count(*) FROM files WHERE name='new.jpg'`); n != 0 {
		t.Fatalf("%d new files found", n)
	}
	// In use from half way on: it stops there, without the lock.
	w.Idle = idle.New(300 * time.Millisecond)
	s := *e.sc
	var first atomic.Bool
	s.entryInfo = func(d fs.DirEntry) (fs.FileInfo, error) {
		if first.CompareAndSwap(false, true) {
			w.Idle.Touch()
		}
		return d.Info()
	}
	w.S = &s
	done := make(chan error, 1)
	go func() { done <- w.ScanAll(context.Background()) }()
	eventually(t, 3*time.Second, "the scan to start", first.Load)
	if err := w.Rescan(context.Background(), e.root, "b"); err != nil {
		t.Fatal(err)
	}
	if n := e.count(t, `SELECT count(*) FROM files WHERE rel='b/new.jpg'`); n != 1 {
		t.Fatal("a changed folder had to wait")
	}
	if w.Idle.Busy() && e.count(t, `SELECT count(*) FROM files WHERE rel='a/new.jpg'`) != 0 {
		t.Fatal("the full scan went on")
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	e.rel(t, "a/new.jpg")
}
