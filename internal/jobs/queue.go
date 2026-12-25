// Package jobs is a SQLite-persisted priority job queue with a small bounded
// worker pool.
package jobs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/davidho/media-explorer/internal/execx"
	"github.com/davidho/media-explorer/internal/idle"
)

const (
	PrioVisible    = 100
	PrioPlayback   = 80
	PrioFolder     = 50
	PrioBackground = 10
)

// maxAttempts is the total number of tries before a job is marked failed.
const maxAttempts = 3

// failedRetention is how long failed jobs are kept (by created_at) for
// inspection; older ones are deleted at Start.
const failedRetention = 7 * 24 * time.Hour

const (
	claimRetry   = 250 * time.Millisecond
	holdSlack    = 10 * time.Millisecond // so the hold is over when it is looked at again
	finishTries  = 5
	finishPeriod = 50 * time.Millisecond
)

// finish runs a state-changing statement for job id, retrying briefly on
// error. If stopOnCancel is set it gives up early once ctx is done.
func (q *Queue) finish(ctx context.Context, stopOnCancel bool, id int64, query string, args ...any) {
	var err error
	for i := 0; i < finishTries; i++ {
		if _, err = q.db.Exec(query, args...); err == nil {
			return
		}
		if i == finishTries-1 || (stopOnCancel && ctx.Err() != nil) {
			break
		}
		time.Sleep(finishPeriod)
	}
	q.Log.Error("jobs: could not update job state", "job", id, "err", err)
}

// dbx is the subset of *sql.DB the queue uses; it is also the test seam.
type dbx interface {
	Exec(query string, args ...any) (sql.Result, error)
	QueryRow(query string, args ...any) *sql.Row
}

type Handler func(ctx context.Context, j Job) error

type Job struct {
	ID       int64
	Kind     string
	TargetID int64
	Arg      string
	Priority int
	Attempts int
}

type Queue struct {
	// Backoff returns the delay before retrying after the given (1-based)
	// failed attempt. Set before Start.
	Backoff func(attempt int) time.Duration

	// Log receives operational errors. Defaults to slog.Default().
	Log *slog.Logger

	// BackgroundLimit caps how many background-priority jobs (priority <=
	// PrioBackground) run at once, so the rest of the workers stay free for
	// what the user is looking at. 0 means no cap. Set before Start.
	BackgroundLimit int

	// Hold, when set, says how long background-priority jobs still have to
	// wait because someone is using the app (0: not at all). A job already
	// running is finished. Set before Start.
	Hold func() time.Duration

	// Skip, when set, is an SQL condition on the files whose background jobs
	// stay queued for now (their drive rests), or "". Set before Start.
	Skip func() (cond string, args []any)

	// Reading, when set, is called as a background job starts; the function it
	// returns, when the job ends. Set before Start.
	Reading func(Job) (done func())

	urgent atomic.Int32 // jobs running that somebody waits for

	wantMu   sync.Mutex
	wave     int       // see Want
	waveFrom time.Time // when it began
	wanted   time.Time // the last call of Want

	db      dbx
	workers int
	notify  chan struct{}

	mu       sync.Mutex // guards handlers, delayed, and serialises claims
	handlers map[string]Handler
	delayed  map[int64]struct{} // job ids waiting out a retry backoff
}

func New(db *sql.DB, workers int) *Queue {
	if workers < 1 {
		workers = 1
	}
	return &Queue{
		db:       db,
		Log:      slog.Default(),
		workers:  workers,
		notify:   make(chan struct{}, workers),
		handlers: map[string]Handler{},
		delayed:  map[int64]struct{}{},
		Backoff: func(attempt int) time.Duration {
			if attempt <= 1 {
				return time.Second
			}
			return 5 * time.Second
		},
	}
}

func (q *Queue) Handle(kind string, h Handler) {
	q.mu.Lock()
	q.handlers[kind] = h
	q.mu.Unlock()
}

// Wake makes the workers look for jobs again, e.g. when a drive has woken.
func (q *Queue) Wake() {
	for i := 0; i < q.workers; i++ {
		q.wake()
	}
}

func (q *Queue) wake() {
	select {
	case q.notify <- struct{}{}:
	default:
	}
}

