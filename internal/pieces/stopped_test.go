package pieces

import (
	"context"
	"errors"
	"testing"
	"time"
)

// A run that is killed ends like a failed one; whoever waited for it must not hear that.
func TestStoppedIsNotFailed(t *testing.T) {
	s, sp := setup(t)
	// Runs for ever and writes nothing, so it is sure to be stopped half way.
	sp.Args = func(int64) [][]string {
		return [][]string{{"-nostdin", "-v", "error", "-f", "lavfi", "-i", "anullsrc", "-f", "null", "-"}}
	}
	got := make(chan error, 1)
	go func() {
		r, err := s.Get(context.Background(), sp, Request{Viewer: "a"})
		if err == nil {
			r.Close()
		}
		got <- err
	}()
	eventually(t, "it runs", func() bool { return s.running() == 1 })
	time.Sleep(300 * time.Millisecond) // ffmpeg is up by now
	s.Leave("a")
	if err := <-got; !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}
