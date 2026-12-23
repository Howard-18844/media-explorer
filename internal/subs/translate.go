package subs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/davidho/media-explorer/internal/idle"
	"github.com/davidho/media-explorer/internal/metadata"
	"github.com/davidho/media-explorer/internal/services"
)

// Langs are the languages a text can be translated into. Traditional Chinese
// is the usual one.
var Langs = map[string]bool{"zh-hant": true, "zh-hans": true, "en": true}

var langNames = map[string]string{"zh-hant": "Traditional Chinese as used in Taiwan", "zh-hans": "Simplified Chinese", "en": "English"}

const (
	batchLines = 40
	around     = 5 // lines before and after that are shown for context
	retryFirst = 5 * time.Minute
	retryMost  = time.Hour
)

// ErrLater: the track can't be read now (its drive is away, say); the task stays.
var ErrLater = errors.New("the file can't be read right now")

// Chat is a service that answers a text. It counts its own requests.
type Chat interface {
	Text(ctx context.Context, prompt string, maxTokens int) (string, error)
}

// Translator works through subtitle_tasks: one batch of lines at a time, and
// only while nobody uses the app unless somebody waits for the task.
type Translator struct {
	DB       *sql.DB
	Idle     *idle.Gate
	Services []Chat // tried in this order
	// Read gives the lines of a track of a video or song (track "": the best
	// one to translate from) and the version of the file they came from.
	Read func(ctx context.Context, root, rel, track, lang string) (cues []Cue, version string, err error)

	mu    sync.Mutex
	wake  chan struct{}
	later map[int64]retry
	// paused: a service did not answer, so no task goes to it for a while.
	paused retry
}

type retry struct {
	at   time.Time
	wait time.Duration
}

func (t *Translator) woken() chan struct{} {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.wake == nil {
		t.wake = make(chan struct{}, 1)
	}
	return t.wake
}

// Wake looks at the tasks again, those waiting for a retry too: something was
// asked for, or a service was set up.
func (t *Translator) Wake() {
	ch := t.woken()
	t.mu.Lock()
	clear(t.later)
	t.paused = retry{}
	t.mu.Unlock()
	select {
	case ch <- struct{}{}:
	default:
	}
}

// Run translates until ctx ends.
func (t *Translator) Run(ctx context.Context) {
	ch := t.woken()
	for {
		wait, err := t.Step(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			slog.Warn("translating subtitles", "err", err)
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
	id                     int64
	root, rel, track, lang string
	direct                 bool
}

// next is the task whose turn it is, or how long until there may be one.
func (t *Translator) next(ctx context.Context) (*task, time.Duration, error) {
	t.mu.Lock()
	paused := time.Until(t.paused.at)
	t.mu.Unlock()
	if paused > 0 {
		return nil, paused, nil
	}
	rows, err := t.DB.QueryContext(ctx, `SELECT id, root, rel, track, lang, direct FROM subtitle_tasks
		WHERE state='waiting' ORDER BY direct DESC, at, id`)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	wait := retryMost
	for rows.Next() {
		var k task
		if err := rows.Scan(&k.id, &k.root, &k.rel, &k.track, &k.lang, &k.direct); err != nil {
			return nil, 0, err
		}
		t.mu.Lock()
		r := t.later[k.id]
		t.mu.Unlock()
		if d := time.Until(r.at); d > 0 {
			wait = min(wait, d)
			continue
		}
		if left := t.Idle.Left(); !k.direct && left > 0 {
			wait = min(wait, left, idle.Recheck) // the times chosen may change
			continue
		}
		return &k, 0, nil
	}
	return nil, wait, rows.Err()
}

// Step translates at most one batch. It answers how long to rest before the
// next one (0: go on at once).
func (t *Translator) Step(ctx context.Context) (time.Duration, error) {
	k, wait, err := t.next(ctx)
	if k == nil || err != nil {
		return wait, err
	}
	cues, version, err := t.Read(ctx, k.root, k.rel, k.track, k.lang)
	switch {
	case ctx.Err() != nil:
		return 0, ctx.Err()
	case errors.Is(err, ErrLater):
		return 0, t.putOff(k, ErrLater.Error())
	case err != nil:
		return 0, t.set(k, `state='failed', problem=?`, err.Error())
	}
	doc := Doc(cues)
	if err := t.set(k, `version=?, doc=?, total=?`, version, doc, len(cues)); err != nil {
		return 0, err
	}
	have := map[int]bool{}
	rows, err := t.DB.QueryContext(ctx, `SELECT n FROM subtitle_lines WHERE doc=? AND lang=?`, doc, k.lang)
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var n int
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return 0, err
		}
		have[n] = true
	}
	if err := rows.Close(); err != nil {
		return 0, err
	}
	var batch []int
	missing := 0
	for i := range cues {
		if !have[i] {
			missing++
			if len(batch) < batchLines {
				batch = append(batch, i)
			}
		}
	}
	if len(batch) == 0 {
		return 0, t.set(k, `state='done', problem=''`)
	}
	lines, askErr := t.translate(ctx, cues, batch, k.lang)
	// What came back is kept whatever happened after it.
	for n, text := range lines {
		if _, err := t.DB.Exec(`INSERT OR REPLACE INTO subtitle_lines(doc,lang,n,text) VALUES(?,?,?,?)`, doc, k.lang, n, text); err != nil {
			return 0, err
		}
	}
	switch {
	case ctx.Err() != nil:
		return 0, ctx.Err()
	case askErr != nil:
		// The next task would meet the same: a request that fails is counted too.
		t.mu.Lock()
		wait := min(max(2*t.paused.wait, retryFirst), retryMost)
		t.paused = retry{time.Now().Add(wait), wait}
		t.mu.Unlock()
		return 0, t.set(k, `problem=?`, why(askErr))
	}
	t.mu.Lock()
	delete(t.later, k.id)
	t.paused = retry{}
	t.mu.Unlock()
	if missing == len(batch) {
		return 0, t.set(k, `state='done', problem=''`)
	}
	return 0, t.set(k, `problem=''`)
}

