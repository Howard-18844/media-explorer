//go:build unix

package execx

import (
	"os"
	"syscall"
)

// signaled reports whether the process was terminated by a signal.
func signaled(ps *os.ProcessState) bool {
	if ps == nil {
		return false
	}
	ws, ok := ps.Sys().(syscall.WaitStatus)
	return ok && ws.Signaled()
}
