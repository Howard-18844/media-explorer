// Package hear makes subtitles from the sound of songs, voice works and videos
// with whisper.cpp, on this server or on a second computer the admin names.
// The sound is done in parts of a few minutes, each kept on its own, so a
// restart, or somebody starting to use the app, loses one part at most.
package hear

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/davidho/media-explorer/internal/idle"
)

// Langs are the languages that can be asked for; "auto" finds out.
var Langs = map[string]bool{"ja": true, "auto": true, "en": true, "zh": true, "ko": true, Asmr: true}

// Asmr asks for Chinese written straight from Japanese voices. Only the
// computer with that model can (tools/asmr), so its tasks wait until it is on:
// a file is never half Chinese, half Japanese.
const Asmr = "zh-hant"

var (
	// ErrLater: the file can't be read now (its drive rests or is away); the task stays.
	ErrLater = errors.New("the file can't be read right now")
	// ErrGone: the file is no longer there.
	ErrGone = errors.New("the file is gone")
)

const (
	retryFirst = 5 * time.Minute
	retryMost  = time.Hour
	recheck    = 30 * time.Second // how often a wait looks again
	awayWait   = 2 * time.Minute  // how often the ASMR computer is looked for
	startWait  = 20 * time.Second // how often Colab is looked at while it starts
	noSpeech   = "No speech was found."
	asmrOff    = "Waits for the ASMR computer to be turned on."
	colabOff   = "Waits for the ASMR computer or a free graphics card of Google Colab."
	colabStart = "Google Colab is being started, which takes a few minutes."
	maxTries   = 5 // goes at one part before the task is given up
	tooOften   = "It failed 5 times, so it is not tried again. You can ask for it again."
)

// Source is the file a task listens to.
type Source struct {
	Path       string // on disk
	Version    string // changes when the file does
	DurationMs int64  // 0: not known
	Done       func() // called when the reading is over; may be nil
}

// Colab writes Chinese for Japanese voices on a computer of Google's.
// (internal/colab)
type Colab interface {
	// Start answers at once: nil when it can listen, ErrStarting while it is
	// getting there, ErrUnreachable when it can't now.
	Start() error
	Hear(ctx context.Context, wav string) ([]Line, error)
}

// Worker works through hear_tasks: one part of one file at a time.
type Worker struct {
	DB     *sql.DB
	Idle   *idle.Gate
	Dir    string // the models
	Temp   string // the parts being worked on
	Binary string // whisper-cli; "": there is none
	FFmpeg string // "": "ffmpeg"
	// Source is the file of a task. A drive that rests is not woken unless
	// somebody waits (direct).
	Source func(ctx context.Context, root, rel string, direct bool) (Source, error)
	// Watching reports that somebody watches a converted video.
	Watching func() bool
	// Busy reports that something somebody waits for is being made, for a
	// moment: programs run here stand still meanwhile. nil: they never do.
	Busy  func() bool
	Proxy func() *url.URL // for downloads only; nil: none
	Colab Colab           // nil: there is none
	Free  func(dir string) (int64, error)

	Models    []Model       // nil: the usual ones
	Base      string        // where models are downloaded from; "": huggingface.co
	PartMs    int64         // 0: five minutes
	SlackMs   int64         // how far a pause is looked for either side; 0: 30 s
	StallWait time.Duration // a download without a byte this long is given up; 0: a minute
	// While a part runs, Watching is asked this often; 0: every 3 s.
	WatchEvery time.Duration
	// How long nobody must have watched before a paused part starts again; 0: a minute,
	// less: none.
	Calm time.Duration

	mu       sync.Mutex
	wake     chan struct{}
	later    map[int64]retry
	tries    map[int64]attempts // of the part a task is at; forgotten on a restart
	watched  time.Time          // when somebody was last seen watching
	away     time.Time          // until when the ASMR computer is not looked for
	running  int64              // the task whose part is being made
	stop     context.CancelFunc
	download download
}

type retry struct {
	at   time.Time
	wait time.Duration
}

type attempts struct {
	doneMs int64 // the part
	n      int
}

// Settings are what an admin chose.
type Settings struct {
	Model   string `json:"model"`
	Threads int    `json:"threads"`
	Address string `json:"address"` // of a second computer; "": this server
	Asmr    string `json:"asmr"`    // of the computer for ASMR; "": there is none
	Colab   bool   `json:"colab"`   // Google Colab may do the ASMR while that computer is off
}

// ForAsmr reports whether something is set up that writes Chinese for Japanese voices.
func (s Settings) ForAsmr() bool { return s.Asmr != "" || s.Colab }

