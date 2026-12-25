package subsearch

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/davidho/media-explorer/internal/idle"
	"github.com/davidho/media-explorer/internal/subs"
)

const (
	maxLines  = 20000 // a track with more is left out
	lineChars = 500
	pad       = "\x01\x01" // after each line, so that every place in it begins three characters
	deepQuiet = 30 * time.Minute
	replan    = 10 * time.Minute
	between   = 100 * time.Millisecond // a rest between files
	pause     = 20 * time.Millisecond  // between batches, for others to write
)

// ErrLater: it can't be read now (its drive sleeps or is away, say).
var ErrLater = errors.New("the file can't be read right now")

// ErrSlow: reading it took too long. It is tried again after a wait that grows.
var ErrSlow = errors.New("reading took too long")

const (
	firstWait = time.Hour
	mostWait  = 7 * 24 * time.Hour
)

// How many lines are written while others wait to write; a variable for tests.
var batchLines = 2000

type retry struct {
	at   time.Time
	wait time.Duration
}

// Source is one thing lines can be read from: a subtitle file beside the video
// or song ("f:<name from its folder>"), an added one ("a<id>") or the streams
// inside a video ("s", which gives the tracks "s0", "s1", ...).
type Source struct {
	Key, Version string
	// Deep: the whole video has to be read, so only after a long rest.
	Deep bool
}

// Media is a video or song and everything it has lines in.
type Media struct {
	Root, Rel string
	Sources   []Source
}

// Track is the lines of one track.
type Track struct {
	Key  string
	Cues []subs.Cue
}

type work struct {
	root, rel string
	Source
}

// Indexer reads lines into sub_texts, one source at a time, while nobody uses
// the app.
type Indexer struct {
	DB   *sql.DB
	Idle *idle.Gate
	// Plan lists everything with lines, from the index alone: no drive is read.
	Plan func(ctx context.Context) ([]Media, error)
	// Read gives the tracks of a source; none when there is nothing in it.
	Read func(ctx context.Context, root, rel, key string) ([]Track, error)

	mu      sync.Mutex
	queue   []work
	left    map[[2]string]int // sources still to read, by file
	planned time.Time
	slow    map[work]retry // sources that took too long
}

