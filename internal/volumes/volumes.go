// Package volumes tracks whether the drives (volumes) under removable media
// roots are present, persists that state and announces changes.
package volumes

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"log/slog"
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

// sig is a cheap fingerprint of a volume's top folder.
type sig struct {
	valid bool
	count int
	mtime time.Time
}

// entry is the monitor's record of one volume. forced marks a
// scanner-forced offline state (MarkOffline) that Check keeps sticky.
type entry struct {
	v      Volume
	forced bool
	sig    sig // top-folder fingerprint when io-error was forced
	gen    uint64
}

// Monitor keeps the online state of every volume.
type Monitor struct {
	db      *sql.DB
	roots   pathsafe.Roots
	checker Checker
	bus     *events.Bus
	now     func() time.Time

	checkMu sync.Mutex // serialises Check
	pubMu   sync.Mutex // orders DB writes and event publishes with state changes

	mu       sync.Mutex // guards state and onOnline; never held across I/O
	state    map[key]*entry
	onOnline []func(Volume)
}

// NewMonitor loads the persisted volume rows; no filesystem access happens
// until Check.
func NewMonitor(db *sql.DB, roots pathsafe.Roots, c Checker, bus *events.Bus, now func() time.Time) *Monitor {
	m := &Monitor{db: db, roots: roots, checker: c, bus: bus, now: now, state: map[key]*entry{}}
	rows, err := db.Query(`SELECT root, name, online, reason FROM volumes`)
	if err != nil {
		slog.Warn("volumes: load state", "err", err)
		return m
	}
	defer rows.Close()
	for rows.Next() {
		var v Volume
		var online int
		if err := rows.Scan(&v.Root, &v.Name, &online, &v.Reason); err != nil {
			slog.Warn("volumes: scan state row", "err", err)
			continue
		}
		v.Online = online != 0
		v.Rel = v.Name
		m.state[key{v.Root, v.Name}] = &entry{v: v, forced: !v.Online && v.Reason == "empty"}
	}
	if err := rows.Err(); err != nil {
		slog.Warn("volumes: load state", "err", err)
	}
	return m
}

// OnOnline registers f, called when a volume goes offline->online (or is new
// and online). Callbacks run synchronously in the goroutine that called
// Check, after the state lock is released; they must not block (start a
// goroutine for slow work such as a rescan).
func (m *Monitor) OnOnline(f func(v Volume)) {
	m.mu.Lock()
	m.onOnline = append(m.onOnline, f)
	m.mu.Unlock()
}

func (m *Monitor) rootByName(name string) (config.Root, bool) {
	for _, r := range m.roots.List() {
		if r.Name == name {
			return r, true
		}
	}
	return config.Root{}, false
}

func volPath(root config.Root, name string) string {
	if name == "" {
		return root.Path
	}
	return filepath.Join(root.Path, name)
}

// fingerprint reads the top folder: visible (non-hidden) entry count and mtime.
func fingerprint(p string) (sig, error) {
	fi, err := os.Stat(p)
	if err != nil {
		return sig{}, err
	}
	ents, err := os.ReadDir(p)
	if err != nil {
		return sig{}, err
	}
	n := 0
	for _, e := range ents {
		if !strings.HasPrefix(e.Name(), ".") {
			n++
		}
	}
	return sig{valid: true, count: n, mtime: fi.ModTime()}, nil
}

// evaluate inspects one volume on disk. prev (may be nil) supplies the
// scanner-forced state that stays sticky (R4). The mount check applies only
// to removable-root volumes (R5).
func (m *Monitor) evaluate(root config.Root, name string, prev *entry) entry {
	e := entry{v: Volume{Root: root.Name, Name: name, Rel: name}}
	fail := func(reason string) entry { e.v.Reason = reason; return e }
	p := volPath(root, name)
	if _, err := os.Stat(p); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fail("missing")
		}
		return fail("io-error")
	}
	if root.Removable {
		if ok, err := m.checker.IsMount(p); err != nil {
			return fail("io-error")
		} else if !ok {
			return fail("not-mounted")
		}
	}
	cur, err := fingerprint(p)
	if err != nil {
		return fail("io-error")
	}
	if prev != nil && prev.forced && !prev.v.Online {
		switch prev.v.Reason {
		case "empty":
			if cur.count == 0 {
				e.forced, e.v.Reason = true, "empty"
				return e
			}
		case "io-error":
			if prev.sig.valid && prev.sig.count == cur.count && prev.sig.mtime.Equal(cur.mtime) {
				e.forced, e.sig, e.v.Reason = true, prev.sig, "io-error"
				return e
			}
		}
	}
	e.v.Online = true
	e.v.Free, e.v.Total = usage(p)
	return e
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

