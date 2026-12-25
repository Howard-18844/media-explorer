package index

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/idle"
	"github.com/davidho/media-explorer/internal/power"
	"github.com/davidho/media-explorer/internal/volumes"
	"github.com/fsnotify/fsnotify"
)

const (
	defaultDebounce   = 2 * time.Second
	defaultStableWait = 2 * time.Second
	defaultRescan     = time.Hour
)

// Watcher keeps the index current using filesystem notifications, with a
// periodic full rescan as a safety net (and the only mechanism when watching
// is limited).
type Watcher struct {
	S              *Scanner
	Debounce       time.Duration  // quiet period per directory before it is rescanned
	StableWait     time.Duration  // gap between the two size checks of a changed file
	RescanInterval time.Duration  // interval of the full rescan
	Warn           func(string)   // called once when watching becomes limited
	Idle           *idle.Gate     // full scans wait until nobody uses the app; nil: they never wait
	Power          *power.Monitor // full scans leave resting drives alone; nil: none rests

	// Test hooks; nil means the default.
	add     func(path string) error
	scanDir func(ctx context.Context, root config.Root, rel string, recursive bool) error
	scanAll func(ctx context.Context) error
	onReady func() // called once the startup walk is done

	skipped atomic.Bool // a rescan left a resting drive out

	treeMu sync.Mutex         // serialises addTree walks; guards addFn
	addFn  func(string) error // resolved in Run; nil while Run is not active
	fsw    *fsnotify.Watcher  // guarded by treeMu; nil while Run is not active

	scanMu   sync.Mutex // serialises every scan (event-driven and periodic)
	inflight map[dirKey]bool
	mu       sync.Mutex
	pending  map[dirKey]*pendEntry
	closed   bool
	wg       sync.WaitGroup
	degraded string
	rescanCh chan struct{}
	ctx      context.Context
}

type dirKey struct{ root, rel string }

type pendEntry struct {
	recursive bool
	files     map[string]struct{} // names changed in this dir
	timer     *time.Timer
}

// NewWatcher builds a Watcher; zero durations select the defaults.
func NewWatcher(s *Scanner, debounce, stableWait, rescan time.Duration, warn func(string)) *Watcher {
	w := &Watcher{S: s, Debounce: debounce, StableWait: stableWait, RescanInterval: rescan, Warn: warn,
		rescanCh: make(chan struct{}, 1)}
	w.applyDefaults()
	return w
}

func (w *Watcher) applyDefaults() {
	if w.Debounce <= 0 {
		w.Debounce = defaultDebounce
	}
	if w.StableWait <= 0 {
		w.StableWait = defaultStableWait
	}
	if w.RescanInterval <= 0 {
		w.RescanInterval = defaultRescan
	}
	if w.Warn == nil {
		w.Warn = func(s string) { slog.Default().Warn(s) }
	}
}

// Degraded returns "" when watching is fully working, else the reason.
func (w *Watcher) Degraded() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.degraded
}

// setDegraded records the first reason only and warns exactly once.
func (w *Watcher) setDegraded(err error) {
	reason := fmt.Sprintf("file watching limited: %v; relying on periodic rescan", err)
	w.mu.Lock()
	first := w.degraded == ""
	if first {
		w.degraded = reason
	}
	w.mu.Unlock()
	if first {
		w.Warn(reason)
	}
}

func (w *Watcher) kickRescan() {
	select {
	case w.rescanCh <- struct{}{}:
	default:
	}
}

// Woke scans again, once a drive has woken, if a rescan left one out.
func (w *Watcher) Woke() {
	if w.skipped.Swap(false) {
		w.kickRescan()
	}
}

func (w *Watcher) handleError(err error) {
	w.setDegraded(err)
	w.kickRescan()
}

