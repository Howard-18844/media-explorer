package execx

import (
	"context"
	"testing"
)

func TestFake_RecordsCalls(t *testing.T) {
	f := &Fake{}
	if _, err := f.Run(context.Background(), "ffprobe", "-v", "error"); err != nil {
		t.Fatal(err)
	}
	if f.Calls[0][0] != "ffprobe" || f.Calls[0][2] != "error" {
		t.Fatalf("calls = %v", f.Calls)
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
