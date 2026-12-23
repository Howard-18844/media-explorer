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
	batchChars = 6000
	lineChars  = 500 // a longer line is left as it is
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

// Resume ends the rest after a service's failures, because the services were
// set up anew.
func (t *Translator) Resume() {
	t.mu.Lock()
	t.paused = retry{}
	t.mu.Unlock()
	t.Wake()
}

// Wake looks at the tasks again, those waiting for a retry too: something was
// asked for. A service that rests after failures goes on resting.
func (t *Translator) Wake() {
	ch := t.woken()
	t.mu.Lock()
	clear(t.later)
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
	missing, size := 0, 0
	full := false
	for i := range cues {
		if have[i] {
			continue
		}
		n := utf8.RuneCountInString(cues[i].Text)
		if n > lineChars { // never sent: '' shows the line as it is
			if _, err := t.DB.Exec(`INSERT OR REPLACE INTO subtitle_lines(doc,lang,n,text) VALUES(?,?,?,'')`, doc, k.lang, i); err != nil {
				return 0, err
			}
			continue
		}
		missing++
		if full = full || len(batch) == batchLines || size+n > batchChars; !full {
			batch = append(batch, i)
			size += n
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

// refusedAlone is how many single lines are refused, with nothing translated,
// before the service is taken to refuse everything.
const refusedAlone = 6

// translate asks for the lines of batch; when the answer won't do, once more
// in halves, and when the request is refused, in halves down to the line at
// fault. A line no service would do is "". An error means nobody answered:
// the lines not returned are still to do.
func (t *Translator) translate(ctx context.Context, cues []Cue, batch []int, lang string) (map[int]string, error) {
	out := map[int]string{}
	got, alone, probed := 0, 0, false
	keep := func(lines map[int]string) {
		for n, s := range lines {
			out[n] = s
			got++
		}
	}
	// bare: without the lines around, one of which may be what is refused.
	var do func(part []int, halved, bare bool) error
	do = func(part []int, halved, bare bool) error {
		if _, done := out[part[0]]; done && len(part) == 1 {
			return nil
		}
		lines, err := t.ask(ctx, cues, part, lang, bare)
		refused := errors.Is(err, services.ErrRefused)
		switch {
		case err == nil:
			keep(lines)
			return nil
		case errors.Is(err, errUnusable) && (halved || len(part) == 1):
			for _, n := range part {
				out[n] = ""
			}
			return nil
		case refused && len(part) == 1 && !bare:
			return do(part, halved, true)
		case refused && len(part) == 1:
			out[part[0]] = ""
			if alone++; alone >= refusedAlone && got == 0 && !probed {
				// One more line, from the far end: refused too, and it is not the lines.
				probed = true
				lines, err := t.ask(ctx, cues, batch[len(batch)-1:], lang, true)
				if err != nil {
					clear(out)
					return err
				}
				keep(lines)
			}
			return nil
		case refused, errors.Is(err, errUnusable):
			halved = halved || errors.Is(err, errUnusable)
			bare = bare || refused
			half := (len(part) + 1) / 2
			if err := do(part[:half], halved, bare); err != nil {
				return err
			}
			return do(part[half:], halved, bare)
		}
		return err
	}
	// With one line there is nothing to halve, so it is asked twice.
	if len(batch) == 1 {
		lines, err := t.ask(ctx, cues, batch, lang, false)
		switch {
		case err == nil:
			return lines, nil
		case errors.Is(err, errUnusable):
			return out, do(batch, true, false)
		case errors.Is(err, services.ErrRefused):
			return out, do(batch, false, true)
		}
		return out, err
	}
	err := do(batch, false, false)
	return out, err
}

func (t *Translator) ask(ctx context.Context, cues []Cue, batch []int, lang string, bare bool) (map[int]string, error) {
	prompt, size := prompt(cues, batch, lang, bare)
	var failed error = services.ErrNoKey
	unusable, refused := false, false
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
		case errors.Is(err, services.ErrRefused):
			refused = true
		case notSetUp(failed) || !notSetUp(err):
			failed = err // the one that says most
		}
	}
	if unusable {
		return nil, errUnusable
	}
	if refused && notSetUp(failed) { // no other service failed to answer
		return nil, services.ErrRefused
	}
	return nil, failed
}

// prompt asks for the lines of batch, with those around them unless bare.
func prompt(cues []Cue, batch []int, lang string, bare bool) (string, int) {
	lines := map[string]string{}
	size := 0
	for _, n := range batch {
		lines[strconv.Itoa(n)] = cues[n].Text
		size += utf8.RuneCountInString(cues[n].Text)
	}
	texts := func(from, to int) string {
		out := []string{}
		for i := max(0, from); !bare && i < min(len(cues), to); i++ {
			if utf8.RuneCountInString(cues[i].Text) <= lineChars {
				out = append(out, cues[i].Text)
			}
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