// Settings reads them.
func (w *Worker) Settings() (Settings, error) {
	s := Settings{Model: DefaultModel, Threads: 2}
	err := w.DB.QueryRow(`SELECT model, threads, address, asmr, colab FROM hear_settings WHERE id=1`).Scan(&s.Model, &s.Threads, &s.Address, &s.Asmr, &s.Colab)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return s, err
}

// SetSettings keeps them; they must have been checked (Check).
func (w *Worker) SetSettings(s Settings) error {
	_, err := w.DB.Exec(`INSERT INTO hear_settings(id,model,threads,address,asmr,colab) VALUES(1,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET model=excluded.model, threads=excluded.threads, address=excluded.address, asmr=excluded.asmr, colab=excluded.colab`,
		s.Model, s.Threads, s.Address, s.Asmr, s.Colab)
	if err == nil {
		// Set up anew: every task may try again.
		w.mu.Lock()
		clear(w.tries)
		clear(w.later)
		w.mu.Unlock()
		w.Wake()
	}
	return err
}

// Forget gives a task that is asked for again all its attempts anew.
func (w *Worker) Forget(id int64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.tries, id)
	delete(w.later, id)
}

// Check tidies s and says what is wrong with it.
func (w *Worker) Check(s *Settings) error {
	if _, ok := w.model(s.Model); !ok {
		return errors.New("unknown model")
	}
	if s.Threads < 1 || s.Threads > 4 {
		return errors.New("threads are from 1 to 4")
	}
	var err, aerr error
	s.Address, err = CleanAddress(s.Address)
	s.Asmr, aerr = CleanAddress(s.Asmr)
	return errors.Join(err, aerr)
}

func (w *Worker) woken() chan struct{} {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.wake == nil {
		w.wake = make(chan struct{}, 1)
	}
	return w.wake
}

// Wake looks at the tasks again: something was asked for or set up.
func (w *Worker) Wake() {
	ch := w.woken()
	w.mu.Lock()
	w.away = time.Time{}
	// Not those that failed: unrelated asking must not use up their attempts.
	for id := range w.later {
		if _, failed := w.tries[id]; !failed {
			delete(w.later, id)
		}
	}
	w.mu.Unlock()
	select {
	case ch <- struct{}{}:
	default:
	}
}

// Stop ends the part being made when it is of task id (0: any), because the
// task was called off or started over.
func (w *Worker) Stop(id int64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stop != nil && (id == 0 || w.running == id) {
		w.stop()
	}
}

// Run works until ctx ends.
func (w *Worker) Run(ctx context.Context) {
	ch := w.woken()
	// What a stop in the middle left behind.
	os.RemoveAll(w.Temp)
	defer os.RemoveAll(w.Temp)
	defer w.CancelDownload()
	w.mu.Lock()
	w.download.parent = ctx
	w.mu.Unlock()
	for {
		wait, err := w.Step(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			slog.Warn("making subtitles from the sound", "err", err)
			wait = time.Minute
		}
		if wait <= 0 {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-ch:
		case <-time.After(wait):
		}
	}
}

type task struct {
	id, gen, user, doneMs, totalMs int64
	root, rel, lang, found         string
	version                        string
	direct                         bool
}

// next is the task whose turn it is, or how long until there may be one.
func (w *Worker) next(ctx context.Context) (*task, time.Duration, error) {
	if w.Watching != nil && w.Watching() {
		w.sawWatching()
		return nil, recheck, nil
	}
	// A part that was paused does not start again between two pieces of a video.
	calm := w.Calm
	if calm == 0 {
		calm = time.Minute
	}
	w.mu.Lock()
	watched := w.watched
	w.mu.Unlock()
	if d := time.Until(watched.Add(calm)); !watched.IsZero() && d > 0 {
		return nil, min(d, recheck), nil
	}
	left := w.Idle.Left()
	rows, err := w.DB.QueryContext(ctx, `SELECT id, gen, user_id, done_ms, total_ms, root, rel, lang, found, version, direct
		FROM hear_tasks WHERE state='waiting' ORDER BY direct DESC, at, id`)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	wait := retryMost
	for rows.Next() {
		var k task
		if err := rows.Scan(&k.id, &k.gen, &k.user, &k.doneMs, &k.totalMs, &k.root, &k.rel, &k.lang, &k.found, &k.version, &k.direct); err != nil {
			return nil, 0, err
		}
		w.mu.Lock()
		r, away := w.later[k.id], w.away
		w.mu.Unlock()
		if d := time.Until(away); k.lang == Asmr && d > 0 {
			wait = min(wait, d)
			continue
		}
		if d := time.Until(r.at); d > 0 {
			wait = min(wait, d)
			continue
		}
		if !k.direct && left > 0 {
			wait = min(wait, left, idle.Recheck)
			continue
		}
		return &k, 0, nil
	}
	return nil, wait, rows.Err()
}

