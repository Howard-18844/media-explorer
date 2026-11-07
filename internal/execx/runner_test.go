package execx

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

func TestFake_RecordsCalls(t *testing.T) {
	f := &Fake{}
	if _, err := f.Run(context.Background(), "ffprobe", "-v", "error"); err != nil {
		t.Fatal(err)
	}
	if f.CallsSnapshot()[0][0] != "ffprobe" || f.CallsSnapshot()[0][2] != "error" {
		t.Fatalf("calls = %v", f.CallsSnapshot())
	}
}

func TestExitError_MessageHasFirstStderrLine(t *testing.T) {
	e := &ExitError{Code: 1, Stderr: "boom\nmore"}
	if got := e.Error(); got != "exit status 1: boom" {
		t.Fatalf("got %q", got)
	}
}

func TestOS_NonZeroExit(t *testing.T) {
	_, err := OS{}.Run(context.Background(), "go", "definitely-not-a-subcommand")
	ee, ok := err.(*ExitError)
	if !ok || ee.Code == 0 || ee.Stderr == "" {
		t.Fatalf("err = %#v", err)
	}
}

func TestHelperSleep(t *testing.T) {
	if os.Getenv("EXECX_HELPER_SLEEP") == "1" {
		time.Sleep(30 * time.Second)
	}
}

func TestOS_ContextCanceled(t *testing.T) {
	t.Setenv("EXECX_HELPER_SLEEP", "1")
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(300 * time.Millisecond); cancel() }()
	_, err := OS{}.Run(ctx, os.Args[0], "-test.run=^TestHelperSleep$")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %#v", err)
	}
}
