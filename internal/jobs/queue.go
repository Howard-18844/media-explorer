// Package jobs is a SQLite-persisted priority job queue with a small bounded
// worker pool.
package jobs

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"sync"
	"time"
)

const (
	PrioVisible    = 100
	PrioPlayback   = 80
	PrioFolder     = 50
	PrioBackground = 10
)

// maxAttempts is the total number of tries before a job is marked failed.
const maxAttempts = 3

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

	db      *sql.DB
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

// Bump raises (never lowers) the priority of a pending job. No-op if none.
func (q *Queue) Bump(kind string, target int64, arg string, prio int) error {
	_, err := q.db.Exec(`UPDATE jobs SET priority=MAX(priority,?)
		WHERE kind=? AND target_id=? AND arg=? AND state IN ('queued','running')`,
		prio, kind, target, arg)
	return err
}

// Start resets interrupted jobs and launches the workers. It returns
// immediately; workers stop when ctx is canceled.
func (q *Queue) Start(ctx context.Context) {
	q.db.Exec(`UPDATE jobs SET state='queued' WHERE state='running'`)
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
		j, ok := q.claim()
		if !ok {
			select {
			case <-ctx.Done():
				return
			case <-q.notify:
			}
			continue
		}
		q.run(ctx, j)
	}
}

func (q *Queue) claim() (Job, bool) {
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
	var j Job
	err := q.db.QueryRow(`UPDATE jobs SET state='running', attempts=attempts+1
		WHERE id=(SELECT id FROM jobs WHERE state='queued'`+excl+` ORDER BY priority DESC, id ASC LIMIT 1)
		RETURNING id, kind, target_id, arg, priority, attempts`, args...).
		Scan(&j.ID, &j.Kind, &j.TargetID, &j.Arg, &j.Priority, &j.Attempts)
	if err != nil {
		return Job{}, false
	}
	return j, true
}

func (q *Queue) run(ctx context.Context, j Job) {
	q.mu.Lock()
	h := q.handlers[j.Kind]
	q.mu.Unlock()
	if h == nil {
		q.fail(j, fmt.Errorf("no handler for kind %s", j.Kind))
		return
	}
	err := safeCall(ctx, h, j)
	switch {
	case err == nil:
		q.db.Exec(`DELETE FROM jobs WHERE id=?`, j.ID)
	case ctx.Err() != nil:
		// Interrupted by shutdown: put it back without counting the attempt.
		q.db.Exec(`UPDATE jobs SET state='queued', attempts=attempts-1 WHERE id=?`, j.ID)
	default:
		q.fail(j, err)
	}
}

func (q *Queue) fail(j Job, err error) {
	if j.Attempts >= maxAttempts {
		q.db.Exec(`UPDATE jobs SET state='failed', error=? WHERE id=?`, err.Error(), j.ID)
		return
	}
	d := q.Backoff(j.Attempts)
	if d <= 0 {
		q.db.Exec(`UPDATE jobs SET state='queued', error=? WHERE id=?`, err.Error(), j.ID)
		q.wake()
		return
	}
	q.mu.Lock()
	q.delayed[j.ID] = struct{}{}
	q.mu.Unlock()
	q.db.Exec(`UPDATE jobs SET state='queued', error=? WHERE id=?`, err.Error(), j.ID)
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
