package jsubs

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/davidho/media-explorer/internal/idle"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/metadata"
)

const (
	onKey     = "jav_subs"
	again     = 30 * 24 * time.Hour // a video without any is looked for again after this
	halfAgain = 3 * 24 * time.Hour  // the same when Xunlei could not be asked
	lookEvery = 10 * time.Minute    // for new videos
	firstRest = 10 * time.Minute    // after the site refused; doubles up to maxRest
	maxRest   = 12 * time.Hour
)

// Worker looks for the subtitles of JAV videos that have none, while nobody
// uses the app, and keeps them in the app: no file is put into a folder.
type Worker struct {
	Site  *Site
	Store index.Store
	Idle  *idle.Gate
	// Has reports whether a video has subtitles already, other than those found
	// here; set by the API.
	Has func(f index.FileRow) (bool, error)
	// Kept is told of each that was found; nil: nobody.
	Kept func(f index.FileRow, name string)

	once    sync.Once
	wake    chan struct{}
	mu      sync.Mutex
	problem string
	had     map[int64]time.Time // of the ones due, those seen to have some, and when
	refused map[int64]int       // the site refused at these, in this order: they go last; Run's goroutine only
	turns   int
}

// State is what the settings show.
type State struct {
	On      bool   `json:"on"`
	Found   int    `json:"found"`
	None    int    `json:"none"`
	Waiting int    `json:"waiting"`
	Problem string `json:"problem,omitempty"`
}

// On reports whether it looks by itself; it does unless turned off.
func (w *Worker) On() (bool, error) {
	var v string
	err := w.Store.DB.QueryRow(`SELECT value FROM stream_settings WHERE key=?`, onKey).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	return v != "0", err
}

