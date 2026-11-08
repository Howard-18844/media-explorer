//go:build unix

package execx

import (
	"context"
	"testing"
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
