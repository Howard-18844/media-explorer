package jobs

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/davidho/media-explorer/internal/db"
	_ "modernc.org/sqlite"
)

func newQ(t *testing.T, workers int) (*Queue, *sql.DB) {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	q := New(d, workers)
	q.Backoff = func(int) time.Duration { return 0 }
	return q, d
}

func start(t *testing.T, q *Queue) context.CancelFunc {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	q.Start(ctx)
	t.Cleanup(cancel)
	return cancel
}

func waitDone(t *testing.T, q *Queue) {
	t.Helper()
	done := make(chan struct{})
	go func() { q.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Wait timed out")
	}
}

func TestEnqueue_Dedupes(t *testing.T) {
	q, d := newQ(t, 1)
	for _, p := range []int{PrioBackground, PrioVisible, PrioFolder} {
		if err := q.Enqueue("probe", 1, "", p); err != nil {
			t.Fatal(err)
		}
	}
	var n, prio int
	if err := d.QueryRow(`SELECT COUNT(*), MAX(priority) FROM jobs`).Scan(&n, &prio); err != nil {
		t.Fatal(err)
	}
	if n != 1 || prio != PrioVisible {
		t.Fatalf("rows=%d prio=%d", n, prio)
	}
}

func TestOrder_PriorityThenAge(t *testing.T) {
	q, _ := newQ(t, 1)
	var mu sync.Mutex
	var got []int64
	q.Handle("k", func(ctx context.Context, j Job) error {
		mu.Lock()
		got = append(got, j.TargetID)
		mu.Unlock()
		return nil
	})
	q.Enqueue("k", 1, "", 10)
	q.Enqueue("k", 2, "", 100)
	q.Enqueue("k", 3, "", 50)
	q.Enqueue("k", 4, "", 50)
	start(t, q)
	waitDone(t, q)
	want := []int64{2, 3, 4, 1}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 4 {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v want %v", got, want)
		}
	}
}

// What was asked for last comes first, in the order of its own look; after a
// restart nobody waits for any of it.
func TestWant_NewestLookFirst(t *testing.T) {
	q, d := newQ(t, 1)
	var got []int64
	q.Handle("k", func(ctx context.Context, j Job) error {
		if !q.Urgent() {
			t.Error("not urgent")
		}
		got = append(got, j.TargetID)
		return nil
	})
	want := func(ids ...int64) {
		for _, id := range ids {
			if err := q.Want("k", id, ""); err != nil {
				t.Fatal(err)
			}
		}
		q.wanted = q.wanted.Add(-time.Second) // a while later
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	want(1, 2, 3)
	want(4, 5)
	want(2)
	q.workers = 0
	for {
		j, ok, err := q.claim(false)
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			break
		}
		q.run(ctx, j)
	}
	if !slices.Equal(got, []int64{2, 4, 5, 1, 3}) {
		t.Fatalf("order %v", got)
	}
	if q.Urgent() {
		t.Error("still urgent")
	}
	want(6)
	q.Start(ctx)
	var prio int
	if err := d.QueryRow(`SELECT priority FROM jobs WHERE target_id=6`).Scan(&prio); err != nil || prio != PrioFolder {
		t.Fatalf("priority %d %v", prio, err)
	}
}

