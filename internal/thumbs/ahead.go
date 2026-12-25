package thumbs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/jobs"
	"github.com/davidho/media-explorer/internal/media"
	"github.com/davidho/media-explorer/internal/volumes"
)

// AheadJob is the kind of a job that finds the next missing picture and makes
// it. It has no file of its own (its target is 0), so that it does not wait for
// a drive that fell asleep; its argument tells it from the one before, "0" or
// "1", so that there are never two lines of them.
const AheadJob = "ahead"

const (
	aheadFree   = 5 << 30             // never leave the disk with less
	aheadRest   = time.Hour           // after everything was gone through, before looking again
	aheadRecent = 30 * 24 * time.Hour // how long an opened video counts as likely to be opened again
	aheadVideos = 200                 // and how many of those at most
	aheadLong   = 2 * time.Minute     // the longest rest after a picture
	aheadOthers = 0.2                 // of the processor in use by other programs: then it rests longer
)

// What is made ahead, the most useful first.
const (
	aheadLarge = "large" // the size of the preview pane
	aheadHover = "hover" // the frames shown under the pointer
	aheadSeek  = "seek"  // the sheet for the seek bar, only of videos likely to be played
)

// aheadStage is one way through the library, newest files first.
type aheadStage struct {
	name  string
	prio  int
	where string // on files f
}

const (
	pictured = `f.is_dir=0 AND COALESCE(f.broken,'')='' AND (f.kind IN ('image','video') OR f.kind='audio' AND f.has_embedded_art=1)`
	hovered  = `f.is_dir=0 AND COALESCE(f.broken,'')='' AND f.kind='video' AND f.duration_ms>0 AND f.name NOT LIKE 'cover.%'`
)

// The large pictures come right after the small ones. The rest comes after all
// other background work: jump points and helper copies are missed sooner.
var aheadStages = []aheadStage{
	{aheadLarge, jobs.PrioBackground - 1, pictured},
	{aheadHover, jobs.PrioBackground - 8, hovered},
	{aheadSeek, jobs.PrioBackground - 8, ""},
}

// Ahead makes pictures before anybody asks for them, one at a time and only
// while the app is idle, the search for them included: each job queues the next. Where it is in the library
// is not kept: what is there already is passed over quickly after a restart.
type Ahead struct {
	Gen *Gen
	Q   *jobs.Queue
	// Resting says whether f is on a drive left to sleep; nil: none is.
	Resting func(f index.FileRow) bool
	// Own marks the reading of f as the app's own, until the function it
	// returns is called, so that it keeps no drive awake; nil: it is not.
	Own func(f index.FileRow) (done func())
	// Free is the space left on the disk of a folder; tests replace it.
	Free func(dir string) (int64, error)
	// Rest is how long it rests after a picture, in times of what that took
	// (0: not at all), so that a whole library does not keep the computer busy
	// for days. Others is the part of the processor other programs use now;
	// nil: not known.
	Rest   float64
	Others func() float64

	mu    sync.Mutex // guards what follows
	round int        // goes up when it starts again
	stage int
	below int64           // files with this id or a higher one were gone through
	seek  []index.FileRow // left of the last stage; nil: not looked up yet
	until time.Time       // rest after the last stage
	next  time.Time       // rest after the last picture; a timer queues the next job then
	saw   string          // what the library held when this way through began
}

// AheadState is what the settings show.
type AheadState struct {
	On bool `json:"on"`
	// Stage is what is being made: "large", "hover", "seek", or "" when all
	// is there. Left of All files are still to be looked at for it.
	Stage string `json:"stage"`
	Left  int    `json:"left"`
	All   int    `json:"all"`
	Full  bool   `json:"full"` // too little space on the disk
}

const aheadKey = "pictures_ahead"

// On reports whether pictures are made ahead; they are unless turned off.
func (a *Ahead) On() (bool, error) {
	var v string
	err := a.Gen.Store.DB.QueryRow(`SELECT value FROM stream_settings WHERE key=?`, aheadKey).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	return v != "0", err
}

// Turn turns it on or off. What was made stays.
func (a *Ahead) Turn(ctx context.Context, on bool) error {
	v := "0"
	if on {
		v = "1"
	}
	if _, err := a.Gen.Store.DB.Exec(`INSERT INTO stream_settings(key,value) VALUES(?,?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value`, aheadKey, v); err != nil {
		return err
	}
	if !on {
		return nil // the job that waits finds out
	}
	a.Again()
	return a.Kick(ctx)
}

