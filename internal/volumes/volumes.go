// Package volumes tracks whether the drives (volumes) under removable media
// roots are present, persists that state and announces changes.
package volumes

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/events"
	"github.com/davidho/media-explorer/internal/media"
	"github.com/davidho/media-explorer/internal/pathsafe"
)

// Volume is one drive (or a normal root, whose Name and Rel are "").
type Volume struct {
	Root   string `json:"root"`
	Name   string `json:"name"` // "" for a normal root; label for a removable root's child
	Rel    string `json:"rel"`  // "" or the label: the volume's top dir inside the root
	Online bool   `json:"online"`
	Reason string `json:"reason,omitempty"` // "missing" | "not-mounted" | "io-error" | "empty"
	Free   uint64 `json:"free,omitempty"`   // bytes; 0 when unknown
	Total  uint64 `json:"total,omitempty"`  // bytes; 0 when unknown
}

// VolumeOf maps a root-relative path to its volume name ("" for normal
// roots, the first segment otherwise).
func VolumeOf(root config.Root, rel string) string {
	if !root.Removable {
		return ""
	}
	rel = strings.TrimLeft(filepath.ToSlash(rel), "/")
	name, _, _ := strings.Cut(rel, "/")
	return name
}

// Checker decides whether a path is a mount point.
type Checker interface {
	IsMount(path string) (bool, error)
}

type mountChecker struct{}

func (mountChecker) IsMount(p string) (bool, error) { return isMount(p) }

type existsChecker struct{}

func (existsChecker) IsMount(string) (bool, error) { return true, nil }

// NewChecker returns the checker for ME_VOLUME_CHECK: "mount" compares
// st_dev with the parent's (Linux); "exists" accepts any existing folder.
func NewChecker(mode string) Checker {
	if mode == "exists" {
		return existsChecker{}
	}
	return mountChecker{}
}

type key struct{ root, name string }

// Monitor keeps the online state of every volume.
type Monitor struct {
	db      *sql.DB
	roots   pathsafe.Roots
	checker Checker
	bus     *events.Bus
	now     func() time.Time

	mu       sync.Mutex
	state    map[key]Volume
	onOnline []func(Volume)
}

// NewMonitor loads the persisted volume rows; no filesystem access happens
// until Check.
func NewMonitor(db *sql.DB, roots pathsafe.Roots, c Checker, bus *events.Bus, now func() time.Time) *Monitor {
	m := &Monitor{db: db, roots: roots, checker: c, bus: bus, now: now, state: map[key]Volume{}}
	rows, err := db.Query(`SELECT root, name, online, reason FROM volumes`)
	if err != nil {
		return m
	}
	defer rows.Close()
	for rows.Next() {
		var v Volume
		var online int
		if rows.Scan(&v.Root, &v.Name, &online, &v.Reason) != nil {
			continue
		}
		v.Online = online != 0
		v.Rel = v.Name
		m.state[key{v.Root, v.Name}] = v
	}
	return m
}

// OnOnline registers f, called when a volume goes offline->online (or is new and online).
func (m *Monitor) OnOnline(f func(v Volume)) {
	m.mu.Lock()
	m.onOnline = append(m.onOnline, f)
	m.mu.Unlock()
}

// evaluate inspects one volume on disk.
func (m *Monitor) evaluate(root config.Root, name string) Volume {
	v := Volume{Root: root.Name, Name: name, Rel: name}
	p := root.Path
	if name != "" {
		p = filepath.Join(root.Path, name)
	}
	if _, err := os.Stat(p); err != nil {
		v.Reason = "missing"
		return v
	}
	if ok, err := m.checker.IsMount(p); err != nil || !ok {
		v.Reason = "not-mounted"
		return v
	}
	if _, err := os.ReadDir(p); err != nil {
		v.Reason = "io-error"
		return v
	}
	v.Online = true
	v.Free, v.Total = usage(p)
	return v
}

