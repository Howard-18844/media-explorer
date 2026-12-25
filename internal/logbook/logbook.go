// Package logbook keeps what was done in the app: one line of JSON for each
// action, one file for each day, the oldest removed after a while.
package logbook

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Entry is one action.
type Entry struct {
	At   int64  `json:"at"` // ms
	User string `json:"user,omitempty"`
	IP   string `json:"ip,omitempty"`
	// Do is what was asked: "PUT /api/favorite", or "play", "server".
	Do string `json:"do"`
	// On are the files, folders or names it was about; Count is how many there
	// were when not all are listed.
	On    []string       `json:"on,omitempty"`
	Count int            `json:"count,omitempty"`
	With  map[string]any `json:"with,omitempty"` // what it was set to
	// Failed is why it did not work.
	Failed string `json:"failed,omitempty"`
	ID     string `json:"id,omitempty"` // its place, when read: "2026-12-26:17"
}

const (
	day    = "2006-01-02"
	suffix = ".jsonl"
	// repeat is how long the same thing done again by the same user is the same action.
	repeat  = 10 * time.Minute
	maxLine = 1 << 20
	maxDay  = 20 << 20 // a day's file grows no larger: something is running wild
	// perMinute is how many entries that need nobody signed in are kept a minute.
	perMinute = 30
)

// Book writes and reads the log. A nil Book keeps nothing.
type Book struct {
	dir  string
	keep int // days
	now  func() time.Time

	mu    sync.Mutex
	f     *os.File
	name  string
	size  int64
	last  map[string]Entry // by user, to tell a repetition
	loose map[string]int   // entries this minute by what they are, see perMinute
	min   int64
}

// Open makes the folder; keep is for how many days (0: nothing is logged).
func Open(dir string, keep int) (*Book, error) {
	if keep <= 0 {
		return nil, nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return &Book{dir: dir, keep: keep, now: time.Now, last: map[string]Entry{}, loose: map[string]int{}}, nil
}

// Close ends the file being written.
func (b *Book) Close() {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.f != nil {
		b.f.Close()
		b.f = nil
		b.name = ""
	}
}

// repeats: doing it again changes nothing and is not worth a line. Whatever
// concerns accounts is always written.
func repeats(e Entry) bool {
	return e.Do == "server" || strings.HasPrefix(e.Do, "PUT ") && !strings.HasPrefix(e.Do, "PUT /api/users") && !strings.HasPrefix(e.Do, "PUT /api/me")
}

func same(a, b Entry) bool {
	a.At, b.At = 0, 0
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// Add writes an action down. The same one again within a while is left out.
func (b *Book) Add(e Entry) {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.now()
	e.At, e.ID = now.UnixMilli(), ""
	who := e.User
	if e.Do == "server" {
		who = "\x00"
	}
	if l, ok := b.last[who]; ok && repeats(e) && same(l, e) && now.Sub(time.UnixMilli(l.At)) < repeat {
		return
	}
	if m := now.Unix() / 60; m != b.min {
		b.min = m
		clear(b.loose)
	}
	if e.Do == "server" || e.Failed != "" && e.User == "" || e.Failed != "" && e.Do == "POST /api/login" {
		b.loose[e.Do]++
		switch n := b.loose[e.Do]; {
		case n > perMinute:
			return
		case n == perMinute:
			e = Entry{At: e.At, Do: e.Do, Failed: "too many at once, the others of this minute are left out"}
		}
	}
	line, err := json.Marshal(e)
	if err != nil || len(line) >= maxLine {
		return
	}
	if err := b.open(now); err != nil {
		// Not through slog.Default: that writes here.
		_, _ = io.WriteString(os.Stderr, "the log of actions can't be written: "+err.Error()+"\n")
		return
	}
	if b.size > maxDay {
		return
	}
	if b.size+int64(len(line)) > maxDay {
		line, _ = json.Marshal(Entry{At: e.At, Do: "server", Failed: "the log of this day is full, nothing more is written until tomorrow"})
		b.size = maxDay
	}
	n, err := b.f.Write(append(line, '\n'))
	b.size += int64(n)
	if err != nil {
		_, _ = io.WriteString(os.Stderr, "the log of actions can't be written: "+err.Error()+"\n")
		return
	}
	if len(b.last) > 1000 {
		clear(b.last)
	}
	b.last[who] = e
}

// open is called with mu held.
func (b *Book) open(now time.Time) error {
	name := now.Format(day)
	if b.f != nil && b.name == name {
		return nil
	}
	if b.f != nil {
		b.f.Close()
		b.f = nil
	}
	f, err := os.OpenFile(filepath.Join(b.dir, name+suffix), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	b.f, b.name, b.size = f, name, 0
	if st, err := f.Stat(); err == nil {
		b.size = st.Size()
	}
	oldest := now.AddDate(0, 0, -b.keep).Format(day)
	for _, d := range b.days() {
		if d < oldest {
			_ = os.Remove(filepath.Join(b.dir, d+suffix))
		}
	}
	return nil
}

// days are the days there is a file of, the latest first.
func (b *Book) days() []string {
	list, _ := os.ReadDir(b.dir)
	var out []string
	for _, e := range list {
		d, ok := strings.CutSuffix(e.Name(), suffix)
		if _, err := time.Parse(day, d); ok && err == nil {
			out = append(out, d)
		}
	}
	slices.Sort(out)
	slices.Reverse(out)
	return out
}

// Filter says which actions to read.
type Filter struct {
	User   string
	Do     []string // any of these; none: all
	Text   string   // in what it was about, lower case
	Or     []string // or any of these, when Text is not in it
	Failed bool
	Before string // the ID of the last one read
	Limit  int
}

func (f Filter) has(e Entry) bool {
	if f.User != "" && e.User != f.User || f.Failed && e.Failed == "" || len(f.Do) > 0 && !slices.Contains(f.Do, e.Do) {
		return false
	}
	if f.Text == "" || slices.Contains(f.Or, e.Do) {
		return true
	}
	for _, s := range append([]string{e.User, e.Failed, e.IP}, e.On...) {
		if strings.Contains(strings.ToLower(s), f.Text) {
			return true
		}
	}
	for _, v := range e.With {
		if s, ok := v.(string); ok && strings.Contains(strings.ToLower(s), f.Text) {
			return true
		}
	}
	return false
}

// Read answers the latest actions first; more tells that there are others.
func (b *Book) Read(ctx context.Context, f Filter) (out []Entry, more bool, err error) {
	out = []Entry{}
	if b == nil {
		return out, false, nil
	}
	from, at, _ := strings.Cut(f.Before, ":")
	line, _ := strconv.Atoi(at)
	for _, d := range b.days() {
		if from != "" && d > from {
			continue
		}
		var found []Entry
		n := 0
		err := b.each(ctx, d, func(raw []byte) {
			n++
			var e Entry
			if d == from && n >= line || json.Unmarshal(raw, &e) != nil || !f.has(e) {
				return
			}
			e.ID = d + ":" + strconv.Itoa(n)
			// Only the last ones of the day are wanted.
			if found = append(found, e); len(found) > 4*(f.Limit+1) {
				found = slices.Clone(found[len(found)-f.Limit-1:])
			}
		})
		if err != nil {
			return nil, false, err
		}
		for i := len(found) - 1; i >= 0; i-- {
			if len(out) == f.Limit {
				return out, true, nil
			}
			out = append(out, found[i])
		}
	}
	return out, false, nil
}

func (b *Book) each(ctx context.Context, d string, fn func(raw []byte)) error {
	f, err := os.Open(filepath.Join(b.dir, d+suffix))
	if errors.Is(err, os.ErrNotExist) {
		return nil // too old meanwhile
	}
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), maxLine+1)
	for sc.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}
		fn(sc.Bytes())
	}
	return sc.Err()
}

