package subs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/davidho/media-explorer/internal/db"
	"github.com/davidho/media-explorer/internal/services"
)

// fake answers every line it is asked for, prefixed, unless mangle says else.
type fake struct {
	asked  []int // lines per request
	err    error
	calls  int
	mangle func(lines map[string]string)
}

func (f *fake) Text(_ context.Context, prompt string, _ int) (string, error) {
	f.calls++
	if f.err != nil {
		return "", f.err
	}
	var lines map[string]string
	if err := json.Unmarshal([]byte(prompt[strings.LastIndex(prompt, "Lines to translate: ")+20:]), &lines); err != nil {
		return "", err
	}
	f.asked = append(f.asked, len(lines))
	for k, v := range lines {
		lines[k] = "T " + v
	}
	if f.mangle != nil {
		f.mangle(lines)
	}
	b, _ := json.Marshal(lines)
	return "Here: " + string(b), nil
}

func newTranslator(t *testing.T, lines int, s ...Chat) *Translator {
	d, err := db.Open(filepath.Join(t.TempDir(), "me.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	var cues []Cue
	for i := range lines {
		cues = append(cues, Cue{int64(i), int64(i + 1), fmt.Sprint("line ", i)})
	}
	if _, err := d.Exec(`INSERT INTO subtitle_tasks(root,rel,track,lang,state,direct,at) VALUES('r','a','','en','waiting',1,0)`); err != nil {
		t.Fatal(err)
	}
	return &Translator{DB: d, Services: s, Read: func(context.Context, string, string, string, string) ([]Cue, string, error) {
		return cues, "1", nil
	}}
}

// run steps until there is nothing to do, and answers the task and its lines.
func run(t *testing.T, tr *Translator) (state, problem string, kept, empty int) {
	for range 20 {
		wait, err := tr.Step(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if wait > 0 {
			break
		}
	}
	if err := tr.DB.QueryRow(`SELECT state, problem, (SELECT COUNT(*) FROM subtitle_lines),
		(SELECT COUNT(*) FROM subtitle_lines WHERE text='') FROM subtitle_tasks`).Scan(&state, &problem, &kept, &empty); err != nil {
		t.Fatal(err)
	}
	return
}

func TestTranslateInBatchesAndOnlyOnce(t *testing.T) {
	f := &fake{}
	tr := newTranslator(t, 95, f)
	if state, _, kept, empty := run(t, tr); state != "done" || kept != 95 || empty != 0 || fmt.Sprint(f.asked) != "[40 40 15]" {
		t.Fatal(state, kept, empty, f.asked)
	}
	// Asked again, or the same text in another file: nothing is sent.
	tr.DB.Exec(`UPDATE subtitle_tasks SET state='waiting'`)
	if state, _, _, _ := run(t, tr); state != "done" || len(f.asked) != 3 {
		t.Fatal(state, f.asked)
	}
}

func TestTranslateStopsAtTheLimitAndGoesOn(t *testing.T) {
	f := &fake{}
	f.mangle = func(map[string]string) { f.err = services.ErrLimit } // one batch, then the limit
	gemini := &fake{err: services.ErrNoProxy}
	tr := newTranslator(t, 60, f, gemini)
	state, problem, kept, empty := run(t, tr)
	if state != "waiting" || kept != 40 || empty != 0 || !strings.Contains(problem, "limit") {
		t.Fatal(state, problem, kept, empty)
	}
	f.err, f.mangle = nil, nil
	tr.Resume() // as the next day
	if state, _, kept, _ := run(t, tr); state != "done" || kept != 60 {
		t.Fatal(state, kept)
	}
	if fmt.Sprint(f.asked) != "[40 20]" {
		t.Fatal("asked twice:", f.asked)
	}
}

func TestTranslateNothingSetUp(t *testing.T) {
	tr := newTranslator(t, 3, &fake{err: services.ErrNoKey}, &fake{err: services.ErrNoProxy})
	if state, problem, kept, _ := run(t, tr); state != "waiting" || kept != 0 || !strings.Contains(problem, "Settings") {
		t.Fatal(state, problem, kept)
	}
}

func TestTranslateWrongCountHalvesThenGivesUp(t *testing.T) {
	f := &fake{}
	f.mangle = func(m map[string]string) {
		if _, ok := m["7"]; ok { // a half with line 7 always loses it
			delete(m, "7")
		}
	}
	tr := newTranslator(t, 10, f)
	state, _, kept, empty := run(t, tr)
	if state != "done" || kept != 10 || empty != 5 || fmt.Sprint(f.asked) != "[10 5 5]" {
		t.Fatal(state, kept, empty, f.asked)
	}
}

func TestSecondServiceWhenTheFirstFails(t *testing.T) {
	second := &fake{}
	tr := newTranslator(t, 3, &fake{err: services.ErrLimit}, second)
	if state, _, kept, _ := run(t, tr); state != "done" || kept != 3 || len(second.asked) != 1 {
		t.Fatal(state, kept, second.asked)
	}
}

func TestAnOutageCostsOneRequest(t *testing.T) {
	f := &fake{err: errors.New("could not be reached")}
	tr := newTranslator(t, 3, f)
	if _, err := tr.DB.Exec(`INSERT INTO subtitle_tasks(root,rel,track,lang,state,direct,at) VALUES('r','b','','en','waiting',1,1)`); err != nil {
		t.Fatal(err)
	}
	state, _, kept, _ := run(t, tr)
	var waiting int
	tr.DB.QueryRow(`SELECT COUNT(*) FROM subtitle_tasks WHERE state='waiting'`).Scan(&waiting)
	if f.calls != 1 || waiting != 2 || state != "waiting" || kept != 0 {
		t.Fatal(f.calls, waiting, state, kept)
	}
}

// picky refuses, as a whole, a request holding a line it will not take.
type picky struct {
	fake
	bad func(prompt string) bool
}

func (p *picky) Text(ctx context.Context, prompt string, n int) (string, error) {
	// Anywhere in the request: the lines around count too.
	if p.bad(prompt) {
		p.calls++
		return "", services.ErrRefused
	}
	return p.fake.Text(ctx, prompt, n)
}

func TestARefusedLineIsFoundAndNothingRests(t *testing.T) {
	p := &picky{bad: func(s string) bool { return strings.Contains(s, `"line 7"`) }}
	tr := newTranslator(t, 40, p)
	state, _, kept, empty := run(t, tr)
	if state != "done" || kept != 40 || empty != 1 || !tr.paused.at.IsZero() || p.calls > 14 {
		t.Fatal(state, kept, empty, p.calls, tr.paused)
	}
}

func TestARefusedLineDoesNotBlankTheNextBatch(t *testing.T) {
	p := &picky{bad: func(s string) bool { return strings.Contains(s, `"line 39"`) }}
	tr := newTranslator(t, 50, p)
	if state, _, kept, empty := run(t, tr); state != "done" || kept != 50 || empty != 1 {
		t.Fatal(state, kept, empty, p.calls)
	}
}

func TestAServiceThatRefusesEverythingRests(t *testing.T) {
	p := &picky{bad: func(string) bool { return true }}
	tr := newTranslator(t, 40, p)
	state, _, kept, _ := run(t, tr)
	if state != "waiting" || kept != 0 || tr.paused.at.IsZero() || p.calls > 24 {
		t.Fatal(state, kept, p.calls)
	}
	tr.Wake() // a request does not end the rest
	if tr.paused.at.IsZero() {
		t.Fatal("rest ended")
	}
}

func TestLongLinesStayAndBatchesAreBounded(t *testing.T) {
	f := &fake{}
	tr := newTranslator(t, 0, f)
	cues := []Cue{{0, 1, strings.Repeat("長", 501)}}
	for i := range 20 {
		cues = append(cues, Cue{int64(i + 1), int64(i + 2), strings.Repeat("a", 500)})
	}
	tr.Read = func(context.Context, string, string, string, string) ([]Cue, string, error) { return cues, "1", nil }
	state, _, kept, empty := run(t, tr)
	if state != "done" || kept != 21 || empty != 1 || fmt.Sprint(f.asked) != "[12 8]" {
		t.Fatal(state, kept, empty, f.asked)
	}
	// Only a long line: done without asking anyone.
	cues = []Cue{{0, 1, strings.Repeat("b", 501)}}
	tr.DB.Exec(`UPDATE subtitle_tasks SET state='waiting'`)
	if state, _, _, _ := run(t, tr); state != "done" || len(f.asked) != 2 {
		t.Fatal(state, f.asked)
	}
}
