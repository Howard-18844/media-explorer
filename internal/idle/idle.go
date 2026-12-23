// Package idle keeps background work out of the way: it waits until nobody
// has used the app for a while, and for the times chosen for it.
package idle

import (
	"context"
	"sync/atomic"
	"time"
)

// Gate knows when the app was last used. A nil Gate never holds anything
// back.
type Gate struct {
	quiet time.Duration
	start time.Time    // what last counts from; immune to the clock being set
	last  atomic.Int64 // when the app was last used, 0: not yet

	schedule atomic.Pointer[Schedule]
	clock    func() time.Time // nil: time.Now
}

// Recheck is the longest anything sleeps on the gate before it looks again:
// the schedule or the clock may have changed meanwhile.
const Recheck = 30 * time.Second

// New makes a gate that opens once nobody has used the app for quiet (0: use
// of the app holds nothing back) and the schedule allows it.
func New(quiet time.Duration) *Gate {
	return &Gate{quiet: max(0, quiet), start: time.Now()}
}

// SetSchedule changes when background work may run.
func (g *Gate) SetSchedule(s Schedule) {
	if g != nil {
		g.schedule.Store(&s)
	}
}

func (g *Gate) now() time.Time {
	if g.clock != nil {
		return g.clock()
	}
	return time.Now()
}

// Closed reports whether this is outside the chosen times, and when the next
// of them starts.
func (g *Gate) Closed() (closed bool, next time.Time) {
	if g == nil {
		return false, time.Time{}
	}
	s := g.schedule.Load()
	if s == nil {
		return false, time.Time{}
	}
	open, next := s.Next(g.now())
	return !open, next
}

// Touch says someone is using the app right now.
func (g *Gate) Touch() {
	if g != nil {
		g.last.Store(max(1, int64(time.Since(g.start))))
	}
}

// Busy reports whether background work has to wait.
func (g *Gate) Busy() bool { return g.Left() > 0 }

// Left is how long background work still has to wait if nobody uses the app
// from now on (0: it may go ahead).
func (g *Gate) Left() time.Duration {
	if g == nil {
		return 0
	}
	left := g.Using()
	if closed, next := g.Closed(); closed {
		wait := Recheck // never opens: look again, the schedule may change
		if !next.IsZero() {
			wait = next.Sub(g.now())
		}
		left = max(left, wait)
	}
	return left
}

// Using is how much longer the app counts as being used.
func (g *Gate) Using() time.Duration {
	if g == nil || g.quiet == 0 {
		return 0
	}
	last := g.last.Load()
	if last == 0 {
		return 0
	}
	return max(0, g.quiet-(time.Since(g.start)-time.Duration(last)))
}

// Wait blocks until background work may run, or ctx ends.
func (g *Gate) Wait(ctx context.Context) error {
	for {
		left := g.Left()
		if left <= 0 {
			return ctx.Err()
		}
		t := time.NewTimer(min(left, Recheck))
		select {
		case <-t.C:
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		}
	}
}