// labels lists the first-level, non-hidden folders of a removable root.
func labels(root config.Root) []string {
	ents, err := os.ReadDir(root.Path)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if e.IsDir() {
			out = append(out, e.Name())
		} else if fi, err := os.Stat(filepath.Join(root.Path, e.Name())); err == nil && fi.IsDir() {
			out = append(out, e.Name()) // symlinked folder
		}
	}
	return out
}

// Check re-evaluates every volume, persists changes and publishes events.
func (m *Monitor) Check(ctx context.Context) error {
	var results []Volume
	for _, root := range m.roots.List() {
		if !root.Removable {
			results = append(results, m.evaluate(root, ""))
			continue
		}
		names := labels(root)
		m.mu.Lock()
		for k := range m.state {
			if k.root == root.Name && k.name != "" {
				names = append(names, k.name)
			}
		}
		m.mu.Unlock()
		seen := map[string]bool{}
		for _, n := range names {
			if seen[n] {
				continue
			}
			seen[n] = true
			if err := ctx.Err(); err != nil {
				return err
			}
			results = append(results, m.evaluate(root, n))
		}
	}

	var changed, came []Volume
	var firstErr error
	note := func(err error) {
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	m.mu.Lock()
	for _, v := range results {
		k := key{v.Root, v.Name}
		old, existed := m.state[k]
		m.state[k] = v
		if existed && old.Online == v.Online && old.Reason == v.Reason {
			if v.Online {
				note(m.persist(v)) // keep last_seen fresh
			}
			continue
		}
		note(m.persist(v))
		changed = append(changed, v)
		if v.Online {
			came = append(came, v)
		}
	}
	cbs := append([]func(Volume){}, m.onOnline...)
	m.mu.Unlock()

	for _, v := range changed {
		m.bus.Publish(events.Event{Type: "volume", Data: v})
	}
	for _, v := range came {
		for _, f := range cbs {
			f(v)
		}
	}
	return firstErr
}

// persist upserts the row; last_seen only advances while online. Caller holds mu.
func (m *Monitor) persist(v Volume) error {
	online, seen := 0, int64(0)
	if v.Online {
		online, seen = 1, m.now().Unix()
	}
	_, err := m.db.Exec(`INSERT INTO volumes(root, name, online, reason, last_seen) VALUES(?,?,?,?,?)
ON CONFLICT(root, name) DO UPDATE SET online=excluded.online, reason=excluded.reason,
last_seen=CASE WHEN excluded.online=1 THEN excluded.last_seen ELSE volumes.last_seen END`,
		v.Root, v.Name, online, v.Reason, seen)
	return err
}

// Run checks every interval until ctx is cancelled (one check immediately).
func (m *Monitor) Run(ctx context.Context, every time.Duration) {
	_ = m.Check(ctx)
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			_ = m.Check(ctx)
		}
	}
}

// List returns all known volumes: root order, then label in natural order.
func (m *Monitor) List() []Volume {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Volume
	for _, root := range m.roots.List() {
		start := len(out)
		for k, v := range m.state {
			if k.root == root.Name {
				out = append(out, v)
			}
		}
		part := out[start:]
		sort.Slice(part, func(i, j int) bool { return media.NaturalLess(part[i].Name, part[j].Name) })
	}
	return out
}

// Online reports whether the volume is online; an unknown volume counts as online.
func (m *Monitor) Online(root, name string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.state[key{root, name}]
	return !ok || v.Online
}

// MarkOffline forces a volume offline with reason (the scanner's guard) and
// publishes an event if that changes its state.
func (m *Monitor) MarkOffline(root, name, reason string) {
	m.mu.Lock()
	k := key{root, name}
	if old, ok := m.state[k]; ok && !old.Online && old.Reason == reason {
		m.mu.Unlock()
		return
	}
	v := Volume{Root: root, Name: name, Rel: name, Reason: reason}
	m.state[k] = v
	_ = m.persist(v)
	m.mu.Unlock()
	m.bus.Publish(events.Event{Type: "volume", Data: v})
}