func (t *Translator) set(k *task, set string, args ...any) error {
	_, err := t.DB.Exec(`UPDATE subtitle_tasks SET `+set+` WHERE id=?`, append(args, k.id)...)
	return err
}

// putOff leaves a task whose file can't be read waiting and tries it again
// later, less and less often.
func (t *Translator) putOff(k *task, problem string) error {
	t.mu.Lock()
	if t.later == nil {
		t.later = map[int64]retry{}
	}
	wait := min(max(2*t.later[k.id].wait, retryFirst), retryMost)
	t.later[k.id] = retry{time.Now().Add(wait), wait}
	t.mu.Unlock()
	return t.set(k, `problem=?`, problem)
}

func why(err error) string {
	switch {
	case errors.Is(err, services.ErrLimit):
		return "The service's limit is reached. It goes on by itself later."
	case notSetUp(err):
		return "Set up a translation service in Settings."
	}
	return "The translation service could not be reached. It tries again later."
}

func notSetUp(err error) bool {
	return errors.Is(err, services.ErrNoKey) || errors.Is(err, services.ErrNoProxy)
}

// errUnusable: a service answered, but not with these lines.
var errUnusable = errors.New("no usable answer")

// translate asks for the lines of batch; when the answer won't do, once more
// in halves. A line no service would do is "". An error means nobody answered:
// the lines not returned are still to do.
func (t *Translator) translate(ctx context.Context, cues []Cue, batch []int, lang string) (map[int]string, error) {
	got, err := t.ask(ctx, cues, batch, lang)
	if err == nil || !errors.Is(err, errUnusable) {
		return got, err
	}
	out := map[int]string{}
	half := (len(batch) + 1) / 2
	for _, part := range [][]int{batch[:half], batch[half:]} {
		if len(part) == 0 {
			continue
		}
		got, err := t.ask(ctx, cues, part, lang)
		switch {
		case errors.Is(err, errUnusable):
			for _, n := range part {
				out[n] = ""
			}
		case err != nil:
			return out, err
		}
		for n, s := range got {
			out[n] = s
		}
	}
	return out, nil
}

func (t *Translator) ask(ctx context.Context, cues []Cue, batch []int, lang string) (map[int]string, error) {
	prompt, size := prompt(cues, batch, lang)
	var failed error = services.ErrNoKey
	unusable := false
	for _, s := range t.Services {
		answer, err := s.Text(ctx, prompt, 3*size+30*len(batch)+500)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		switch {
		case err == nil:
			if got := parse(answer, batch); got != nil {
				return got, nil
			}
			unusable = true
		case errors.Is(err, metadata.ErrBlocked):
			unusable = true
		case notSetUp(failed) || !notSetUp(err):
			failed = err // the one that says most
		}
	}
	if unusable {
		return nil, errUnusable
	}
	return nil, failed
}

func prompt(cues []Cue, batch []int, lang string) (string, int) {
	lines := map[string]string{}
	size := 0
	for _, n := range batch {
		lines[strconv.Itoa(n)] = cues[n].Text
		size += utf8.RuneCountInString(cues[n].Text)
	}
	texts := func(from, to int) string {
		out := []string{}
		for i := max(0, from); i < min(len(cues), to); i++ {
			out = append(out, cues[i].Text)
		}
		b, _ := json.Marshal(out)
		return string(b)
	}
	first, last := batch[0], batch[len(batch)-1]
	b, _ := json.Marshal(lines)
	return fmt.Sprintf(`Translate these numbered lines of subtitles or lyrics (often Japanese, from a voice work) into %s.
Answer with one JSON object only, with exactly the same numbers as keys and one translation each. Do not merge, split, add or drop lines.
Lines before, for context only: %s
Lines after, for context only: %s
Lines to translate: %s`, langNames[lang], texts(first-around, first), texts(last+1, last+1+around), b), size
}

var jsonRe = regexp.MustCompile(`(?s)\{.*\}`)

// parse reads an answer, nil unless it has exactly the lines asked for.
func parse(answer string, batch []int) map[int]string {
	var m map[string]string
	if json.Unmarshal([]byte(jsonRe.FindString(answer)), &m) != nil || len(m) != len(batch) {
		return nil
	}
	out := map[int]string{}
	for _, n := range batch {
		s := oneBlock(m[strconv.Itoa(n)])
		if s == "" {
			return nil
		}
		out[n] = s
	}
	return out
}
