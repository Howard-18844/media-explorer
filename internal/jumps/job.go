package jumps

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/davidho/media-explorer/internal/execx"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/jobs"
	"github.com/davidho/media-explorer/internal/pathsafe"
	"github.com/davidho/media-explorer/internal/volumes"
)

// Job is the kind of a job that reads the jump points of a video ahead of time.
const Job = "jumppoints"

// prio comes before helper copies, which ask what this finds.
const prio = jobs.PrioBackground - 6

const timeout = time.Hour

// Reader goes through the videos nobody read the jump points of yet. Reading a
// whole file is left to background jobs, so it only runs while the app is idle.
type Reader struct {
	Store index.Store
	Roots pathsafe.Roots
	Live  index.Liveness // nil: every drive is there
	R     execx.Runner
	Q     *jobs.Queue
	// Resting says whether f is on a drive left to sleep; nil: none is.
	Resting func(f index.FileRow) bool
}

const unread = `f.is_dir=0 AND f.kind='video' AND f.id>? AND NOT EXISTS(SELECT 1 FROM jump_points j
	WHERE j.root=f.root AND j.rel=f.rel AND j.size=f.size AND j.mtime=f.mtime)`

// next queues the first unread video after file id on a drive that is there.
func (r *Reader) next(ctx context.Context, id int64) error {
	rows, err := r.Store.Select(ctx, unread, "f.id", []any{id}, 1, func(f index.FileRow) bool {
		if r.Resting != nil && r.Resting(f) {
			return false
		}
		if r.Live == nil {
			return true
		}
		root, _, err := r.Roots.Split(f.Root)
		return err == nil && r.Live.Online(root.Name, volumes.VolumeOf(root, f.Rel))
	})
	if err != nil || len(rows) == 0 {
		return err
	}
	return r.Q.Enqueue(Job, rows[0].ID, "", prio)
}

// Kick starts from the first video; the queue takes no file twice.
func (r *Reader) Kick(ctx context.Context) error { return r.next(ctx, 0) }

// Handler reads one video, then queues the next.
func (r *Reader) Handler() jobs.Handler {
	return func(ctx context.Context, j jobs.Job) error {
		err := r.one(ctx, j.TargetID)
		if ctx.Err() == nil {
			if nerr := r.next(ctx, j.TargetID); nerr != nil && err == nil {
				err = nerr
			}
		}
		return err
	}
}

func (r *Reader) one(ctx context.Context, id int64) error {
	f, err := r.Store.Get(id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // deleted since queued
	}
	if err != nil {
		return err
	}
	store := Store{DB: r.Store.DB}
	if _, ok, err := store.Get(f); err != nil || ok {
		return err
	}
	root, _, err := r.Roots.Split(f.Root)
	if err != nil {
		return err
	}
	abs, err := r.Roots.Abs(root, f.Rel)
	if err != nil {
		return err
	}
	if !Fresh(f, abs) {
		return nil // changed or gone: the next scan tells
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	probe := func(ctx context.Context, args ...string) ([]byte, error) { return r.R.Run(ctx, "ffprobe", args...) }
	k := Known{Indexed: true}
	if k.Points, err = ReadIndex(ctx, probe, abs); err != nil {
		k.Indexed = false
		if k.Points, err = Scan(ctx, probe, abs); err != nil {
			var exit *execx.ExitError
			if ctx.Err() != nil && !errors.Is(ctx.Err(), context.DeadlineExceeded) ||
				errors.As(err, &exit) && (exit.Signaled || exit.Code < 0) || exit == nil && ctx.Err() == nil {
				return err // stopped, or ffprobe itself is the trouble
			}
			// Only a file that can be read may be written off.
			if serr := index.SourceReadable(r.Live, root, f.Rel, abs); serr != nil {
				return serr
			}
			k.Points = nil
		}
	}
	return store.Put(f, k)
}
