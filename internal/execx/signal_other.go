//go:build !unix

package execx

import "os"

// signaled is always false where processes are not killed by signals.
func signaled(*os.ProcessState) bool { return false }

// halt does nothing where processes can't be stopped and continued.
func halt(*os.Process, bool) {}