// Run blocks until ctx is cancelled and then returns nil. It does not run an
// initial full scan; the first periodic one happens after Rescan.
func (w *Watcher) Run(ctx context.Context) error {
	w.applyDefaults()
	w.ctx = ctx
	w.mu.Lock()
	w.pending = map[dirKey]*pendEntry{}
	w.inflight = map[dirKey]bool{}
	w.closed = false
	w.mu.Unlock()
	if w.rescanCh == nil {
		w.rescanCh = make(chan struct{}, 1)
	}

	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		w.setDegraded(err)
		fsw = nil
	}
	w.treeMu.Lock()
	w.addFn, w.fsw = w.add, fsw
	if w.addFn == nil && fsw != nil {
		w.addFn = fsw.Add
	}
	if w.addFn == nil {
		w.addFn = func(string) error { return nil }
	}
	if fsw != nil {
		for _, r := range w.S.Roots.List() {
			w.addTree(r.Path)
		}
	}
	w.treeMu.Unlock()
	if w.onReady != nil {
		w.onReady()
	}

	var loops sync.WaitGroup
	loops.Add(1)
	go func() {
		defer loops.Done()
		w.rescanLoop(ctx)
	}()
	if fsw != nil {
		loops.Add(1)
		go func() {
			defer loops.Done()
			w.eventLoop(ctx, fsw)
		}()
	}
	<-ctx.Done()
	loops.Wait()

	w.mu.Lock()
	w.closed = true
	for _, e := range w.pending {
		if e.timer != nil {
			e.timer.Stop()
		}
	}
	w.mu.Unlock()
	w.wg.Wait()
	w.treeMu.Lock()
	w.addFn, w.fsw = nil, nil
	w.treeMu.Unlock()
	if fsw != nil {
		fsw.Close()
	}
	return nil
}

// Rescan scans rel recursively under the watcher's scan lock, so it never
// overlaps another scan. Use it for a volume that has come back online.
func (w *Watcher) Rescan(ctx context.Context, root config.Root, rel string) error {
	scan := w.scanDir
	if scan == nil {
		scan = w.S.ScanDir
	}
	w.scanMu.Lock()
	defer w.scanMu.Unlock()
	return scan(ctx, root, rel, true)
}

// RescanDir scans only what is directly in rel, under the same lock.
func (w *Watcher) RescanDir(ctx context.Context, root config.Root, rel string) error {
	w.scanMu.Lock()
	defer w.scanMu.Unlock()
	return w.S.ScanDir(ctx, root, rel, false)
}

// WatchTree watches path and its subdirectories, e.g. a drive mounted after
// Run started. It is safe to call while Run is active and does nothing when
// Run is not.
func (w *Watcher) WatchTree(path string) {
	w.treeMu.Lock()
	defer w.treeMu.Unlock()
	if w.addFn != nil {
		w.addTree(path)
	}
}

