package volumes

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"sync"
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
	movies string
	ch     <-chan events.Event
	dbPath string
	sdb    *sql.DB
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
	return &env{sdb: sdb, m: m, fc: fc, drives: drives, movies: movies, ch: ch, dbPath: dbPath, roots: roots, bus: bus}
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
	mustCheck(t, e.m)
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
	mustCheck(t, e.m)
	os.RemoveAll(filepath.Join(e.drives, "Seagate"))
	mustCheck(t, e.m)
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

func TestCheck_PersistsAcrossRestart(t *testing.T) {
	e := setup(t)
	e.fc.notMounted[filepath.Join(e.drives, "WD_4TB")] = true
	mustCheck(t, e.m)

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
	mustCheck(t, e.m)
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

func mustCheck(t *testing.T, m *Monitor) {
	t.Helper()
	if err := m.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestCheck_ReturnCallsOnOnline(t *testing.T) {
	e := setup(t)
	var got []Volume
	e.m.OnOnline(func(v Volume) { got = append(got, v) })
	p := filepath.Join(e.drives, "WD_4TB")
	mustCheck(t, e.m) // online (new): callback fires for it
	got = nil
	drain(e.ch)

	e.fc.notMounted[p] = true
	mustCheck(t, e.m) // online -> offline
	if len(got) != 0 {
		t.Fatalf("callback on going offline: %+v", got)
	}
	if ev := drain(e.ch); len(ev) != 1 || ev[0].Online {
		t.Fatalf("offline events: %+v", ev)
	}
	delete(e.fc.notMounted, p)
	mustCheck(t, e.m) // offline -> online
	if len(got) != 1 || got[0].Name != "WD_4TB" || !got[0].Online {
		t.Fatalf("callbacks: %+v", got)
	}
	if ev := drain(e.ch); len(ev) != 1 {
		t.Fatalf("online events: %+v", ev)
	}
	mustCheck(t, e.m)
	if ev := drain(e.ch); len(ev) != 0 || len(got) != 1 {
		t.Errorf("unchanged check: events %+v callbacks %d", ev, len(got))
	}
}

func TestMarkOffline_EmptyIsSticky(t *testing.T) {
	e := setup(t)
	mustCheck(t, e.m)
	var got []Volume
	e.m.OnOnline(func(v Volume) { got = append(got, v) })
	drain(e.ch)
	e.m.MarkOffline("drives", "WD_4TB", "empty")
	drain(e.ch)

	mustCheck(t, e.m)
	if e.m.Online("drives", "WD_4TB") || len(got) != 0 || len(drain(e.ch)) != 0 {
		t.Fatal("empty volume must stay offline silently")
	}
	// A hidden entry does not count.
	os.WriteFile(filepath.Join(e.drives, "WD_4TB", ".DS_Store"), []byte("x"), 0o644)
	mustCheck(t, e.m)
	if e.m.Online("drives", "WD_4TB") {
		t.Fatal("hidden entry must not bring volume online")
	}
	os.WriteFile(filepath.Join(e.drives, "WD_4TB", "a.mkv"), []byte("x"), 0o644)
	mustCheck(t, e.m)
	if !e.m.Online("drives", "WD_4TB") || len(got) != 1 {
		t.Fatalf("online=%v callbacks=%d", e.m.Online("drives", "WD_4TB"), len(got))
	}
}

func TestMarkOffline_EmptyStickyAcrossRestart(t *testing.T) {
	e := setup(t)
	mustCheck(t, e.m)
	e.m.MarkOffline("drives", "WD_4TB", "empty")
	m2 := NewMonitor(e.sdb, e.roots, e.fc, e.bus, time.Now)
	mustCheck(t, m2)
	if m2.Online("drives", "WD_4TB") {
		t.Fatal("restarted monitor must keep empty volume offline")
	}
}

func TestMarkOffline_IOErrorStickyUntilChange(t *testing.T) {
	e := setup(t)
	dir := filepath.Join(e.drives, "WD_4TB")
	os.WriteFile(filepath.Join(dir, "a.mkv"), []byte("x"), 0o644)
	mustCheck(t, e.m)
	e.m.MarkOffline("drives", "WD_4TB", "io-error")
	mustCheck(t, e.m)
	if e.m.Online("drives", "WD_4TB") {
		t.Fatal("io-error must stay until folder changes")
	}
	os.WriteFile(filepath.Join(dir, "b.mkv"), []byte("x"), 0o644)
	mustCheck(t, e.m)
	if !e.m.Online("drives", "WD_4TB") {
		t.Fatal("changed folder should clear forced io-error")
	}
	// not-mounted observed by Check clears a forced io-error too.
	e.m.MarkOffline("drives", "WD_4TB", "io-error")
	e.fc.notMounted[dir] = true
	mustCheck(t, e.m)
	for _, v := range e.m.List() {
		if v.Name == "WD_4TB" && v.Reason != "not-mounted" {
			t.Fatalf("reason %q", v.Reason)
		}
	}
}

func TestCheck_NormalRootIgnoresMountCheck(t *testing.T) {
	e := setup(t)
	e.fc.notMounted[e.movies] = true
	mustCheck(t, e.m)
	if !e.m.Online("Movies", "") {
		t.Fatal("normal root must be online despite checker")
	}
}

func TestCheck_LastSeenOnlyAdvancesWhileOnline(t *testing.T) {
	e := setup(t)
	clock := time.Unix(1000, 0)
	m := NewMonitor(e.sdb, e.roots, e.fc, e.bus, func() time.Time { return clock })
	lastSeen := func() int64 {
		var n int64
		if err := e.sdb.QueryRow(`SELECT last_seen FROM volumes WHERE root='drives' AND name='WD_4TB'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	mustCheck(t, m)
	if got := lastSeen(); got != 1000 {
		t.Fatalf("last_seen=%d", got)
	}
	clock = time.Unix(2000, 0)
	e.fc.notMounted[filepath.Join(e.drives, "WD_4TB")] = true
	mustCheck(t, m)
	if got := lastSeen(); got != 1000 {
		t.Fatalf("offline advanced last_seen to %d", got)
	}
	clock = time.Unix(3000, 0)
	delete(e.fc.notMounted, filepath.Join(e.drives, "WD_4TB"))
	mustCheck(t, m)
	if got := lastSeen(); got != 3000 {
		t.Fatalf("last_seen=%d", got)
	}
}

func TestCheck_ConcurrentWithMarkOffline(t *testing.T) {
	e := setup(t)
	var mu sync.Mutex
	online := 0
	e.m.OnOnline(func(Volume) { mu.Lock(); online++; mu.Unlock() })
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				if err := e.m.Check(context.Background()); err != nil {
					t.Error(err)
				}
			}
		}()
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				e.m.MarkOffline("drives", "WD_4TB", "empty")
				e.m.Online("drives", "WD_4TB")
				e.m.List()
			}
		}()
	}
	wg.Wait()
	// Marked empty last-or-earlier and folder is empty: sticky keeps it offline.
	e.m.MarkOffline("drives", "WD_4TB", "empty")
	mustCheck(t, e.m)
	if e.m.Online("drives", "WD_4TB") {
		t.Fatal("WD_4TB should be offline")
	}
	// Every event delivered must agree with a legal state.
	for _, v := range drain(e.ch) {
		if !v.Online && v.Reason == "" {
			t.Errorf("offline event without reason: %+v", v)
		}
	}
	// DB matches memory.
	var on int
	var reason string
	if err := e.sdb.QueryRow(`SELECT online, reason FROM volumes WHERE root='drives' AND name='WD_4TB'`).Scan(&on, &reason); err != nil {
		t.Fatal(err)
	}
	if on != 0 || reason != "empty" {
		t.Errorf("db row online=%d reason=%q", on, reason)
	}
}