func (w *Worker) sawWatching() {
	w.mu.Lock()
	w.watched = time.Now()
	w.mu.Unlock()
}

// pause ends the part being made, by cancel, once somebody starts to watch.
func (w *Worker) pause(ctx context.Context, cancel context.CancelFunc) {
	every := w.WatchEvery
	if every <= 0 {
		every = 3 * time.Second
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if w.Watching() {
				w.sawWatching()
				cancel()
				return
			}
		}
	}
}

// Step makes at most one part. It answers how long to rest before the next
// one (0: go on at once).
func (w *Worker) Step(ctx context.Context) (time.Duration, error) {
	k, wait, err := w.next(ctx)
	if k == nil || err != nil {
		return wait, err
	}
	// Stop and a pause end only this part; what was finished stays.
	pctx, cancel := context.WithCancel(ctx)
	defer cancel()
	w.mu.Lock()
	w.running, w.stop = k.id, cancel
	w.mu.Unlock()
	defer func() {
		w.mu.Lock()
		w.running, w.stop = 0, nil
		w.mu.Unlock()
	}()
	if w.Watching != nil {
		go w.pause(pctx, cancel)
	}
	err = w.part(pctx, k)
	switch {
	case ctx.Err() != nil:
		return 0, ctx.Err()
	case pctx.Err() != nil: // called off, started over or paused: no attempt
		return 0, nil
	case errors.Is(err, ErrLater):
		return 0, w.putOff(k, ErrLater.Error())
	case errors.Is(err, ErrStarting):
		w.mu.Lock()
		w.away = time.Now().Add(startWait) // others go on meanwhile
		w.mu.Unlock()
		return 0, w.asmrSay(colabStart)
	case errors.Is(err, ErrUnreachable) && k.lang == Asmr:
		return 0, w.asmrAway()
	case errors.Is(err, ErrUnreachable):
		return 0, w.putOff(k, "The other computer could not be reached. It tries again later.")
	case errors.Is(err, errRemote):
		return 0, w.failed(k, "The other computer did not answer as expected. It tries again later.")
	case errors.Is(err, errNotSetUp):
		return 0, w.putOff(k, "An admin has to set this up in Settings.")
	case errors.Is(err, errOnlyJapanese):
		return 0, w.fail(k, "This model only knows Japanese. Choose another model in Settings.")
	case errors.Is(err, ErrGone):
		return 0, w.fail(k, "The file is gone.")
	case errors.Is(err, errNoSound):
		return 0, w.fail(k, "The sound of this file could not be read.")
	case errors.Is(err, errBroken):
		slog.Warn("the speech program does not run", "err", err)
		return 0, w.failed(k, "The speech program stopped or did not start. It tries again later.")
	case errors.Is(err, errEngine):
		slog.Warn("making subtitles from the sound", "root", k.root, "file", k.rel, "err", err)
		return 0, w.fail(k, "The speech program could not do this file.")
	case err != nil:
		if perr := w.failed(k, "Something went wrong. It tries again later."); perr != nil {
			return 0, perr
		}
		return 0, err
	}
	w.Forget(k.id)
	return 0, nil
}

// set changes the task, unless it was called off or started over meanwhile.
func (w *Worker) set(k *task, set string, args ...any) error {
	_, err := w.DB.Exec(`UPDATE hear_tasks SET `+set+` WHERE id=? AND gen=? AND state='waiting'`, append(args, k.id, k.gen)...)
	return err
}

func (w *Worker) fail(k *task, problem string) error {
	return w.set(k, `state='failed', problem=?`, problem)
}

// failed counts an attempt on the part of k that went wrong.
func (w *Worker) failed(k *task, problem string) error {
	w.mu.Lock()
	if w.tries == nil {
		w.tries = map[int64]attempts{}
	}
	a := w.tries[k.id]
	if a.doneMs != k.doneMs {
		a = attempts{doneMs: k.doneMs}
	}
	a.n++
	w.tries[k.id] = a
	w.mu.Unlock()
	if a.n >= maxTries {
		w.Forget(k.id)
		return w.fail(k, tooOften)
	}
	return w.putOff(k, problem)
}