// Unwatch stops watching path and everything below it, and forgets changes
// seen there that have not been scanned yet. Call it before moving a folder:
// Windows refuses while a folder below is watched, and Linux would go on
// reporting changes under the old name. WatchTree starts again.
func (w *Watcher) Unwatch(path string) {
	w.treeMu.Lock()
	fsw := w.fsw
	w.treeMu.Unlock()
	// Without the lock: on Windows Remove waits for events to be read, and
	// reading them may take it.
	if fsw != nil {
		for _, p := range fsw.WatchList() {
			if p == path || strings.HasPrefix(p, path+string(filepath.Separator)) {
				_ = fsw.Remove(p)
			}
		}
	}
	root, rel, ok := w.locate(path)
	if !ok || rel == "" {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for k, e := range w.pending {
		if k.root == root.Name && (k.rel == rel || strings.HasPrefix(k.rel, rel+"/")) {
			if e.timer != nil {
				e.timer.Stop()
			}
			delete(w.pending, k)
		}
	}
}

// ScanAll runs a full scan of every root under the watcher's scan lock, so it
// never overlaps an event-driven or periodic scan. Use it for the initial scan;
// it may run before or concurrently with Run.
//
// It only goes on while nobody uses the app, and lets go of the lock while it
// waits, so changed folders still show up at once. A root with nothing to show
// yet, such as a new one, does not wait.
func (w *Watcher) ScanAll(ctx context.Context) error {
	if w.S != nil && w.Idle != nil {
		empty := w.S.emptyRoots()
		for _, r := range empty {
			if err := w.Rescan(ctx, r, ""); err != nil {
				return err
			}
		}
		if len(empty) == len(w.S.Roots.List()) {
			return nil
		}
	}
	if err := w.Idle.Wait(ctx); err != nil {
		return err
	}
	w.scanMu.Lock()
	defer w.scanMu.Unlock()
	if w.S == nil {
		return w.fullScan(ctx, nil)
	}
	s := *w.S
	s.pause = func(ctx context.Context) error {
		if !w.Idle.Busy() {
			return nil
		}
		w.scanMu.Unlock()
		defer w.scanMu.Lock()
		return w.Idle.Wait(ctx)
	}
	// A drive not scanned for a week of rest is woken for it once.
	due := w.Power.Due()
	s.resting = func(root config.Root, rel string) bool {
		disk := w.Power.DiskOf(root, rel)
		rests := !due[disk] && w.Power.Asleep(disk)
		if rests {
			w.skipped.Store(true)
		}
		return rests
	}
	s.reading = func(root config.Root, rel string) func() { return w.Power.Own(w.Power.DiskOf(root, rel)) }
	if err := w.fullScan(ctx, &s); err != nil {
		return err
	}
	w.Power.Scanned(due)
	return nil
}

func (w *Watcher) fullScan(ctx context.Context, s *Scanner) error {
	if w.scanAll != nil {
		return w.scanAll(ctx)
	}
	return s.ScanAll(ctx)
}

func (w *Watcher) hiddenSkipped(name string) bool {
	return isTrickplay(name) || volumes.IsUpload(name) || (!w.S.ShowHidden && strings.HasPrefix(name, "."))
}

// addTree watches dir and every non-hidden, non-symlinked subdirectory; the
// caller holds treeMu. The walk root may itself be a symlink or junction to a
// directory; its original path is kept so event names still match the
// configured root.
func (w *Watcher) addTree(dir string) {
	addOne := func(p string) {
		err := w.addFn(p)
		switch {
		case err == nil, errors.Is(err, fs.ErrNotExist):
		case errors.Is(err, fs.ErrPermission):
			// A folder the app may not read (lost+found, "System Volume
			// Information") is skipped, as the scanner skips it.
			slog.Debug("not watching unreadable folder", "path", p, "err", err)
		default:
			w.setDegraded(err)
		}
	}
	if li, err := os.Lstat(dir); err == nil && !li.IsDir() {
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			addOne(dir)
			entries, err := os.ReadDir(dir)
			if err != nil {
				return
			}
			for _, ent := range entries {
				if ent.IsDir() && !w.hiddenSkipped(ent.Name()) {
					w.addTree(filepath.Join(dir, ent.Name()))
				}
			}
		}
		return
	}
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil // vanished, unreadable or not a directory: skip
		}
		if p != dir && w.hiddenSkipped(d.Name()) {
			return filepath.SkipDir
		}
		if volumes.IsTrash(p) {
			return filepath.SkipDir
		}
		addOne(p)
		return nil
	})
}

func (w *Watcher) rescanLoop(ctx context.Context) {
	t := time.NewTicker(w.RescanInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-w.rescanCh:
			select { // brief pause so a burst of errors collapses into one scan
			case <-ctx.Done():
				return
			case <-time.After(w.Debounce):
			}
		}
		err := w.ScanAll(ctx)
		if err != nil && ctx.Err() == nil {
			slog.Default().Warn("watch: rescan failed", "err", err)
		}
	}
}

func (w *Watcher) eventLoop(ctx context.Context, fsw *fsnotify.Watcher) {
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-fsw.Events:
			if !ok {
				return
			}
			w.handleEvent(ev)
		case err, ok := <-fsw.Errors:
			if !ok {
				return
			}
			w.handleError(err)
		}
	}
}

// locate maps an absolute path to its root and root-relative slash path.
func (w *Watcher) locate(path string) (config.Root, string, bool) {
	for _, r := range w.S.Roots.List() {
		rel, err := filepath.Rel(r.Path, path)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		if rel == "." {
			return r, "", true
		}
		return r, filepath.ToSlash(rel), true
	}
	return config.Root{}, "", false
}