// Enqueue adds a job, or raises the priority of an identical pending one.
func (q *Queue) Enqueue(kind string, target int64, arg string, prio int) error {
	_, err := q.db.Exec(`INSERT INTO jobs(kind,target_id,arg,priority,state,created_at)
		VALUES(?,?,?,?,'queued',?)
		ON CONFLICT(kind,target_id,arg) WHERE state IN ('queued','running')
		DO UPDATE SET priority=MAX(priority, excluded.priority)`,
		kind, target, arg, prio, time.Now().Unix())
	if err != nil {
		return err
	}
	q.wake()
	return nil
}

// What is asked for within waveGap of the last request belongs with it, for up
// to waveMost: one look at a folder is one wave.
const (
	waveGap  = 300 * time.Millisecond
	waveMost = time.Second
)

// Want adds a job for something on the screen right now. What was asked for
// last comes first: a picture just clicked does not wait for those scrolled
// past. Within one look at a folder the order is kept.
func (q *Queue) Want(kind string, target int64, arg string) error {
	q.wantMu.Lock()
	now := time.Now()
	if q.wanted.IsZero() {
		q.waveFrom = now
	} else if now.Sub(q.wanted) > waveGap || now.Sub(q.waveFrom) > waveMost {
		q.wave++
		q.waveFrom = now
	}
	q.wanted = now
	prio := PrioVisible + q.wave
	q.wantMu.Unlock()
	return q.Enqueue(kind, target, arg, prio)
}

// Urgent reports whether a job is running that somebody waits for.
func (q *Queue) Urgent() bool { return q.urgent.Load() > 0 }

// Bump raises (never lowers) the priority of a pending job. No-op if none.
func (q *Queue) Bump(kind string, target int64, arg string, prio int) error {
	_, err := q.db.Exec(`UPDATE jobs SET priority=MAX(priority,?)
		WHERE kind=? AND target_id=? AND arg=? AND state IN ('queued','running')`,
		prio, kind, target, arg)
	return err
}

// Start resets interrupted jobs and priorities, deletes failed jobs older than
// failedRetention and launches the workers. It returns immediately; workers
// stop when ctx is canceled.
func (q *Queue) Start(ctx context.Context) {
	if _, err := q.db.Exec(`UPDATE jobs SET state='queued' WHERE state='running'`); err != nil {
		q.Log.Error("jobs: reset running rows failed", "err", err)
	}
	// Nobody looks at what was on the screen before a restart, and the waves of
	// Want begin anew.
	if _, err := q.db.Exec(`UPDATE jobs SET priority=? WHERE state='queued' AND priority>?`, PrioFolder, PrioFolder); err != nil {
		q.Log.Error("jobs: resetting priorities failed", "err", err)
	}
	if _, err := q.db.Exec(`DELETE FROM jobs WHERE state='failed' AND created_at < ?`,
		time.Now().Add(-failedRetention).Unix()); err != nil {
		q.Log.Error("jobs: pruning failed rows failed", "err", err)
	}
	for i := 0; i < q.workers; i++ {
		go q.worker(ctx)
	}
	for i := 0; i < q.workers; i++ {
		q.wake()
	}
}