// State tells how far it is.
func (a *Ahead) State(ctx context.Context) (AheadState, error) {
	on, err := a.On()
	if err != nil {
		return AheadState{}, err
	}
	s := AheadState{On: on, Full: a.full()}
	a.mu.Lock()
	stage, below, seek, until := a.stage, a.below, len(a.seek), a.until
	a.mu.Unlock()
	if !on || time.Now().Before(until) {
		return s, nil
	}
	st := aheadStages[stage]
	s.Stage = st.name
	if st.where == "" {
		s.Left = seek
		return s, nil
	}
	if below == 0 {
		below = math.MaxInt64
	}
	err = a.Gen.Store.DB.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(f.id<?),0) FROM files f WHERE `+st.where, below).Scan(&s.All, &s.Left)
	return s, err
}

func (a *Ahead) full() bool {
	if a.Free == nil {
		return false
	}
	free, err := a.Free(a.Gen.CacheDir)
	return err == nil && free < aheadFree
}

// Again starts from the first file: a drive woke, or it was turned on.
func (a *Ahead) Again() {
	a.mu.Lock()
	a.stage, a.below, a.seek, a.until = 0, 0, nil, time.Time{}
	a.round++
	a.mu.Unlock()
}

// Kick queues the first job unless one is there already or nothing is new since
// all was gone through. It is quick: the job does the searching.
func (a *Ahead) Kick(ctx context.Context) error {
	if on, err := a.On(); err != nil || !on || a.full() {
		return err
	}
	a.mu.Lock()
	rests := time.Now().Before(a.next)
	a.mu.Unlock()
	if rests {
		return nil
	}
	var n int
	if err := a.Gen.Store.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM jobs WHERE kind=? AND state IN ('queued','running')`, AheadJob).Scan(&n); err != nil || n > 0 {
		return err
	}
	// New files, or videos whose length is known now, end the rest.
	var holds string
	if err := a.Gen.Store.DB.QueryRowContext(ctx, `SELECT COUNT(*)||' '||COALESCE(MAX(f.id),0)||' '||COALESCE(SUM(f.probed_mtime=f.mtime),0)
		FROM files f WHERE `+pictured).Scan(&holds); err != nil {
		return err
	}
	a.mu.Lock()
	changed := holds != a.saw
	a.saw = holds
	a.mu.Unlock()
	if changed {
		a.Again()
	}
	return a.enqueue("0")
}

// enqueue queues the job that goes on, unless this is a time to rest.
func (a *Ahead) enqueue(arg string) error {
	a.mu.Lock()
	rests, prio := time.Now().Before(a.until), aheadStages[a.stage].prio
	a.mu.Unlock()
	if rests {
		return nil
	}
	return a.Q.Enqueue(AheadJob, 0, arg, prio)
}

// find is the next picture that is missing; ok is false when all are there.
func (a *Ahead) find(ctx context.Context) (f index.FileRow, v Variant, ok bool, err error) {
	for {
		a.mu.Lock()
		round, stage, below, seek, until := a.round, a.stage, a.below, a.seek, a.until
		a.mu.Unlock()
		if time.Now().Before(until) {
			return f, "", false, nil
		}
		st := aheadStages[stage]
		if st.where != "" {
			if below == 0 {
				below = math.MaxInt64
			}
			rows, err := a.Gen.Store.Select(ctx, st.where+` AND f.id<?`, "f.id DESC", []any{below}, 1,
				func(f index.FileRow) bool { return a.missing(f, aheadVariant(st.name, f)) })
			if err != nil {
				return f, "", false, err
			}
			if ok = len(rows) > 0; ok {
				f = rows[0]
				below = f.ID
			}
		} else {
			if seek == nil {
				if seek, err = a.likely(ctx); err != nil {
					return f, "", false, err
				}
			}
			for ok = false; len(seek) > 0 && !ok; seek = seek[1:] {
				f = seek[0]
				ok = a.missing(f, Seek)
			}
		}
		a.mu.Lock()
		switch {
		case a.round != round: // started again meanwhile
			a.mu.Unlock()
			continue
		case ok:
			a.below, a.seek = below, seek
		default:
			a.below, a.seek = 0, nil
			if a.stage++; a.stage == len(aheadStages) {
				a.stage, a.until = 0, time.Now().Add(aheadRest)
			}
		}
		a.mu.Unlock()
		if ok {
			return f, aheadVariant(st.name, f), true, nil
		}
	}
}

func aheadVariant(stage string, f index.FileRow) Variant {
	switch {
	case stage == aheadHover:
		return Sprite
	case stage == aheadSeek:
		return Seek
	case f.Kind == media.KindAudio:
		return Art512
	}
	return V512
}

