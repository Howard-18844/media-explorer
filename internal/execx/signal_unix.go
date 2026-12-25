//go:build unix

package execx

import (
	"os"
	"syscall"
)

// halt stops a process, or lets it go on.
func halt(p *os.Process, stop bool) {
	sig := syscall.SIGCONT
	if stop {
		sig = syscall.SIGSTOP
	}
	_ = p.Signal(sig) // it may have ended just now
}

// signaled reports whether the process was terminated by a signal.
func signaled(ps *os.ProcessState) bool {
	if ps == nil {
		return false
	}
	ws, ok := ps.Sys().(syscall.WaitStatus)
	return ok && ws.Signaled()
}
