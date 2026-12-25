//go:build unix

package execx

import (
	"context"
	"os/exec"
	"sync/atomic"
	"testing"
	"time"
)

func TestOS_SignaledExit(t *testing.T) {
	_, err := OS{}.Run(context.Background(), "sh", "-c", "kill -KILL $$")
	ee, ok := err.(*ExitError)
	if !ok || !ee.Signaled {
		t.Fatalf("err = %#v", err)
	}
	_, err = OS{}.Run(context.Background(), "sh", "-c", "exit 3")
	if ee, ok := err.(*ExitError); !ok || ee.Signaled || ee.Code != 3 {
		t.Fatalf("err = %#v", err)
	}
}

func TestOS_UrgentIsNotNiced(t *testing.T) {
	own, err := exec.Command("nice").Output()
	if err != nil {
		t.Skip(err)
	}
	r := OS{Nice: 7}
	urgent, err := r.Run(Urgent(context.Background()), "nice")
	if err != nil || string(urgent) != string(own) {
		t.Fatalf("urgent: %q %v, the app has %q", urgent, err, own)
	}
	if other, err := r.Run(context.Background(), "nice"); err != nil || string(other) == string(own) {
		t.Fatalf("other: %q %v", other, err)
	}
}

// A command stands still while urgent work goes on.
func TestRunAside(t *testing.T) {
	var busy atomic.Bool
	busy.Store(true)
	began := time.Now()
	time.AfterFunc(2*time.Second, func() { busy.Store(false) })
	err := RunAside(exec.Command("sh", "-c", "for i in 1 2 3 4 5 6; do sleep 0.1; done"), busy.Load)
	if took := time.Since(began); err != nil || took < 1900*time.Millisecond {
		t.Fatalf("%v after %v", err, took)
	}
	// One that stands still can be ended.
	busy.Store(true)
	ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
	defer cancel()
	began = time.Now()
	if err := RunAside(exec.CommandContext(ctx, "sleep", "20"), busy.Load); err == nil || time.Since(began) > 5*time.Second {
		t.Fatalf("ended: %v after %v", err, time.Since(began))
	}
}