// missing says that v of f can be made now and is not there. A file on a drive
// that is away or asleep is left for another time.
func (a *Ahead) missing(f index.FileRow, v Variant) bool {
	if NeedsProbe(f, v) || validate(f, v) != nil || a.Gen.Exists(f, v) || a.Gen.Failed(f, v) {
		return false
	}
	if a.Resting != nil && a.Resting(f) {
		return false
	}
	root, _, err := a.Gen.Roots.Split(f.Root)
	return err == nil && (a.Gen.Live == nil || a.Gen.Live.Online(root.Name, volumes.VolumeOf(root, f.Rel)))
}

// likely are the videos opened lately, each followed by the next one of its
// folder.
func (a *Ahead) likely(ctx context.Context) ([]index.FileRow, error) {
	since := time.Now().Add(-aheadRecent).UnixMilli()
	// The few places opened lately first, then their files.
	rows, err := a.Gen.Store.DB.QueryContext(ctx, `SELECT f.id, f.root, f.parent_rel FROM (
			SELECT root, rel, MAX(at) at FROM (
				SELECT root, rel, at FROM opened_files WHERE at>? UNION ALL
				SELECT root, rel, updated_at FROM watch_progress WHERE updated_at>?)
			GROUP BY root, rel) l
		CROSS JOIN files f ON f.root=l.root AND f.rel=l.rel WHERE `+hovered+` ORDER BY l.at DESC LIMIT ?`, since, since, aheadVideos)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type place struct{ root, rel string }
	var ids []int64
	var in []place
	for rows.Next() {
		var id int64
		var p place
		if err := rows.Scan(&id, &p.root, &p.rel); err != nil {
			return nil, err
		}
		ids, in = append(ids, id), append(in, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	out := []index.FileRow{}
	seen := map[int64]bool{}
	folders := map[place][]index.FileRow{}
	for n, id := range ids {
		beside, ok := folders[in[n]]
		if !ok {
			if beside, err = a.Gen.Store.Select(ctx, hovered+` AND f.root=? AND f.parent_rel=?`, "", []any{in[n].root, in[n].rel}, 0, nil); err != nil {
				return nil, err
			}
			slices.SortFunc(beside, func(x, y index.FileRow) int {
				switch {
				case media.NaturalLess(x.Name, y.Name):
					return -1
				case media.NaturalLess(y.Name, x.Name):
					return 1
				}
				return 0
			})
			folders[in[n]] = beside
		}
		i := slices.IndexFunc(beside, func(x index.FileRow) bool { return x.ID == id })
		if i < 0 {
			continue // gone just now
		}
		for _, f := range beside[i:min(i+2, len(beside))] {
			if !seen[f.ID] {
				seen[f.ID] = true
				out = append(out, f)
			}
		}
	}
	return out, nil
}

// pause is how long to rest after a picture that took this long.
func (a *Ahead) pause(took time.Duration) time.Duration {
	rest := time.Duration(float64(took) * a.Rest)
	if rest > 0 && a.Others != nil && a.Others() > aheadOthers {
		rest = max(rest, time.Minute)
	}
	return min(rest, aheadLong)
}

// Handler makes one picture, then queues the next. A picture that fails does
// not stand in the way of the others.
func (a *Ahead) Handler() jobs.Handler {
	picture := Handler(a.Gen)
	return func(ctx context.Context, j jobs.Job) error {
		if on, err := a.On(); err != nil || !on || a.full() {
			return err
		}
		f, v, ok, err := a.find(ctx)
		if err != nil || !ok {
			return err
		}
		began := time.Now()
		done := func() {}
		if a.Own != nil {
			done = a.Own(f)
		}
		err = picture(ctx, jobs.Job{Kind: jobKind, TargetID: f.ID, Arg: string(v), Priority: j.Priority})
		done()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			slog.Warn("a picture could not be made ahead", "file", f.ID, "err", fmt.Sprintf("%.200v", err))
		}
		if rest := a.pause(time.Since(began)); rest > 0 {
			a.mu.Lock()
			a.next = time.Now().Add(rest)
			a.mu.Unlock()
			// The queue is free for other work meanwhile.
			time.AfterFunc(rest, func() {
				if ctx.Err() == nil {
					_ = a.enqueue("0") // else Kick does it later
				}
			})
			return nil
		}
		// This job still counts as running, so the next needs another name.
		if j.Arg == "0" {
			return a.enqueue("1")
		}
		return a.enqueue("0")
	}
}