// putOff leaves a task for later. Nobody waits for it any more, so it neither
// wakes a drive that rests nor runs while the app is used.
func (w *Worker) putOff(k *task, problem string) error {
	w.mu.Lock()
	if w.later == nil {
		w.later = map[int64]retry{}
	}
	wait := min(max(2*w.later[k.id].wait, retryFirst), retryMost)
	w.later[k.id] = retry{time.Now().Add(wait), wait}
	w.mu.Unlock()
	return w.set(k, `problem=?, direct=0`, problem)
}

// asmrAway leaves all tasks for the ASMR computer until it is on. It was
// looked for before the file was, so their drives rest meanwhile, and what
// somebody waits for still goes first.
func (w *Worker) asmrAway() error {
	w.mu.Lock()
	w.away = time.Now().Add(awayWait)
	w.mu.Unlock()
	s, err := w.Settings()
	if err != nil {
		return err
	}
	if s.Colab && w.Colab != nil {
		return w.asmrSay(colabOff)
	}
	return w.asmrSay(asmrOff)
}

// asmrSay tells all tasks for the ASMR computer what they wait for.
func (w *Worker) asmrSay(what string) error {
	_, err := w.DB.Exec(`UPDATE hear_tasks SET problem=?1 WHERE state='waiting' AND lang=?2 AND problem<>?1`, what, Asmr)
	return err
}

// asmrBack says so on those that waited for it.
func (w *Worker) asmrBack() error {
	_, err := w.DB.Exec(`UPDATE hear_tasks SET problem='' WHERE state='waiting' AND lang=? AND problem IN (?,?,?)`, Asmr, asmrOff, colabOff, colabStart)
	return err
}

// part listens to the next stretch of the file of k.
func (w *Worker) part(ctx context.Context, k *task) error {
	set, err := w.Settings()
	if err != nil {
		return err
	}
	eng, err := w.engine(ctx, set, k.lang)
	if err != nil {
		return err
	}
	if k.lang == Asmr {
		if err := w.asmrBack(); err != nil {
			return err
		}
	}
	src, err := w.Source(ctx, k.root, k.rel, k.direct)
	if err != nil {
		return err
	}
	// The drive is read while the part is cut, not while it is listened to: our
	// mark on it must not hide that somebody else uses it.
	var once sync.Once
	release := func() {
		if src.Done != nil {
			once.Do(src.Done)
		}
	}
	defer release()
	if src.Version != k.version {
		// Another file under this name: what was heard is not about it.
		if _, err := w.DB.Exec(`DELETE FROM hear_parts WHERE task=?`, k.id); err != nil {
			return err
		}
		k.version, k.doneMs, k.totalMs, k.found = src.Version, 0, src.DurationMs, ""
		if err := w.set(k, `version=?, done_ms=0, total_ms=?, found=''`, k.version, k.totalMs); err != nil {
			return err
		}
	}
	var start int64
	var ended bool
	// end_ms 0 < start_ms marks the last part.
	if err := w.DB.QueryRow(`SELECT COALESCE(MAX(end_ms),0), COALESCE(MIN(end_ms),1)<0 FROM hear_parts WHERE task=?`, k.id).Scan(&start, &ended); err != nil {
		return err
	}
	if ended {
		return w.finish(k, eng.key)
	}
	if err := os.MkdirAll(w.Temp, 0o755); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(w.Temp, "part-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	began := time.Now()
	p, err := w.cut(ctx, src.Path, dir, start)
	release()
	if err != nil {
		return err
	}
	lang := k.lang
	if lang == "auto" && k.found != "" {
		lang = k.found
	}
	var lines []Line
	if p.sound {
		var found string
		if lines, found, err = eng.hear(ctx, p.wav, lang, set.Threads); err != nil {
			return err
		}
		lines = place(lines, start, p.next-start, p.last)
		if k.lang == "auto" && k.found == "" && len(Clean(lines)) > 0 && Langs[found] && found != "auto" {
			k.found = found
		}
	}
	took := time.Since(began)
	b, err := json.Marshal(lines)
	if err != nil {
		return err
	}
	// The last part ends before it starts, which no other does: see above.
	end := p.next
	if p.last {
		end = -1
	}
	doneMs := p.next
	if p.last {
		k.totalMs = max(p.next, 0)
	} else if k.totalMs > 0 {
		k.totalMs = max(k.totalMs, doneMs)
	}
	tx, err := w.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`UPDATE hear_tasks SET done_ms=?, total_ms=?, found=?, model=?, problem='' WHERE id=? AND gen=? AND state='waiting'`,
		doneMs, k.totalMs, k.found, eng.key, k.id, k.gen)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil // called off or started over
	}
	if _, err := tx.Exec(`INSERT OR REPLACE INTO hear_parts(task,start_ms,end_ms,lines) VALUES(?,?,?,?)`, k.id, start, end, string(b)); err != nil {
		return err
	}
	if heard := p.next - start; p.sound && heard > 0 && took > 0 {
		speed := float64(heard) / float64(took.Milliseconds()+1)
		if _, err := tx.Exec(`INSERT INTO hear_speed(model,speed) VALUES(?,?)
			ON CONFLICT(model) DO UPDATE SET speed=speed*0.7+excluded.speed*0.3`, eng.key, speed); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if p.last {
		return w.finish(k, eng.key)
	}
	return nil
}

