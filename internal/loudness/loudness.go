// Package loudness measures how loud tracks are and adds that up per work, so
// the player can match works to each other while the quiet tracks of a work stay
// quieter than the rest of it. Measuring reads whole files, so it only runs as
// background jobs, while nobody uses the app.
package loudness

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/davidho/media-explorer/internal/execx"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/jobs"
	"github.com/davidho/media-explorer/internal/media"
	"github.com/davidho/media-explorer/internal/metadata"
	"github.com/davidho/media-explorer/internal/pathsafe"
	"github.com/davidho/media-explorer/internal/volumes"
)

// Job is the kind of a measuring job; its target is the file.
const Job = "loudness"

// prio comes after the other background work: pictures are missed sooner.
const prio = jobs.PrioBackground - 5

// looseMax is how many songs a plain folder may hold and still count as one
// work; above that it is a pile of songs, each its own.
const looseMax = 200

const (
	timeout = time.Hour
	silence = -70 // what ebur128 answers when nothing was above its gate
)

// Meter measures files and answers for works.
type Meter struct {
	Store index.Store
	Roots pathsafe.Roots
	Live  index.Liveness // nil: every drive is there
	R     execx.Runner
	Q     *jobs.Queue
	// Resting reports a file whose drive rests: going through the library
	// leaves it for later. nil: none does.
	Resting func(index.FileRow) bool
}

// measure returns the integrated loudness of the first audio track in LUFS;
// ok is false when there is nothing to measure.
func measure(ctx context.Context, r execx.Runner, abs string) (lufs float64, ok bool, err error) {
	// The summary goes to stderr, so the running value is printed and the last one taken.
	out, err := r.Run(ctx, "ffmpeg", "-nostdin", "-hide_banner", "-v", "error", "-i", abs,
		"-map", "0:a:0", "-vn", "-sn", "-dn",
		"-af", "ebur128=metadata=1,ametadata=mode=print:key=lavfi.r128.I:file=-", "-f", "null", "-")
	if err != nil {
		return 0, false, err
	}
	lufs, ok = last(string(out))
	return lufs, ok, nil
}

func last(out string) (float64, bool) {
	const key = "lavfi.r128.I="
	i := strings.LastIndex(out, key)
	if i < 0 {
		return 0, false
	}
	line, _, _ := strings.Cut(out[i+len(key):], "\n")
	v, err := strconv.ParseFloat(strings.TrimSpace(line), 64)
	return v, err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) && v > silence
}

// Handler measures one file, then queues the next one of the library if
// somebody has loudness matching turned on.
func (m *Meter) Handler() jobs.Handler {
	return func(ctx context.Context, j jobs.Job) error {
		err := m.one(ctx, j.TargetID)
		if ctx.Err() == nil {
			if nerr := m.next(ctx, j.TargetID); nerr != nil && err == nil {
				err = nerr
			}
		}
		return err
	}
}

func (m *Meter) one(ctx context.Context, id int64) error {
	f, err := m.Store.Get(id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // deleted since queued
	}
	if err != nil {
		return err
	}
	if done, err := m.known(f); err != nil || done {
		return err
	}
	root, _, err := m.Roots.Split(f.Root)
	if err != nil {
		return err
	}
	abs, err := m.Roots.Abs(root, f.Rel)
	if err != nil {
		return err
	}
	if _, err := os.Stat(abs); err != nil {
		return fmt.Errorf("measure %s/%s: %w", f.Root, f.Rel, err)
	}
	mctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	lufs, ok, err := measure(mctx, m.R, abs)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var exit *execx.ExitError
		if errors.As(err, &exit) && (exit.Signaled || exit.Code < 0) {
			return err // killed, for want of memory say
		}
		if exit == nil && !errors.Is(err, context.DeadlineExceeded) {
			return err // ffmpeg itself is missing or could not start: not the file's fault
		}
		// Only a file that can be read may be written off.
		if serr := index.SourceReadable(m.Live, root, f.Rel, abs); serr != nil {
			return serr
		}
	}
	var v any
	if ok {
		v = lufs
	}
	_, err = m.Store.DB.Exec(`INSERT INTO loudness(root,rel,size,mtime,lufs,at) VALUES(?,?,?,?,?,?)
		ON CONFLICT(root,rel) DO UPDATE SET size=excluded.size, mtime=excluded.mtime, lufs=excluded.lufs, at=excluded.at`,
		f.Root, f.Rel, f.Size, f.MTime, v, time.Now().UnixMilli())
	return err
}

func (m *Meter) known(f index.FileRow) (bool, error) {
	var n int
	err := m.Store.DB.QueryRow(`SELECT COUNT(*) FROM loudness WHERE root=? AND rel=? AND size=? AND mtime=?`,
		f.Root, f.Rel, f.Size, f.MTime).Scan(&n)
	return n > 0, err
}

// wanted says whether any user has loudness matching on.
func (m *Meter) wanted() (bool, error) {
	var n int
	err := m.Store.DB.QueryRow(`SELECT COUNT(*) FROM user_settings
		WHERE key='sound' AND json_valid(value) AND json_extract(value,'$.match.on')=1`).Scan(&n)
	return n > 0, err
}

const unmeasured = `f.is_dir=0 AND f.id>? AND NOT EXISTS(SELECT 1 FROM loudness l
	WHERE l.root=f.root AND l.rel=f.rel AND l.size=f.size AND l.mtime=f.mtime)`

