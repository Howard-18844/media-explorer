package volumes

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/db"
	"github.com/davidho/media-explorer/internal/events"
	"github.com/davidho/media-explorer/internal/pathsafe"
)

type fakeChecker struct{ notMounted map[string]bool }

func (f *fakeChecker) IsMount(p string) (bool, error) { return !f.notMounted[p], nil }

type env struct {
	m      *Monitor
	fc     *fakeChecker
	drives string
	ch     <-chan events.Event
	dbPath string
	roots  pathsafe.Roots
	bus    *events.Bus
}

func setup(t *testing.T) *env {
	t.Helper()
	tmp := t.TempDir()
	drives, movies := filepath.Join(tmp, "drives"), filepath.Join(tmp, "movies")
	for _, d := range []string{"WD_4TB", "Seagate", ".hidden"} {
		if err := os.MkdirAll(filepath.Join(drives, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(movies, 0o755); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(tmp, "me.db")
	sdb, err := db.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sdb.Close() })
	roots := pathsafe.New([]config.Root{
		{Name: "Movies", Path: movies},
		{Name: "drives", Path: drives, Removable: true},
	})
	bus := events.NewBus()
	ch, unsub := bus.Subscribe()
	t.Cleanup(unsub)
	fc := &fakeChecker{notMounted: map[string]bool{}}
	m := NewMonitor(sdb, roots, fc, bus, time.Now)
	return &env{m: m, fc: fc, drives: drives, ch: ch, dbPath: dbPath, roots: roots, bus: bus}
}

func drain(ch <-chan events.Event) []Volume {
	var out []Volume
	for {
		select {
		case e := <-ch:
			out = append(out, e.Data.(Volume))
		default:
			return out
		}
	}
}

func TestVolumeOf(t *testing.T) {
	normal := config.Root{Name: "Movies"}
	rem := config.Root{Name: "drives", Removable: true}
	if got := VolumeOf(normal, "Movies/A"); got != "" {
		t.Errorf("normal: %q", got)
	}
	if got := VolumeOf(rem, "WD_4TB/Films/A"); got != "WD_4TB" {
		t.Errorf("removable: %q", got)
	}
	if got := VolumeOf(rem, ""); got != "" {
		t.Errorf("empty: %q", got)
	}
}

func TestCheck_DiscoversLabels(t *testing.T) {
	e := setup(t)
	if err := e.m.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	l := e.m.List()
	if len(l) != 3 {
		t.Fatalf("got %+v", l)
	}
	want := []struct{ root, name string }{{"Movies", ""}, {"drives", "Seagate"}, {"drives", "WD_4TB"}}
	for i, w := range want {
		if l[i].Root != w.root || l[i].Name != w.name || !l[i].Online {
			t.Errorf("list[%d]=%+v want %v online", i, l[i], w)
		}
	}
}

func TestCheck_NotMountedIsOffline(t *testing.T) {
	e := setup(t)
	e.fc.notMounted[filepath.Join(e.drives, "WD_4TB")] = true
	e.m.Check(context.Background())
	var wd *Volume
	for _, v := range e.m.List() {
		if v.Name == "WD_4TB" {
			v := v
			wd = &v
		}
	}
	if wd == nil || wd.Online || wd.Reason != "not-mounted" {
		t.Fatalf("got %+v", wd)
	}
	if e.m.Online("drives", "WD_4TB") {
		t.Error("Online should be false")
	}
	n := 0
	for _, v := range drain(e.ch) {
		if v.Name == "WD_4TB" {
			n++
			if v.Reason != "not-mounted" {
				t.Errorf("event %+v", v)
			}
		}
	}
	if n != 1 {
		t.Errorf("want 1 WD_4TB event, got %d", n)
	}
}

func TestCheck_RemovedLabelStaysListed(t *testing.T) {
	e := setup(t)
	e.m.Check(context.Background())
	os.RemoveAll(filepath.Join(e.drives, "Seagate"))
	e.m.Check(context.Background())
	for _, v := range e.m.List() {
		if v.Name == "Seagate" {
			if v.Online || v.Reason != "missing" {
				t.Fatalf("got %+v", v)
			}
			return
		}
	}
	t.Fatal("Seagate not listed")
}

func TestCheck_ReturnCallsOnOnline(t *testing.T) {
	e := setup(t)
	var got []Volume
	e.m.OnOnline(func(v Volume) { got = append(got, v) })
	p := filepath.Join(e.drives, "WD_4TB")
	e.fc.notMounted[p] = true
	e.m.Check(context.Background())
	got = nil
	drain(e.ch)

	delete(e.fc.notMounted, p)
	e.m.Check(context.Background())
	if len(got) != 1 || got[0].Name != "WD_4TB" || !got[0].Online {
		t.Fatalf("callbacks: %+v", got)
	}
	if ev := drain(e.ch); len(ev) != 1 {
		t.Fatalf("events: %+v", ev)
	}
	e.m.Check(context.Background())
	if ev := drain(e.ch); len(ev) != 0 {
		t.Errorf("unchanged check published %+v", ev)
	}
	if len(got) != 1 {
		t.Errorf("callback re-fired: %+v", got)
	}
}

func TestCheck_PersistsAcrossRestart(t *testing.T) {
	e := setup(t)
	e.fc.notMounted[filepath.Join(e.drives, "WD_4TB")] = true
	e.m.Check(context.Background())

	sdb, err := db.Open(e.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer sdb.Close()
	m2 := NewMonitor(sdb, e.roots, e.fc, e.bus, time.Now)
	if m2.Online("drives", "WD_4TB") {
		t.Error("restarted monitor should know WD_4TB is offline")
	}
	found := false
	for _, v := range m2.List() {
		if v.Name == "WD_4TB" && !v.Online && v.Reason == "not-mounted" {
			found = true
		}
	}
	if !found {
		t.Fatalf("list: %+v", m2.List())
	}
}

func TestMarkOffline_Publishes(t *testing.T) {
	e := setup(t)
	e.m.Check(context.Background())
	drain(e.ch)
	e.m.MarkOffline("drives", "WD_4TB", "empty")
	if e.m.Online("drives", "WD_4TB") {
		t.Error("should be offline")
	}
	ev := drain(e.ch)
	if len(ev) != 1 || ev[0].Reason != "empty" {
		t.Fatalf("events: %+v", ev)
	}
}

func TestOnline_UnknownIsTrue(t *testing.T) {
	e := setup(t)
	if !e.m.Online("nope", "x") {
		t.Error("unknown volume should be online")
	}
}
