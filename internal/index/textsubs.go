package index

import (
	"context"
	"database/sql"
	"errors"
	"os"

	"github.com/davidho/media-explorer/internal/execx"
	"github.com/davidho/media-explorer/internal/jobs"
	"github.com/davidho/media-explorer/internal/pathsafe"
	"github.com/davidho/media-explorer/internal/probe"
	"github.com/davidho/media-explorer/internal/volumes"
)

// SubCountJob is the kind of a job that counts the subtitle streams of a video
// probed before they were counted.
const SubCountJob = "textsubs"

// Background priority: held back while the app is used or the drive rests.
const subCountPrio = jobs.PrioBackground - 4

// SubCounter goes through those videos one at a time. Only text_subs is
// written: the rest of what is known about a file stays as it is.
type SubCounter struct {
	Store Store
	Roots pathsafe.Roots
	Live  Liveness // nil: every drive is there
	R     execx.Runner
	Q     *jobs.Queue
	// Resting says whether f is on a drive left to sleep; nil: none is.
	Resting func(f FileRow) bool
}

// A file whose job failed is left alone while the queue remembers that (a week).
const uncounted = `f.is_dir=0 AND f.kind='video' AND f.id>? AND f.text_subs IS NULL AND f.probed_mtime=f.mtime
	AND COALESCE(f.broken,'')='' AND NOT EXISTS(SELECT 1 FROM jobs j WHERE j.state='failed' AND j.kind='` + SubCountJob + `' AND j.target_id=f.id)`

// next queues the first uncounted video after file id on a drive that is there.
func (c *SubCounter) next(ctx context.Context, id int64) error {
	rows, err := c.Store.Select(ctx, uncounted, "f.id", []any{id}, 1, func(f FileRow) bool {
		if c.Resting != nil && c.Resting(f) {
			return false
		}
		if c.Live == nil {
			return true
		}
		root, _, err := c.Roots.Split(f.Root)
		return err == nil && c.Live.Online(root.Name, volumes.VolumeOf(root, f.Rel))
	})
	if err != nil || len(rows) == 0 {
		return err
	}
	return c.Q.Enqueue(SubCountJob, rows[0].ID, "", subCountPrio)
}

// Kick starts from the first video; the queue takes no file twice.
func (c *SubCounter) Kick(ctx context.Context) error { return c.next(ctx, 0) }

// Handler counts one video, then queues the next.
func (c *SubCounter) Handler() jobs.Handler {
	return func(ctx context.Context, j jobs.Job) error {
		err := c.one(ctx, j.TargetID)
		if ctx.Err() == nil {
			if nerr := c.next(ctx, j.TargetID); nerr != nil && err == nil {
				err = nerr
			}
		}
		return err
	}
}

// keepErr remembers why a command failed, which probe.Probe only words.
type keepErr struct {
	execx.Runner
	err error
}

func (k *keepErr) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	out, err := k.Runner.Run(ctx, name, args...)
	k.err = err
	return out, err
}

func (c *SubCounter) one(ctx context.Context, id int64) error {
	row, err := c.Store.Get(id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // deleted since queued
	}
	if err != nil {
		return err
	}
	if row.IsDir || !row.Probed || row.Broken != "" {
		return nil // the probe job's business
	}
	root, _, err := c.Roots.Split(row.Root)
	if err != nil {
		return err
	}
	abs, err := c.Roots.Abs(root, row.Rel)
	if err != nil {
		return err
	}
	if st, err := os.Stat(abs); err != nil || st.Size() != row.Size || st.ModTime().UnixMilli() != row.MTime {
		return nil // changed or gone: the next scan tells
	}
	run := &keepErr{Runner: c.R}
	res := probe.Probe(ctx, run, abs)
	if res.Canceled {
		if err := ctx.Err(); err != nil {
			return err
		}
		return context.Canceled
	}
	if res.Broken != "" {
		var exit *execx.ExitError
		if run.err != nil && (!errors.As(run.err, &exit) || exit.Signaled || exit.Code < 0) {
			return run.err // ffprobe itself is the trouble
		}
		// Only a file that can be read may be written off (as without
		// subtitles; broken or not is left to the probe job).
		if err := SourceReadable(c.Live, root, row.Rel, abs); err != nil {
			return err
		}
	}
	_, err = c.Store.DB.ExecContext(ctx, `UPDATE files SET text_subs=? WHERE id=? AND mtime=? AND text_subs IS NULL`,
		res.TextSubs, row.ID, row.MTime)
	return err
}