// Turn turns it on or off. What was found stays.
func (w *Worker) Turn(on bool) error {
	v := "0"
	if on {
		v = "1"
	}
	_, err := w.Store.DB.Exec(`INSERT INTO stream_settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, onKey, v)
	if err == nil && on {
		w.Wake()
	}
	return err
}

func (w *Worker) woken() chan struct{} {
	w.once.Do(func() { w.wake = make(chan struct{}, 1) })
	return w.wake
}

// Wake has it look for new videos now.
func (w *Worker) Wake() {
	select {
	case w.woken() <- struct{}{}:
	default:
	}
}

// State tells how far it is.
func (w *Worker) State(ctx context.Context) (State, error) {
	st := State{}
	var err error
	if st.On, err = w.On(); err != nil {
		return st, err
	}
	if err := w.Store.DB.QueryRowContext(ctx, `SELECT COUNT(CASE WHEN found>0 THEN 1 END), COUNT(CASE WHEN found=0 THEN 1 END) FROM sub_searches`).Scan(&st.Found, &st.None); err != nil {
		return st, err
	}
	list, err := w.due(ctx)
	w.mu.Lock()
	st.Problem = w.problem
	w.mu.Unlock()
	st.Waiting = len(list)
	return st, err
}

// dueFrom are the videos f of a JAV work w (the file, or the folder it is in)
// that nobody added subtitles to and that were not looked for lately. Those
// whose subtitles are poor are among them, until better ones are found. Several
// long videos of one work are its parts, or other cuts: which subtitles go with
// which can't be told, so those are left to be looked for by hand.
const dueFrom = `FROM works w JOIN files f ON f.root=w.root AND f.kind='video' AND (f.rel=w.rel OR f.parent_rel=w.rel)
	WHERE w.source='r18' AND w.code<>'' AND f.duration_ms>=600000 AND f.broken IS NULL AND f.name NOT LIKE '.%' AND COALESCE(f.text_subs,0)<=0
	AND NOT EXISTS(SELECT 1 FROM subtitle_added a WHERE a.root=f.root AND a.rel=f.rel AND NOT(a.web=1 AND ` + poorSearch + `))
	AND NOT EXISTS(SELECT 1 FROM files g WHERE g.root=f.root AND g.parent_rel=f.parent_rel AND g.kind='video' AND g.id<>f.id AND g.duration_ms>=600000
		AND (w.rel=f.parent_rel OR EXISTS(SELECT 1 FROM works v WHERE v.root=g.root AND v.rel=g.rel AND v.code=w.code)))
	AND NOT EXISTS(SELECT 1 FROM sub_searches s WHERE s.root=f.root AND s.rel=f.rel AND (s.at>? OR s.found>0 AND NOT(s.poor=1
		AND EXISTS(SELECT 1 FROM subtitle_added b WHERE b.root=f.root AND b.rel=f.rel AND b.web=1))))`

const poorSearch = `EXISTS(SELECT 1 FROM sub_searches p WHERE p.root=f.root AND p.rel=f.rel AND p.poor=1)`

type due struct {
	id   int64
	code string
}

// due lists them, the latest first. The code is that of the file's own work
// before that of its folder.
func (w *Worker) due(ctx context.Context) ([]due, error) {
	rows, err := w.Store.DB.QueryContext(ctx, `SELECT f.id, w.code, MAX(length(w.rel)) `+dueFrom+` GROUP BY f.id ORDER BY f.id DESC`, time.Now().Add(-again).UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []due
	for rows.Next() {
		var d due
		var n int
		if err := rows.Scan(&d.id, &d.code, &n); err != nil {
			return nil, err
		}
		if at, ok := w.had[d.id]; !ok || time.Since(at) > 24*time.Hour {
			out = append(out, d)
		}
	}
	return out, rows.Err()
}

// Run looks for subtitles until ctx ends.
func (w *Worker) Run(ctx context.Context) {
	rest := firstRest
	for ctx.Err() == nil {
		some, err := w.pass(ctx)
		if ctx.Err() != nil {
			return
		}
		w.mu.Lock()
		w.problem = ""
		if err != nil {
			w.problem = err.Error()
		}
		w.mu.Unlock()
		wait := lookEvery
		if err == nil {
			rest = firstRest
		} else {
			if !errors.Is(err, ErrRefused) {
				slog.Warn("looking for subtitles", "err", err)
			}
			if some {
				rest = firstRest
			}
			wait = rest
			rest = min(2*rest, maxRest)
		}
		t := time.NewTimer(wait)
		select {
		case <-t.C:
		case <-w.woken():
		case <-ctx.Done():
		}
		t.Stop()
	}
}

// pass goes through the videos that are due; some: the site answered for one.
func (w *Worker) pass(ctx context.Context) (some bool, err error) {
	list, err := w.due(ctx)
	if err != nil {
		return some, err
	}
	if w.refused == nil {
		w.refused = map[int64]int{}
	}
	// One the site won't answer for does not keep the others waiting.
	slices.SortStableFunc(list, func(a, b due) int { return w.refused[a.id] - w.refused[b.id] })
	for _, d := range list {
		if on, err := w.On(); err != nil || !on {
			return some, err
		}
		if err := w.Idle.Wait(ctx); err != nil {
			return some, err
		}
		f, err := w.Store.Get(d.id)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return some, err
		}
		if w.Has != nil {
			has, err := w.Has(f)
			if err != nil {
				return some, err
			}
			if has {
				w.mu.Lock()
				if w.had == nil {
					w.had = map[int64]time.Time{}
				}
				w.had[d.id] = time.Now()
				w.mu.Unlock()
				continue
			}
		}
		if _, err = w.look(ctx, f, d.code, false); err != nil && !errors.Is(err, ErrNone) {
			if errors.Is(err, ErrRefused) {
				w.turns++
				w.refused[d.id] = w.turns
			}
			return some, err
		}
		delete(w.refused, d.id)
		some = true
	}
	return some, nil
}

// Code is the JAV code of a video, by its work or its name; "" when there is none.
func (w *Worker) Code(f index.FileRow) (string, error) {
	var code string
	err := w.Store.DB.QueryRow(`SELECT code FROM works WHERE root=? AND (rel=? OR rel=?) AND source='r18' AND code<>'' ORDER BY length(rel) DESC LIMIT 1`,
		f.Root, f.Rel, f.ParentRel).Scan(&code)
	if errors.Is(err, sql.ErrNoRows) {
		return metadata.JAVCode(f.Name, false), nil
	}
	return code, err
}

// Look looks for the subtitles of one video now, keeps them, and returns
// their id.
func (w *Worker) Look(ctx context.Context, f index.FileRow, code string) (int64, error) {
	return w.look(ctx, f, code, true)
}

// look: what is found takes the place of the one before; a poor one only that of
// a poor one, and only by hand.
func (w *Worker) look(ctx context.Context, f index.FileRow, code string, byHand bool) (int64, error) {
	file, err := w.Site.Find(ctx, code, f.DurationMs)
	if err != nil && !errors.Is(err, ErrNone) {
		return 0, err
	}
	none := err != nil
	tx, err := w.Store.DB.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	now := time.Now().UnixMilli()
	at := now
	if file.Half {
		at -= (again - halfAgain).Milliseconds()
	}
	found, id, kept, poor := 0, int64(0), false, file.Poor
	name := file.Name(code)
	if !none {
		found = 1
		var was bool // the one before is poor
		err := tx.QueryRow(`SELECT a.id, COALESCE((SELECT poor FROM sub_searches s WHERE s.root=a.root AND s.rel=a.rel), 1)
			FROM subtitle_added a WHERE a.root=? AND a.rel=? AND a.web=1 LIMIT 1`, f.Root, f.Rel).Scan(&id, &was)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			err = tx.QueryRow(`INSERT INTO subtitle_added(root,rel,name,format,charset,body,user_id,at,web) VALUES(?,?,?,?,'utf-8',?,0,?,1) RETURNING id`,
				f.Root, f.Rel, name, file.Format, file.Body, now).Scan(&id)
			kept = true
		case err == nil && (!file.Poor || byHand && was):
			kept = true
			_, err = tx.Exec(`UPDATE subtitle_added SET name=?, format=?, charset='utf-8', body=?, at=? WHERE id=?`, name, file.Format, file.Body, now, id)
			// How far the other was moved in time, and its translations, are not this one's.
			for _, table := range []string{"subtitle_offsets", "subtitle_tasks"} {
				if err == nil {
					_, err = tx.Exec(`DELETE FROM `+table+` WHERE root=? AND rel=? AND track=?`, f.Root, f.Rel, "a"+strconv.FormatInt(id, 10))
				}
			}
		case err == nil:
			poor = was
		}
		if err != nil {
			return 0, err
		}
	}
	if _, err := tx.Exec(`INSERT INTO sub_searches(root,rel,code,found,at,poor) VALUES(?,?,?,?,?,?)
		ON CONFLICT(root,rel) DO UPDATE SET code=excluded.code, found=max(found, excluded.found), at=excluded.at,
			poor=CASE WHEN excluded.found THEN excluded.poor ELSE poor END`, f.Root, f.Rel, code, found, at, poor); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	if none {
		return 0, ErrNone
	}
	if !kept {
		return id, nil
	}
	slog.Info("found subtitles", "code", code, "lang", file.Lang, "poor", file.Poor)
	if w.Kept != nil {
		w.Kept(f, name)
	}
	return id, nil
}
