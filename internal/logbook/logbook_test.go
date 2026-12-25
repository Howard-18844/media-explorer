package logbook

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestBook(t *testing.T) {
	ctx := context.Background()
	b, err := Open(filepath.Join(t.TempDir(), "log"), 3)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.Local)
	b.now = func() time.Time { return now }
	ons := func(f Filter) string {
		t.Helper()
		if f.Limit == 0 {
			f.Limit = 100
		}
		list, more, err := b.Read(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		s := ""
		for _, e := range list {
			s += strings.Join(e.On, "+") + " "
		}
		if more {
			s += "more:" + list[len(list)-1].ID
		}
		return s
	}
	b.Add(Entry{User: "a", Do: "PUT /api/tags", On: []string{"m/One.mp3"}})
	b.Add(Entry{User: "a", Do: "PUT /api/tags", On: []string{"m/One.mp3"}}) // the same again
	b.Add(Entry{User: "b", Do: "play", On: []string{"m/One.mp3"}, Failed: "gone"})
	now = now.Add(24 * time.Hour)
	b.Add(Entry{User: "a", Do: "PUT /api/tags", On: []string{"m/Two"}, With: map[string]any{"name": "Rain"}})
	b.Add(Entry{User: "a", Do: "play", On: []string{"m/Three"}})
	if got := ons(Filter{}); got != "m/Three m/Two m/One.mp3 m/One.mp3 " {
		t.Fatalf("%q", got)
	}
	if got := ons(Filter{Limit: 1}); got != "m/Three more:2026-01-02:2" {
		t.Fatalf("%q", got)
	}
	if got := ons(Filter{Limit: 2, Before: "2026-01-02:2"}); got != "m/Two m/One.mp3 more:2026-01-01:2" {
		t.Fatalf("%q", got)
	}
	for want, f := range map[string]Filter{"m/Two ": {Text: "rain"}, "m/One.mp3 ": {Failed: true}, "m/Two m/One.mp3 ": {Text: "zz", Or: []string{"PUT /api/tags"}}, "m/Three ": {User: "a", Do: []string{"play"}}} {
		if got := ons(f); got != want {
			t.Errorf("%+v: %q", f, got)
		}
	}
	if u, _ := b.Users(ctx); strings.Join(u, ",") != "a,b" {
		t.Errorf("users %q", u)
	}
	// Warnings of the server go in; the rest does not. Old days go.
	now = now.Add(5 * 24 * time.Hour)
	l := slog.New(b.Handler(slog.NewTextHandler(io.Discard, nil))).With("part", "x")
	l.Info("fine")
	l.Warn("oh", "err", "bad")
	list, _, _ := b.Read(ctx, Filter{Limit: 9})
	if len(list) != 1 || list[0].Failed != "oh · part: x · err: bad" {
		t.Fatalf("%+v", list)
	}
	if files, _ := os.ReadDir(b.dir); len(files) != 1 {
		t.Fatalf("%d files", len(files))
	}
	var none *Book
	none.Add(Entry{})
	none.Close()
}

func TestBook_SignIns(t *testing.T) {
	b, _ := Open(t.TempDir(), 1)
	defer b.Close()
	b.now = func() time.Time { return time.Date(2026, 1, 1, 12, 0, 0, 0, time.Local) }
	count := func() int {
		l, _, _ := b.Read(context.Background(), Filter{Limit: 5000})
		return len(l)
	}
	// Each sign-in counts, wherever it is from.
	b.Add(Entry{User: "a", IP: "1", Do: "POST /api/login"})
	b.Add(Entry{User: "a", IP: "2", Do: "POST /api/login"})
	b.Add(Entry{User: "a", IP: "2", Do: "POST /api/login"})
	if n := count(); n != 3 {
		t.Fatal(n)
	}
	// Who tries passwords by the thousand does not fill the log, nor keep others out of it.
	for range 1000 {
		b.Add(Entry{User: "a", IP: "3", Do: "POST /api/login", Failed: "no"})
	}
	b.Add(Entry{User: "a", IP: "1", Do: "POST /api/login"})
	if n := count(); n != 3+perMinute+1 {
		t.Fatal(n)
	}
	// A full day says so, once.
	b.size = maxDay - 10
	b.Add(Entry{User: "a", Do: "play"})
	b.Add(Entry{User: "a", Do: "play"})
	if l, _, _ := b.Read(context.Background(), Filter{Limit: 5000}); len(l) != 3+perMinute+2 || !strings.Contains(l[0].Failed, "full") {
		t.Fatalf("%d %+v", len(l), l[0])
	}
}

func TestBook_AtOnce(t *testing.T) {
	b, _ := Open(t.TempDir(), 1)
	defer b.Close()
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			b.Add(Entry{User: string(rune('a' + i)), Do: "play"})
			b.Read(context.Background(), Filter{Limit: 5})
		})
	}
	wg.Wait()
	if l, _, _ := b.Read(context.Background(), Filter{Limit: 100}); len(l) != 20 {
		t.Fatal(len(l))
	}
}
