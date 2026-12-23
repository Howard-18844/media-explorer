package idle

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestGate(t *testing.T) {
	var none *Gate
	none.Touch()
	if none.Busy() || none.Wait(context.Background()) != nil {
		t.Fatal("no gate holds nothing back")
	}
	off := New(0)
	off.Touch()
	if off.Busy() {
		t.Fatal("no quiet time: use holds nothing back")
	}
	g := New(80 * time.Millisecond)
	if g.Busy() {
		t.Fatal("busy before any use")
	}
	g.Touch()
	if !g.Busy() {
		t.Fatal("not busy right after use")
	}
	start := time.Now()
	go func() { time.Sleep(40 * time.Millisecond); g.Touch() }()
	if err := g.Wait(context.Background()); err != nil || time.Since(start) < 110*time.Millisecond {
		t.Fatalf("waited %v, %v: a later use starts the wait again", time.Since(start), err)
	}
	g.Touch()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := g.Wait(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("shutdown: %v", err)
	}
}