func TestBump_RaisesOnly(t *testing.T) {
	q, d := newQ(t, 1)
	q.Enqueue("k", 1, "", 50)
	prio := func() int {
		var p int
		if err := d.QueryRow(`SELECT priority FROM jobs`).Scan(&p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if err := q.Bump("k", 1, "", 100); err != nil {
		t.Fatal(err)
	}
	if prio() != 100 {
		t.Fatalf("prio %d", prio())
	}
	if err := q.Bump("k", 1, "", 10); err != nil {
		t.Fatal(err)
	}
	if prio() != 100 {
		t.Fatalf("prio %d", prio())
	}
	if err := q.Bump("k", 99, "", 10); err != nil {
		t.Fatalf("bump of missing job should be a no-op: %v", err)
	}
}

func TestRetry_ThenFailed(t *testing.T) {
	q, d := newQ(t, 1)
	var calls atomic.Int32
	q.Handle("k", func(ctx context.Context, j Job) error {
		calls.Add(1)
		return errors.New("boom")
	})
	q.Enqueue("k", 1, "", 10)
	start(t, q)
	waitDone(t, q)
	if calls.Load() != 3 {
		t.Fatalf("calls %d", calls.Load())
	}
	var state, msg string
	var attempts int
	if err := d.QueryRow(`SELECT state, error, attempts FROM jobs`).Scan(&state, &msg, &attempts); err != nil {
		t.Fatal(err)
	}
	if state != "failed" || msg != "boom" || attempts != 3 {
		t.Fatalf("state=%s err=%q attempts=%d", state, msg, attempts)
	}
}

func TestRetry_SucceedsAfterFailure(t *testing.T) {
	q, d := newQ(t, 1)
	q.Backoff = func(int) time.Duration { return time.Millisecond }
	var calls atomic.Int32
	q.Handle("k", func(ctx context.Context, j Job) error {
		if calls.Add(1) < 2 {
			return errors.New("once")
		}
		return nil
	})
	q.Enqueue("k", 1, "", 10)
	start(t, q)
	waitDone(t, q)
	var n int
	d.QueryRow(`SELECT COUNT(*) FROM jobs`).Scan(&n)
	if calls.Load() != 2 || n != 0 {
		t.Fatalf("calls=%d rows=%d", calls.Load(), n)
	}
}

func TestDefaultBackoff(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	q := New(d, 1)
	if q.Backoff(1) != time.Second || q.Backoff(2) != 5*time.Second {
		t.Fatal("default backoff wrong")
	}
}

func TestRestart_RequeuesRunning(t *testing.T) {
	q, d := newQ(t, 1)
	_, err := d.Exec(`INSERT INTO jobs(kind,target_id,arg,priority,state,created_at) VALUES('k',5,'',10,'running',0)`)
	if err != nil {
		t.Fatal(err)
	}
	var handled atomic.Int32
	q.Handle("k", func(ctx context.Context, j Job) error {
		handled.Add(1)
		return nil
	})
	start(t, q)
	waitDone(t, q)
	if handled.Load() != 1 {
		t.Fatalf("handled %d", handled.Load())
	}
}

// With BackgroundLimit 1, background jobs never run two at once, but a
// visible job still gets the free worker while a background job is running.
func TestBackgroundLimit_LeavesWorkerForVisible(t *testing.T) {
	q, _ := newQ(t, 2)
	q.BackgroundLimit = 1
	var bgCur, bgMax atomic.Int32
	visibleRan := make(chan struct{})
	release := make(chan struct{})
	q.Handle("bg", func(ctx context.Context, j Job) error {
		c := bgCur.Add(1)
		for {
			m := bgMax.Load()
			if c <= m || bgMax.CompareAndSwap(m, c) {
				break
			}
		}
		if j.TargetID == 0 {
			<-release // hold the first background job until the visible one ran
		}
		time.Sleep(10 * time.Millisecond)
		bgCur.Add(-1)
		return nil
	})
	q.Handle("vis", func(ctx context.Context, j Job) error {
		close(visibleRan)
		return nil
	})
	for i := int64(0); i < 4; i++ {
		q.Enqueue("bg", i, "", PrioBackground)
	}
	start(t, q)
	time.Sleep(50 * time.Millisecond) // first bg job is running and blocked
	q.Enqueue("vis", 1, "", PrioVisible)
	select {
	case <-visibleRan:
	case <-time.After(5 * time.Second):
		t.Fatal("visible job did not run while a background job was running")
	}
	close(release)
	waitDone(t, q)
	if bgMax.Load() != 1 {
		t.Fatalf("max concurrent background jobs %d, want 1", bgMax.Load())
	}
}

func TestWorkers_Bounded(t *testing.T) {
	q, _ := newQ(t, 2)
	var cur, max atomic.Int32
	q.Handle("k", func(ctx context.Context, j Job) error {
		c := cur.Add(1)
		for {
			m := max.Load()
			if c <= m || max.CompareAndSwap(m, c) {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
		cur.Add(-1)
		return nil
	})
	for i := int64(0); i < 10; i++ {
		q.Enqueue("k", i, "", 10)
	}
	start(t, q)
	waitDone(t, q)
	if max.Load() != 2 {
		t.Fatalf("max concurrent %d, want 2", max.Load())
	}
}

func TestCancel_RequeuesInterrupted(t *testing.T) {
	q, d := newQ(t, 1)
	started := make(chan struct{})
	q.Handle("k", func(ctx context.Context, j Job) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	})
	q.Enqueue("k", 1, "", 10)
	cancel := start(t, q)
	<-started
	cancel()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var state string
		var attempts int
		err := d.QueryRow(`SELECT state, attempts FROM jobs`).Scan(&state, &attempts)
		if err == nil && state == "queued" && attempts == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("state=%s attempts=%d err=%v", state, attempts, err)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestNoHandler_Fails(t *testing.T) {
	q, d := newQ(t, 1)
	q.Enqueue("mystery", 1, "", 10)
	start(t, q)
	waitDone(t, q)
	var state, msg string
	if err := d.QueryRow(`SELECT state, error FROM jobs`).Scan(&state, &msg); err != nil {
		t.Fatal(err)
	}
	if state != "failed" || msg != "no handler for kind mystery" {
		t.Fatalf("state=%s err=%q", state, msg)
	}
}

func TestPanic_CountsAsFailure(t *testing.T) {
	q, d := newQ(t, 1)
	q.Handle("k", func(ctx context.Context, j Job) error { panic("oops") })
	q.Enqueue("k", 1, "", 10)
	start(t, q)
	waitDone(t, q)
	var state, msg string
	if err := d.QueryRow(`SELECT state, error FROM jobs`).Scan(&state, &msg); err != nil {
		t.Fatal(err)
	}
	if state != "failed" || msg != "panic: oops" {
		t.Fatalf("state=%s err=%q", state, msg)
	}
}

// flaky wraps a real DB and fails the first N matching calls.
type flaky struct {
	dbx
	mu        sync.Mutex
	failQuery int // QueryRow calls (claims) to fail
	failExec  int // Exec calls starting with execPfx to fail
	execPfx   string
}

func (f *flaky) QueryRow(query string, args ...any) *sql.Row {
	f.mu.Lock()
	fail := f.failQuery > 0
	if fail {
		f.failQuery--
	}
	f.mu.Unlock()
	if fail {
		// A closed DB yields a non-ErrNoRows error.
		bad, _ := sql.Open("sqlite", filepath.Join(os.TempDir(), "nonexistent-dir-xyz", "x.db"))
		return bad.QueryRow("SELECT 1")
	}
	return f.dbx.QueryRow(query, args...)
}

func (f *flaky) Exec(query string, args ...any) (sql.Result, error) {
	f.mu.Lock()
	fail := f.failExec > 0 && strings.HasPrefix(query, f.execPfx)
	if fail {
		f.failExec--
	}
	f.mu.Unlock()
	if fail {
		return nil, errors.New("injected exec failure")
	}
	return f.dbx.Exec(query, args...)
}

func TestClaimError_RecoversWithoutEnqueue(t *testing.T) {
	q, _ := newQ(t, 1)
	var handled atomic.Int32
	q.Handle("k", func(ctx context.Context, j Job) error { handled.Add(1); return nil })
	q.Enqueue("k", 1, "", 10)
	q.db = &flaky{dbx: q.db, failQuery: 2}
	start(t, q)
	waitDone(t, q)
	if handled.Load() != 1 {
		t.Fatalf("handled %d", handled.Load())
	}
}

func TestFinishError_RetriesThenSucceeds(t *testing.T) {
	q, d := newQ(t, 1)
	q.Handle("k", func(ctx context.Context, j Job) error { return nil })
	q.Enqueue("k", 1, "", 10)
	q.db = &flaky{dbx: q.db, failExec: 2, execPfx: "DELETE"}
	start(t, q)
	waitDone(t, q)
	var n int
	d.QueryRow(`SELECT COUNT(*) FROM jobs`).Scan(&n)
	if n != 0 {
		t.Fatalf("rows left: %d", n)
	}
}

func TestStart_PrunesOldFailedJobs(t *testing.T) {
	q, d := newQ(t, 1)
	now := time.Now()
	ins := func(target int, state string, created time.Time) {
		t.Helper()
		if _, err := d.Exec(`INSERT INTO jobs(kind,target_id,arg,priority,state,created_at) VALUES('k',?,'',10,?,?)`,
			target, state, created.Unix()); err != nil {
			t.Fatal(err)
		}
	}
	ins(1, "failed", now.Add(-8*24*time.Hour))  // old failure: pruned
	ins(2, "failed", now.Add(-6*24*time.Hour))  // recent failure: kept
	ins(3, "queued", now.Add(-30*24*time.Hour)) // old but pending: not pruned, it runs
	q.Handle("k", func(context.Context, Job) error { return nil })
	start(t, q)
	waitDone(t, q)
	var ids []int
	rows, err := d.Query(`SELECT target_id FROM jobs ORDER BY target_id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int
		rows.Scan(&id)
		ids = append(ids, id)
	}
	// target 3 ran and was deleted on success; only the recent failure stays.
	if len(ids) != 1 || ids[0] != 2 {
		t.Fatalf("remaining jobs %v, want [2]", ids)
	}
}

// While someone uses the app only what they are looking at is worked on; the
// rest goes on by itself afterwards.
func TestHold_BackgroundWaits(t *testing.T) {
	q, _ := newQ(t, 2)
	var until atomic.Int64
	until.Store(time.Now().Add(250 * time.Millisecond).UnixNano())
	q.Hold = func() time.Duration { return max(0, time.Until(time.Unix(0, until.Load()))) }
	var early atomic.Int32
	visible := make(chan struct{})
	q.Handle("bg", func(ctx context.Context, j Job) error {
		if q.Hold() > 0 {
			early.Add(1)
		}
		return nil
	})
	q.Handle("vis", func(ctx context.Context, j Job) error { close(visible); return nil })
	for i := int64(0); i < 5; i++ {
		q.Enqueue("bg", i, "", PrioBackground)
	}
	start(t, q)
	q.Enqueue("vis", 1, "", PrioVisible)
	select {
	case <-visible:
		if q.Hold() == 0 {
			t.Skip("machine too slow to tell")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a visible job waited")
	}
	waitDone(t, q)
	if early.Load() != 0 {
		t.Fatalf("%d background jobs ran while the app was in use", early.Load())
	}
}
