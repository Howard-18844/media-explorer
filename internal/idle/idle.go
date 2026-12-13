// Package idle keeps background work out of the way: it waits until nobody
// has used the app for a while.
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
}

// New makes a gate that opens once nobody has used the app for quiet
// (nil, always open, when quiet is 0).
func New(quiet time.Duration) *Gate {
	if quiet <= 0 {
		return nil
	}
	return &Gate{quiet: quiet, start: time.Now()}
}

// Touch says someone is using the app right now.
func (g *Gate) Touch() {
	if g != nil {
		g.last.Store(max(1, int64(time.Since(g.start))))
	}
}

// Busy reports whether someone is using the app.
func (g *Gate) Busy() bool { return g.Left() > 0 }

// Left is how long background work still has to wait if nobody uses the app
// from now on (0: it may go ahead).
func (g *Gate) Left() time.Duration {
	if g == nil {
		return 0
	}
	last := g.last.Load()
	if last == 0 {
		return 0
	}
	return max(0, g.quiet-(time.Since(g.start)-time.Duration(last)))
}

// Wait blocks until nobody is using the app, or ctx ends.
func (g *Gate) Wait(ctx context.Context) error {
	for {
		left := g.Left()
		if left <= 0 {
			return ctx.Err()
		}
		t := time.NewTimer(left)
		select {
		case <-t.C:
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		}
	}
}