// Run indexes until ctx ends.
func (x *Indexer) Run(ctx context.Context) {
	select { // the first scan goes first
	case <-ctx.Done():
		return
	case <-time.After(30 * time.Second):
	}
	// Lines half written when the server stopped.
	if err := x.clear(ctx); err != nil && ctx.Err() == nil {
		slog.Warn("reading subtitles for searching", "err", err)
	}
	for {
		wait, err := x.Step(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			slog.Warn("reading subtitles for searching", "err", err)
			wait = time.Minute
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// Wake has everything looked at again soon: something was seen to have moved.
func (x *Indexer) Wake() {
	if x == nil {
		return
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if time.Since(x.planned) > time.Minute {
		x.planned = time.Time{}
	}
}

// Left are the videos and songs that are still to be read.
func (x *Indexer) Left() [][2]string {
	if x == nil {
		return nil
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	out := make([][2]string, 0, len(x.left))
	for k := range x.left {
		out = append(out, k)
	}
	return out
}

// Step reads at most one source and answers how long to rest.
func (x *Indexer) Step(ctx context.Context) (time.Duration, error) {
	// Before anything, the plan too: it goes through the whole index.
	if left := x.Idle.Left(); left > 0 {
		return min(left, idle.Recheck), nil
	}
	x.mu.Lock()
	old := time.Since(x.planned) >= replan
	x.mu.Unlock()
	if old {
		if err := x.plan(ctx); err != nil {
			return 0, err
		}
	}
	x.mu.Lock()
	var w work
	ok := false
	// The deep ones are last in the queue and wait there for their time.
	if len(x.queue) > 0 && (!x.queue[0].Deep || x.Idle.Quiet() >= deepQuiet) {
		w, ok = x.queue[0], true
		x.queue = x.queue[1:]
	}
	x.mu.Unlock()
	if !ok {
		return idle.Recheck, nil
	}
	tracks, err := x.Read(ctx, w.root, w.rel, w.Key)
	switch {
	case ctx.Err() != nil:
		return 0, ctx.Err()
	case errors.Is(err, ErrSlow):
		x.putOff(w)
		x.done(w)
		return between, nil
	case errors.Is(err, ErrLater):
		x.done(w) // not being read: the next plan queues it again
		return between, nil
	case err != nil:
		return 0, err
	}
	if err := x.store(ctx, w, tracks); err != nil {
		return 0, err
	}
	x.mu.Lock()
	delete(x.slow, w)
	x.mu.Unlock()
	x.done(w)
	return between, nil
}

func (x *Indexer) putOff(w work) {
	x.mu.Lock()
	defer x.mu.Unlock()
	wait := min(max(firstWait, 2*x.slow[w].wait), mostWait)
	if x.slow == nil {
		x.slow = map[work]retry{}
	}
	x.slow[w] = retry{time.Now().Add(wait), wait}
}

// drop removes one text, its lines a batch at a time.
func (x *Indexer) drop(ctx context.Context, id int64) error {
	for {
		res, err := x.DB.ExecContext(ctx, `DELETE FROM sub_cues WHERE id IN (SELECT id FROM sub_cues WHERE text_id=? LIMIT ?)`, id, batchLines)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n < int64(batchLines) {
			break
		}
		time.Sleep(pause)
	}
	_, err := x.DB.ExecContext(ctx, `DELETE FROM sub_texts WHERE id=?`, id)
	return err
}

// dropAll removes the texts a query of ids finds.
func (x *Indexer) dropAll(ctx context.Context, q string, args ...any) error {
	rows, err := x.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	for _, id := range ids {
		if err := x.drop(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// clear removes what was not written to the end: a text has no version until
// its last line is in.
func (x *Indexer) clear(ctx context.Context) error {
	return x.dropAll(ctx, `SELECT id FROM sub_texts WHERE version=''`)
}

// done takes a source off the count of those to read.
func (x *Indexer) done(w work) {
	x.mu.Lock()
	defer x.mu.Unlock()
	k := [2]string{w.root, w.rel}
	if x.left[k]--; x.left[k] <= 0 {
		delete(x.left, k)
	}
}

// ofSource is the condition for the rows of one source.
const ofSource = `root=?1 AND rel=?2 AND (track=?3 OR (?3='s' AND track GLOB 's*'))`

// plan queues what is new or changed and drops what is gone.
func (x *Indexer) plan(ctx context.Context) error {
	if err := x.clear(ctx); err != nil {
		return err
	}
	media, err := x.Plan(ctx)
	if err != nil {
		return err
	}
	type key struct{ root, rel, source string }
	have := map[key]string{} // version
	ids := map[key][]int64{}
	rows, err := x.DB.QueryContext(ctx, `SELECT id, root, rel, track, version FROM sub_texts`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var k key
		var version string
		if err := rows.Scan(&id, &k.root, &k.rel, &k.source, &version); err != nil {
			return err
		}
		if strings.HasPrefix(k.source, "s") {
			k.source = "s"
		}
		have[k] = version
		ids[k] = append(ids[k], id)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	var queue []work
	left := map[[2]string]int{}
	for _, m := range media {
		for _, s := range m.Sources {
			k := key{m.Root, m.Rel, s.Key}
			v, ok := have[k]
			delete(ids, k)
			x.mu.Lock()
			wait := time.Until(x.slow[work{m.Root, m.Rel, s}].at)
			x.mu.Unlock()
			if wait <= 0 && (!ok || v != s.Version) {
				queue = append(queue, work{m.Root, m.Rel, s})
				left[[2]string{m.Root, m.Rel}]++
			}
		}
	}
	for _, list := range ids { // gone
		for _, id := range list {
			if err := x.drop(ctx, id); err != nil {
				return err
			}
		}
	}
	// Added ones are in the database, so they come first; then files, then
	// what is inside videos, and last what needs a video read through.
	rank := func(w work) int {
		switch {
		case w.Deep:
			return 3
		case w.Key == "s":
			return 2
		case strings.HasPrefix(w.Key, "f:"):
			return 1
		}
		return 0
	}
	slices.SortStableFunc(queue, func(a, b work) int { return rank(a) - rank(b) })
	x.mu.Lock()
	x.queue, x.left, x.planned = queue, left, time.Now()
	x.mu.Unlock()
	return nil
}

// store puts what was read in place of what the source had. A source with no
// lines gets an empty row, so it is not read again until it changes.
func (x *Indexer) store(ctx context.Context, w work, tracks []Track) error {
	tracks = slices.DeleteFunc(tracks, func(t Track) bool {
		if len(t.Cues) <= maxLines {
			return false
		}
		slog.Info("subtitles too long to search", "file", w.rel, "lines", len(t.Cues))
		return true
	})
	if len(tracks) == 0 {
		tracks = []Track{{Key: w.Key}}
	}
	if err := x.dropAll(ctx, `SELECT id FROM sub_texts WHERE `+ofSource, w.root, w.rel, w.Key); err != nil {
		return err
	}
	// The texts first, without a version, so nothing shows or counts as read
	// until the last line is in. Then the lines, a batch at a time.
	ids := make([]int64, len(tracks))
	now := time.Now().UnixMilli()
	err := x.tx(ctx, func(tx *sql.Tx) error {
		for i, t := range tracks {
			if err := tx.QueryRowContext(ctx, `INSERT INTO sub_texts(root, rel, track, version, at) VALUES(?,?,?,'',?) RETURNING id`,
				w.root, w.rel, t.Key, now).Scan(&ids[i]); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for i, t := range tracks {
		for from := 0; from < len(t.Cues); from += batchLines {
			batch := t.Cues[from:min(len(t.Cues), from+batchLines)]
			if err := x.tx(ctx, func(tx *sql.Tx) error { return addLines(ctx, tx, ids[i], batch) }); err != nil {
				return err
			}
			time.Sleep(pause)
		}
	}
	// By id: a rename meanwhile has moved the rows.
	return x.tx(ctx, func(tx *sql.Tx) error {
		for _, id := range ids {
			if _, err := tx.ExecContext(ctx, `UPDATE sub_texts SET version=? WHERE id=?`, w.Version, id); err != nil {
				return err
			}
		}
		return nil
	})
}

func (x *Indexer) tx(ctx context.Context, f func(*sql.Tx) error) error {
	tx, err := x.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := f(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// addLines adds lines of one text, in the order they show: the line before and
// after have the ids beside.
func addLines(ctx context.Context, tx *sql.Tx, text int64, cues []subs.Cue) error {
	cue, err := tx.PrepareContext(ctx, `INSERT INTO sub_cues(text_id, start_ms, end_ms, text) VALUES(?,?,?,?)`)
	if err != nil {
		return err
	}
	defer cue.Close()
	// New lines get the ids after the highest one. Words left there by a row
	// that a move replaced would be theirs.
	if _, err := tx.ExecContext(ctx, `DELETE FROM cue_fts WHERE rowid>(SELECT COALESCE(MAX(id), 0) FROM sub_cues)`); err != nil {
		return err
	}
	word, err := tx.PrepareContext(ctx, `INSERT INTO cue_fts(rowid, text) VALUES(?,?)`)
	if err != nil {
		return err
	}
	defer word.Close()
	for _, c := range cues {
		line := c.Text
		if r := []rune(line); len(r) > lineChars {
			line = string(r[:lineChars])
		}
		res, err := cue.ExecContext(ctx, text, c.Start, c.End, line)
		if err != nil {
			return err
		}
		row, err := res.LastInsertId()
		if err != nil {
			return err
		}
		if _, err := word.ExecContext(ctx, row, Norm(line)+pad); err != nil {
			return err
		}
	}
	return nil
}