// Wait blocks until no jobs are queued or running (including jobs waiting
// out a retry backoff). Intended for tests.
func (q *Queue) Wait() {
	for {
		var n int
		if err := q.db.QueryRow(`SELECT COUNT(*) FROM jobs WHERE state IN ('queued','running')`).Scan(&n); err == nil && n == 0 {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func (q *Queue) worker(ctx context.Context) {
	for ctx.Err() == nil {
		hold := q.held()
		j, ok, err := q.claim(hold > 0)
		if !ok {
			var retry <-chan time.Time
			if err != nil {
				q.Log.Error("jobs: claim failed", "err", err)
				retry = time.After(claimRetry)
			} else if q.Skip != nil {
				// A drive may rest or wake without anybody saying so here.
				retry = time.After(idle.Recheck)
			}
			if err == nil && hold > 0 {
				// Looked at again before long: the times chosen may change.
				retry = time.After(min(hold, idle.Recheck) + holdSlack)
			}
			select {
			case <-ctx.Done():
				return
			case <-q.notify:
			case <-retry:
			}
			continue
		}
		q.run(ctx, j)
	}
}

func (q *Queue) held() time.Duration {
	if q.Hold == nil {
		return 0
	}
	return q.Hold()
}

// claim takes the next job; with hold set, none of background priority.
func (q *Queue) claim(hold bool) (Job, bool, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	excl := ""
	var args []any
	if len(q.delayed) > 0 {
		ph := make([]string, 0, len(q.delayed))
		for id := range q.delayed {
			ph = append(ph, "?")
			args = append(args, id)
		}
		excl = " AND id NOT IN (" + strings.Join(ph, ",") + ")"
	}
	if hold {
		excl += " AND priority > ?"
		args = append(args, PrioBackground)
	} else if q.BackgroundLimit > 0 {
		var running int
		if err := q.db.QueryRow(`SELECT COUNT(*) FROM jobs WHERE state='running' AND priority<=?`,
			PrioBackground).Scan(&running); err != nil {
			return Job{}, false, err
		}
		if running >= q.BackgroundLimit {
			excl += " AND priority > ?"
			args = append(args, PrioBackground)
		}
	}
	if q.Skip != nil {
		if cond, a := q.Skip(); cond != "" {
			excl += " AND NOT (priority<=? AND target_id IN (SELECT id FROM files WHERE " + cond + "))"
			args = append(append(args, PrioBackground), a...)
		}
	}
	var j Job
	err := q.db.QueryRow(`UPDATE jobs SET state='running', attempts=attempts+1
		WHERE id=(SELECT id FROM jobs WHERE state='queued'`+excl+` ORDER BY priority DESC, id ASC LIMIT 1)
		RETURNING id, kind, target_id, arg, priority, attempts`, args...).
		Scan(&j.ID, &j.Kind, &j.TargetID, &j.Arg, &j.Priority, &j.Attempts)
	if errors.Is(err, sql.ErrNoRows) {
		return Job{}, false, nil
	}
	if err != nil {
		return Job{}, false, err
	}
	return j, true, nil
}

func (q *Queue) run(ctx context.Context, j Job) {
	q.mu.Lock()
	h := q.handlers[j.Kind]
	q.mu.Unlock()
	if h == nil {
		q.fail(ctx, j, fmt.Errorf("no handler for kind %s", j.Kind))
		return
	}
	done := func() {}
	if q.Reading != nil && j.Priority <= PrioBackground {
		done = q.Reading(j)
	}
	work := ctx
	if j.Priority >= PrioVisible {
		q.urgent.Add(1)
		work = execx.Urgent(ctx)
	}
	err := safeCall(work, h, j)
	if j.Priority >= PrioVisible {
		q.urgent.Add(-1)
	}
	done()
	switch {
	case err == nil:
		q.finish(ctx, true, j.ID, `DELETE FROM jobs WHERE id=?`, j.ID)
	case ctx.Err() != nil:
		// Interrupted by shutdown: put it back without counting the attempt.
		q.finish(ctx, false, j.ID, `UPDATE jobs SET state='queued', attempts=attempts-1 WHERE id=?`, j.ID)
	default:
		q.fail(ctx, j, err)
	}
}

func (q *Queue) fail(ctx context.Context, j Job, err error) {
	if j.Attempts >= maxAttempts {
		q.finish(ctx, true, j.ID, `UPDATE jobs SET state='failed', error=? WHERE id=?`, err.Error(), j.ID)
		return
	}
	d := q.Backoff(j.Attempts)
	if d <= 0 {
		q.finish(ctx, true, j.ID, `UPDATE jobs SET state='queued', error=? WHERE id=?`, err.Error(), j.ID)
		q.wake()
		return
	}
	q.mu.Lock()
	q.delayed[j.ID] = struct{}{}
	q.mu.Unlock()
	q.finish(ctx, true, j.ID, `UPDATE jobs SET state='queued', error=? WHERE id=?`, err.Error(), j.ID)
	time.AfterFunc(d, func() {
		q.mu.Lock()
		delete(q.delayed, j.ID)
		q.mu.Unlock()
		q.wake()
	})
}

func safeCall(ctx context.Context, h Handler, j Job) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return h(ctx, j)
}
