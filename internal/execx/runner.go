// Package execx runs external tools behind an interface so tests can fake them.
package execx

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

// Runner runs an external command and returns its stdout.
type Runner interface {
	Run(ctx context.Context, name string, args ...string) (stdout []byte, err error)
}

// ExitError is returned when a command exits non-zero or is killed.
type ExitError struct {
	Code     int
	Stderr   string
	Signaled bool // terminated by a signal (unix only; e.g. OOM kill)
}

func (e *ExitError) Error() string {
	first, _, _ := strings.Cut(strings.TrimSpace(e.Stderr), "\n")
	return "exit status " + strconv.Itoa(e.Code) + ": " + strings.TrimSpace(first)
}

type urgentKey struct{}

// Urgent marks commands somebody is waiting for: they run at the app's own
// priority, not below it.
func Urgent(ctx context.Context) context.Context {
	return context.WithValue(ctx, urgentKey{}, true)
}

func isUrgent(ctx context.Context) bool { return ctx.Value(urgentKey{}) != nil }

// OS runs real processes. On linux with Nice>0 the command is prefixed with
// "nice -n N", unless it is urgent; Nice is ignored on other platforms.
type OS struct{ Nice int }

func (o OS) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if runtime.GOOS == "linux" && o.Nice > 0 && !isUrgent(ctx) {
		args = append([]string{"-n", strconv.Itoa(o.Nice), name}, args...)
		name = "nice"
	}
	cmd := exec.CommandContext(ctx, name, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return stdout.Bytes(), ctxErr
		}
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return stdout.Bytes(), &ExitError{Code: ee.ExitCode(), Stderr: stderr.String(), Signaled: signaled(ee.ProcessState)}
		}
		return stdout.Bytes(), err
	}
	return stdout.Bytes(), nil
}

// Fake records calls and answers them via Respond. Safe for concurrent use.
type Fake struct {
	mu      sync.Mutex
	Calls   [][]string
	Respond func(name string, args []string) ([]byte, error)
}

func (f *Fake) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	f.mu.Lock()
	f.Calls = append(f.Calls, append([]string{name}, args...))
	respond := f.Respond
	f.mu.Unlock()
	if respond == nil {
		return nil, nil
	}
	return respond(name, args)
}

// CallsSnapshot returns a copy of the recorded calls, safe during concurrent use.
func (f *Fake) CallsSnapshot() [][]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([][]string, len(f.Calls))
	for i, c := range f.Calls {
		out[i] = append([]string(nil), c...)
	}
	return out
}