// next queues the first unmeasured song after file id. One at a time: the
// queue stays short, and it ends by itself when nobody wants it any more.
// Videos are only measured once they are played; reading them all is too much.
func (m *Meter) next(ctx context.Context, id int64) error {
	on, err := m.wanted()
	if err != nil || !on {
		return err
	}
	rows, err := m.Store.Select(ctx, unmeasured+` AND f.kind='audio'`, "f.id", []any{id}, 1, m.awake)
	if err != nil || len(rows) == 0 {
		return err
	}
	return m.Q.Enqueue(Job, rows[0].ID, "", prio)
}

func (m *Meter) reachable(f index.FileRow) bool {
	if m.Live == nil {
		return true
	}
	root, _, err := m.Roots.Split(f.Root)
	return err == nil && m.Live.Online(root.Name, volumes.VolumeOf(root, f.Rel))
}

func (m *Meter) awake(f index.FileRow) bool {
	return m.reachable(f) && (m.Resting == nil || !m.Resting(f))
}

// Kick starts going through the library from its first song, if that is
// wanted. Other files may be queued already (a work that plays): each goes on
// from itself, and the queue takes no file twice.
func (m *Meter) Kick(ctx context.Context) error { return m.next(ctx, 0) }

// Work is the loudness of a work.
type Work struct {
	Path     string   `json:"path"` // the work's folder, or the file when it stands alone
	LUFS     *float64 `json:"lufs"` // null until every track is measured
	Measured int      `json:"measured"`
	Total    int      `json:"total"`
}

// Of answers for the work that holds the file or folder f. What is not
// measured yet is queued when queue is set.
func (m *Meter) Of(ctx context.Context, f index.FileRow, queue bool) (Work, error) {
	rel, dir, err := m.workOf(f)
	if err != nil {
		return Work{}, err
	}
	w := Work{Path: f.Root + "/" + rel}
	where, args := `f.rel=?`, []any{rel}
	if dir {
		// Everything below the folder: '0' is the character after '/'.
		where, args = `f.rel>? AND f.rel<?`, []any{rel + "/", rel + "0"}
	}
	rows, err := m.Store.DB.QueryContext(ctx, `SELECT f.id, f.name, f.size, COALESCE(f.duration_ms,0), l.lufs, l.root IS NOT NULL
		FROM files f LEFT JOIN loudness l ON l.root=f.root AND l.rel=f.rel AND l.size=f.size AND l.mtime=f.mtime
		WHERE f.is_dir=0 AND f.kind IN ('audio','video') AND f.root=? AND `+where, append([]any{f.Root}, args...)...)
	if err != nil {
		return Work{}, err
	}
	defer rows.Close()
	var todo []int64
	var energy, length float64
	for rows.Next() {
		var id, size, ms int64
		var name string
		var lufs sql.NullFloat64
		var done bool
		if err := rows.Scan(&id, &name, &size, &ms, &lufs, &done); err != nil {
			return Work{}, err
		}
		if dir && media.IsCover(name) {
			continue // cover.mp4 is a moving picture, not part of the work
		}
		w.Total++
		if !done {
			todo = append(todo, id)
			continue
		}
		w.Measured++
		if lufs.Valid {
			d := math.Max(1, float64(ms))
			energy += d * math.Pow(10, lufs.Float64/10)
			length += d
		}
	}
	if err := rows.Err(); err != nil {
		return Work{}, err
	}
	rows.Close()
	if len(todo) == 0 && length > 0 {
		v := math.Round(100*math.Log10(energy/length)) / 10
		w.LUFS = &v
	}
	if queue && m.reachable(f) {
		for _, id := range todo {
			if err := m.Q.Enqueue(Job, id, "", prio); err != nil {
				return w, err
			}
		}
	}
	return w, nil
}

// workOf finds the work f belongs to: the nearest folder above that was looked
// up or carries a work's code, else the nearest one with a cover and tracks,
// else the songs next to it. A film without any of these stands alone.
func (m *Meter) workOf(f index.FileRow) (rel string, dir bool, err error) {
	at := f.Rel
	if !f.IsDir {
		var n int
		if err := m.Store.DB.QueryRow(`SELECT COUNT(*) FROM works WHERE root=? AND rel=? AND state='ok'`, f.Root, f.Rel).Scan(&n); err != nil {
			return "", false, err
		}
		if n > 0 {
			return f.Rel, false, nil
		}
		at = f.ParentRel
	}
	item := ""
	for p := at; p != ""; p = parent(p) {
		var work, cover bool
		err := m.Store.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM works WHERE root=?1 AND rel=?2 AND state='ok'),
			EXISTS(SELECT 1 FROM files d JOIN item_folders i ON i.dir_id=d.id WHERE d.root=?1 AND d.rel=?2)`, f.Root, p).Scan(&work, &cover)
		if err != nil {
			return "", false, err
		}
		if work || metadata.ASMRCode(p[strings.LastIndexByte(p, '/')+1:]) != "" {
			return p, true, nil
		}
		if cover && item == "" {
			item = p
		}
	}
	switch {
	case item != "":
		return item, true, nil
	case f.IsDir:
		return f.Rel, true, nil
	case at == "" || f.Kind != media.KindAudio:
		return f.Rel, false, nil
	}
	var n int
	if err := m.Store.DB.QueryRow(`SELECT COUNT(*) FROM files WHERE root=? AND parent_rel=? AND is_dir=0 AND kind='audio'`, f.Root, at).Scan(&n); err != nil {
		return "", false, err
	}
	if n > looseMax {
		return f.Rel, false, nil
	}
	return at, true, nil
}

func parent(rel string) string {
	if i := strings.LastIndexByte(rel, '/'); i >= 0 {
		return rel[:i]
	}
	return ""
}