type snap struct {
	prev entry // copy
	had  bool
}

// Check re-evaluates every volume, persists changes and publishes events.
// Calls are serialised.
func (m *Monitor) Check(ctx context.Context) error {
	m.checkMu.Lock()
	defer m.checkMu.Unlock()

	type target struct {
		root config.Root
		name string
	}
	var targets []target
	for _, root := range m.roots.List() {
		if !root.Removable {
			targets = append(targets, target{root, ""})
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
			if !seen[n] {
				seen[n] = true
				targets = append(targets, target{root, n})
			}
		}
	}

	snaps := make([]snap, len(targets))
	m.mu.Lock()
	for i, t := range targets {
		if e, ok := m.state[key{t.root.Name, t.name}]; ok {
			snaps[i] = snap{prev: *e, had: true}
		}
	}
	m.mu.Unlock()

	results := make([]entry, len(targets))
	for i, t := range targets {
		if err := ctx.Err(); err != nil {
			return err
		}
		var prev *entry
		if snaps[i].had {
			prev = &snaps[i].prev
		}
		results[i] = m.evaluate(t.root, t.name, prev)
	}

	m.pubMu.Lock()
	var write, changed, came []Volume
	m.mu.Lock()
	for i, t := range targets {
		k := key{t.root.Name, t.name}
		cur, exists := m.state[k]
		if exists != snaps[i].had || (exists && cur.gen != snaps[i].prev.gen) {
			continue // MarkOffline intervened since the snapshot
		}
		r := results[i]
		same := exists && cur.v.Online == r.v.Online && cur.v.Reason == r.v.Reason
		r.gen = snaps[i].prev.gen
		m.state[k] = &r
		if same {
			if r.v.Online {
				write = append(write, r.v) // keep last_seen fresh
			}
			continue
		}
		write = append(write, r.v)
		changed = append(changed, r.v)
		if r.v.Online {
			came = append(came, r.v)
		}
	}
	cbs := append([]func(Volume){}, m.onOnline...)
	m.mu.Unlock()

	var firstErr error
	for _, v := range write {
		if err := m.persist(v); err != nil {
			slog.Warn("volumes: persist", "root", v.Root, "name", v.Name, "err", err)
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	for _, v := range changed {
		m.bus.Publish(events.Event{Type: "volume", Data: v})
	}
	m.pubMu.Unlock()

	for _, v := range came {
		for _, f := range cbs {
			f(v)
		}
	}
	return firstErr
}

// persist upserts the row; last_seen only advances while online.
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
	check := func() {
		if err := m.Check(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("volumes: check", "err", err)
		}
	}
	check()
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			check()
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
		for k, e := range m.state {
			if k.root == root.Name {
				out = append(out, e.v)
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
	e, ok := m.state[key{root, name}]
	return !ok || e.v.Online
}

// MarkOffline forces a volume offline with reason (the scanner's guard) and
// publishes an event if that changes its state. The forced state is sticky:
// Check keeps an "empty" volume offline until its top folder has a visible
// entry, and an "io-error" one until Check sees it missing/not-mounted or
// its visible-entry count or mtime changes.
func (m *Monitor) MarkOffline(root, name, reason string) {
	var s sig
	if reason == "io-error" {
		if r, ok := m.rootByName(root); ok {
			s, _ = fingerprint(volPath(r, name))
		}
	}
	m.pubMu.Lock()
	defer m.pubMu.Unlock()
	m.mu.Lock()
	k := key{root, name}
	old, existed := m.state[k]
	var gen uint64
	var was Volume
	if existed {
		gen, was = old.gen, old.v
	}
	v := Volume{Root: root, Name: name, Rel: name, Reason: reason}
	m.state[k] = &entry{v: v, forced: true, sig: s, gen: gen + 1}
	m.mu.Unlock()
	if existed && !was.Online && was.Reason == reason {
		return // already in this state: nothing to write or announce
	}
	if err := m.persist(v); err != nil {
		slog.Warn("volumes: persist", "root", root, "name", name, "err", err)
	}
	m.bus.Publish(events.Event{Type: "volume", Data: v})
}

// TrashDir is the folder at the top of each drive that deleted files go to.
// Any spelling of its case counts: on many drives they are the same folder.
const TrashDir = "Delete"

// InTrash reports whether rel is a drive's Delete folder or something in it.
// It is never indexed, so listings, search and libraries don't know it.
func InTrash(root config.Root, rel string) bool {
	if root.Removable {
		_, rest, ok := strings.Cut(rel, "/")
		if !ok {
			return false
		}
		rel = rest
	}
	first, _, _ := strings.Cut(rel, "/")
	return strings.EqualFold(first, TrashDir)
}