// Copy writes all of it, the oldest first.
func (b *Book) Copy(ctx context.Context, w io.Writer) error {
	if b == nil {
		return nil
	}
	days := b.days()
	slices.Reverse(days)
	for _, d := range days {
		var werr error
		if err := b.each(ctx, d, func(raw []byte) {
			if werr == nil {
				_, werr = w.Write(append(slices.Clone(raw), '\n'))
			}
		}); err != nil {
			return err
		}
		if werr != nil {
			return werr
		}
	}
	return nil
}

// Users are the names in the log.
func (b *Book) Users(ctx context.Context) ([]string, error) {
	seen := map[string]bool{}
	out := []string{}
	if b == nil {
		return out, nil
	}
	for _, d := range b.days() {
		if err := b.each(ctx, d, func(raw []byte) {
			var e struct {
				User string `json:"user"`
			}
			if json.Unmarshal(raw, &e) == nil && e.User != "" && !seen[e.User] {
				seen[e.User] = true
				out = append(out, e.User)
			}
		}); err != nil {
			return nil, err
		}
	}
	slices.Sort(out)
	return out, nil
}

// Handler passes the server's own messages on to next, and writes warnings and
// errors down as well.
func (b *Book) Handler(next slog.Handler) slog.Handler {
	if b == nil {
		return next
	}
	return tee{next, b, nil}
}

type tee struct {
	slog.Handler
	b     *Book
	attrs []slog.Attr
}

func (t tee) Handle(ctx context.Context, r slog.Record) error {
	if r.Level >= slog.LevelWarn {
		text := r.Message
		add := func(a slog.Attr) bool {
			text += " · " + a.Key + ": " + a.Value.String()
			return len(text) < 1000
		}
		for _, a := range t.attrs {
			add(a)
		}
		r.Attrs(add)
		if len(text) > 1000 {
			text = strings.ToValidUTF8(text[:1000], "") + "…"
		}
		t.b.Add(Entry{Do: "server", Failed: text})
	}
	return t.Handler.Handle(ctx, r)
}

func (t tee) WithAttrs(as []slog.Attr) slog.Handler {
	return tee{t.Handler.WithAttrs(as), t.b, append(slices.Clone(t.attrs), as...)}
}

func (t tee) WithGroup(name string) slog.Handler { return tee{t.Handler.WithGroup(name), t.b, t.attrs} }