// finish keeps all that was heard as an added subtitle, in place of the one
// made before.
func (w *Worker) finish(k *task, model string) error {
	tx, err := w.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Its place is read again: it may have been renamed meanwhile.
	var root, rel, lang, found string
	err = tx.QueryRow(`SELECT root, rel, lang, found FROM hear_tasks WHERE id=? AND gen=? AND state='waiting'`, k.id, k.gen).Scan(&root, &rel, &lang, &found)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	rows, err := tx.Query(`SELECT lines FROM hear_parts WHERE task=? ORDER BY start_ms`, k.id)
	if err != nil {
		return err
	}
	var all []Line
	for rows.Next() {
		var s string
		var l []Line
		if err := rows.Scan(&s); err != nil {
			rows.Close()
			return err
		}
		if err := json.Unmarshal([]byte(s), &l); err != nil {
			rows.Close()
			return err
		}
		all = join(all, l)
	}
	// A read that stops half way must not pass for the end of the parts.
	if err := rows.Err(); err != nil {
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if all = Clean(all); len(all) == 0 {
		// Asked again, it is listened to again. Nothing made before is touched.
		if _, err := tx.Exec(`DELETE FROM hear_parts WHERE task=?`, k.id); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE hear_tasks SET state='failed', problem=?, done_ms=0 WHERE id=?`, noSpeech, k.id); err != nil {
			return err
		}
		return tx.Commit()
	}
	if lang == "auto" {
		lang = found
	}
	name := "From the sound.srt"
	if lang != "" && lang != "auto" {
		name = "From the sound (" + lang + ").srt"
	}
	body := SRT(all)
	now := time.Now().UnixMilli()
	var id int64
	err = tx.QueryRow(`SELECT id FROM subtitle_added WHERE root=? AND rel=? AND heard=1 ORDER BY id LIMIT 1`, root, rel).Scan(&id)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		_, err = tx.Exec(`INSERT INTO subtitle_added(root,rel,name,format,charset,body,user_id,at,heard) VALUES(?,?,?,'srt','',?,?,?,1)`,
			root, rel, name, body, k.user, now)
	case err == nil:
		// The same row, so that it stays chosen and its moved timing stays.
		if _, err = tx.Exec(`DELETE FROM subtitle_tasks WHERE root=? AND rel=? AND track=?`, root, rel, fmt.Sprintf("a%d", id)); err == nil {
			_, err = tx.Exec(`UPDATE subtitle_added SET name=?, format='srt', charset='', body=?, user_id=?, at=? WHERE id=?`, name, body, k.user, now, id)
		}
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE hear_tasks SET state='done', problem='', model=?, done_ms=total_ms WHERE id=?`, model, k.id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM hear_parts WHERE task=?`, k.id); err != nil {
		return err
	}
	return tx.Commit()
}

// Speed is how fast model has been (seconds of sound per second), 0: not yet.
func (w *Worker) Speed(model string) float64 {
	var v float64
	w.DB.QueryRow(`SELECT speed FROM hear_speed WHERE model=?`, model).Scan(&v)
	return v
}

// Ready says why nothing can be made: "" when it can, "program" without
// whisper-cli, "model" without the chosen model.
func (w *Worker) Ready() (string, error) {
	s, err := w.Settings()
	switch {
	case err != nil:
		return "", err
	case s.Address != "":
		return "", nil
	case w.Binary == "":
		return "program", nil
	}
	if _, ok := w.local(s.Model, "ja"); !ok {
		return "model", nil
	}
	return "", nil
}

func lower(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

func (w *Worker) path(file string) string { return filepath.Join(w.Dir, file) }