func (w *Watcher) handleEvent(ev fsnotify.Event) {
	if ev.Op&(fsnotify.Create|fsnotify.Write|fsnotify.Remove|fsnotify.Rename) == 0 {
		return
	}
	root, rel, ok := w.locate(ev.Name)
	if !ok || rel == "" || volumes.InTrash(root, rel) {
		return
	}
	for _, seg := range strings.Split(rel, "/") {
		if w.hiddenSkipped(seg) {
			return
		}
	}
	parent, name := "", rel
	if i := strings.LastIndexByte(rel, '/'); i >= 0 {
		parent, name = rel[:i], rel[i+1:]
	}
	if ev.Op&fsnotify.Create != 0 {
		if fi, err := os.Lstat(ev.Name); err == nil && fi.IsDir() {
			w.WatchTree(ev.Name)
			// The recursive entry scans the parent first, so no separate parent mark.
			w.mark(dirKey{root.Name, rel}, true, "")
			return
		}
	}
	if !w.S.ShowHidden && isNote(name) {
		return // Jellyfin writes them often
	}
	if ev.Op&(fsnotify.Remove|fsnotify.Rename) != 0 {
		w.mark(dirKey{root.Name, parent}, false, "")
		return
	}
	w.mark(dirKey{root.Name, parent}, false, name)
}

// mark merges a change into the directory's pending entry and (re)arms its
// trailing debounce timer.
func (w *Watcher) mark(k dirKey, recursive bool, file string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return
	}
	e := w.pending[k]
	if e == nil {
		e = &pendEntry{files: map[string]struct{}{}}
		w.pending[k] = e
	}
	e.recursive = e.recursive || recursive
	if file != "" {
		e.files[file] = struct{}{}
	}
	if e.timer == nil {
		e.timer = time.AfterFunc(w.Debounce, func() { w.fire(k, e) })
	} else {
		e.timer.Reset(w.Debounce)
	}
}

func (w *Watcher) rootByName(name string) (config.Root, bool) {
	for _, r := range w.S.Roots.List() {
		if r.Name == name {
			return r, true
		}
	}
	return config.Root{}, false
}

func (w *Watcher) fire(k dirKey, cur *pendEntry) {
	w.mu.Lock()
	e := w.pending[k]
	if e == nil || e != cur || w.closed {
		w.mu.Unlock()
		return
	}
	if w.inflight[k] {
		// Already being processed: merge by waiting another debounce.
		e.timer.Reset(w.Debounce)
		w.mu.Unlock()
		return
	}
	delete(w.pending, k)
	w.inflight[k] = true
	w.wg.Add(1)
	w.mu.Unlock()
	defer w.wg.Done()
	defer func() {
		w.mu.Lock()
		delete(w.inflight, k)
		w.mu.Unlock()
	}()

	ctx := w.ctx
	root, ok := w.rootByName(k.root)
	if !ok || ctx.Err() != nil {
		return
	}
	if len(e.files) > 0 && !w.stable(ctx, root, k.rel, e.files) {
		if ctx.Err() != nil {
			return
		}
		// Still growing: check again after another debounce, keeping the files.
		for f := range e.files {
			w.mark(k, e.recursive, f)
		}
		return
	}
	scan := w.scanDir
	if scan == nil {
		scan = w.S.ScanDir
	}
	w.scanMu.Lock()
	defer w.scanMu.Unlock()
	run := func(rel string, rec bool) {
		if err := scan(ctx, root, rel, rec); err != nil && ctx.Err() == nil {
			slog.Default().Warn("watch: scan failed", "root", root.Name, "rel", rel, "err", err)
		}
	}
	if e.recursive && k.rel != "" {
		// The parent goes first so the new directory has its row.
		parent := ""
		if i := strings.LastIndexByte(k.rel, '/'); i >= 0 {
			parent = k.rel[:i]
		}
		run(parent, false)
	}
	run(k.rel, e.recursive)
}

// stable reports whether every named file kept its size across StableWait.
// A file that no longer exists at the first stat is ignored (the scan will
// drop its row); one that vanishes in between counts as unstable.
func (w *Watcher) stable(ctx context.Context, root config.Root, rel string, files map[string]struct{}) bool {
	dir, err := w.S.Roots.Abs(root, rel)
	if err != nil {
		return true
	}
	first := map[string]int64{}
	for f := range files {
		if fi, err := os.Stat(filepath.Join(dir, f)); err == nil && fi.Mode().IsRegular() {
			first[f] = fi.Size()
		}
	}
	if len(first) == 0 {
		return true
	}
	select {
	case <-ctx.Done():
		return false
	case <-time.After(w.StableWait):
	}
	for f, size := range first {
		fi, err := os.Stat(filepath.Join(dir, f))
		if err != nil || fi.Size() != size {
			return false
		}
	}
	return true
}
