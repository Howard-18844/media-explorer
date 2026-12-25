package fileops

import (
	"context"
	"log/slog"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/davidho/media-explorer/internal/events"
)

// ---- long work, and what goes on after an answer ----

// keepTasks is how long the result of finished work can be asked for.
const keepTasks = 15 * time.Minute

const stopping = Refusal("The server was stopped before it got to this one.")

// Task is one press of a button at work.
type Task struct {
	ID    int64
	Total int
	count atomic.Int64
	done  chan struct{}
	r     *Result // once done is closed
	ended time.Time
}

type taskKey struct{}

// tick counts one more thing as dealt with.
func tick(ctx context.Context) {
	if t, ok := ctx.Value(taskKey{}).(*Task); ok {
		t.count.Add(1)
	}
}

// Start does the work f and returns at once. A closed page doesn't stop it.
func (s *Service) Start(ctx context.Context, total int, f func(ctx context.Context) *Result) *Task {
	t := &Task{ID: s.number(), Total: total, done: make(chan struct{})}
	ctx = context.WithValue(context.WithoutCancel(ctx), taskKey{}, t)
	end := func(r *Result) {
		s.mu.Lock()
		t.r, t.ended = r, time.Now()
		s.mu.Unlock()
		close(t.done)
	}
	s.mu.Lock()
	for id, o := range s.tasks {
		if !o.ended.IsZero() && time.Since(o.ended) > keepTasks {
			delete(s.tasks, id)
		}
	}
	if s.tasks == nil {
		s.tasks = map[int64]*Task{}
	}
	s.tasks[t.ID] = t
	s.mu.Unlock()
	if !s.background(func(context.Context) {
		r := newResult()
		defer func() {
			if v := recover(); v != nil {
				slog.Error("fileops: change panicked", "panic", v)
				r = newResult()
				r.fail("", Refusal("Something went wrong half way. Look at Recent changes for what was done."))
			}
			end(r)
		}()
		r = f(ctx)
	}) {
		r := newResult()
		r.fail("", stopping)
		end(r)
	}
	return t
}

// Task finds work started earlier (nil: not known, or long over).
func (s *Service) Task(id int64) *Task {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tasks[id]
}

// Wait returns the result, or nil when it takes longer than d.
func (t *Task) Wait(ctx context.Context, d time.Duration) *Result {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-t.done:
		return t.r
	case <-timer.C:
	case <-ctx.Done():
	}
	return nil
}

// Count is how many of Total are dealt with.
func (t *Task) Count() int { return int(t.count.Load()) }

// background runs f, which ends soon after its context does; false: the
// service is stopping.
func (s *Service) background(f func(ctx context.Context)) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return false
	}
	if s.quit == nil {
		s.quit, s.cancel = context.WithCancel(context.Background())
	}
	s.bg.Add(1)
	go func() {
		defer s.bg.Done()
		f(s.quit)
	}()
	return true
}

// Stop ends work between two steps and waits for the one being made. What was
// done stays, and can be undone.
func (s *Service) Stop() {
	s.mu.Lock()
	s.stopped = true
	if s.cancel != nil {
		s.cancel()
	}
	s.mu.Unlock()
	s.bg.Wait()
	s.up.sweeper.Wait()
}

func (s *Service) isStopping() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stopped
}

// unwatch has nobody look into a folder that is about to move. What was still
// to be watched again there is watched under its new path instead.
func (s *Service) unwatch(abs string) {
	if s.Watch == nil {
		return
	}
	s.mu.Lock()
	s.watches = slices.DeleteFunc(s.watches, func(p string) bool {
		return p == abs || strings.HasPrefix(p, abs+string(filepath.Separator))
	})
	s.mu.Unlock()
	s.Watch.Unwatch(abs)
}

// watch has a folder watched again, soon: a big one takes its time, and nobody
// is to wait for that.
func (s *Service) watch(abs string, isDir bool) {
	if !isDir || s.Watch == nil {
		return
	}
	s.mu.Lock()
	s.watches = append(s.watches, abs)
	busy := s.walking
	s.walking = true
	s.mu.Unlock()
	if busy {
		return
	}
	if !s.background(func(context.Context) {
		for {
			s.mu.Lock()
			if len(s.watches) == 0 || s.stopped {
				s.walking = false
				s.mu.Unlock()
				return
			}
			p := s.watches[0]
			s.watches = s.watches[1:]
			s.mu.Unlock()
			s.Watch.WatchTree(p)
		}
	}) {
		s.mu.Lock()
		s.walking = false
		s.mu.Unlock()
	}
}

// finish has the changed folders looked at again and open pages told, after
// the answer: the index has every change already. The caller holds no lock.
func (s *Service) finish(r *Result) *Result {
	if len(r.touched) == 0 {
		return r
	}
	for _, name := range sortedKeys(r.touched) {
		for _, rel := range sortedKeys(r.touched[name]) {
			if s.Bus != nil {
				s.Bus.Publish(events.Event{Type: "dir", Data: client(name, rel)})
			}
		}
	}
	told := make(chan struct{})
	if !s.background(func(ctx context.Context) {
		if s.Renamed != nil {
			for _, o := range r.renamed {
				s.tellRenamed(ctx, o)
			}
		}
		close(told)
		s.rescan(ctx, r)
	}) {
		return r
	}
	// The pictures of a few files are there before the page asks for them.
	select {
	case <-told:
	case <-time.After(300 * time.Millisecond):
	}
	return r
}

func (s *Service) rescan(ctx context.Context, r *Result) {
	if s.Scan == nil {
		return
	}
	look := func(name, rel string, deep bool) {
		if root, ok := s.root(name); ok && ctx.Err() == nil {
			if err := s.Scan.ScanDir(ctx, root, rel, deep); err != nil && ctx.Err() == nil {
				slog.Warn("fileops: scan after a change", "root", name, "err", err)
			}
		}
	}
	for _, name := range sortedKeys(r.touched) {
		for _, rel := range sortedKeys(r.touched[name]) {
			look(name, rel, false)
		}
	}
	for _, o := range r.deep {
		if o.isDir {
			look(o.root, o.to, true)
		}
	}
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

