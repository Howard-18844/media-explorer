package execx

import (
	"os/exec"
	"time"
)

// asideEvery is how often a command that stands aside looks whether it may go
// on, or has to stop.
const asideEvery = 200 * time.Millisecond

// RunAside runs a command that stands still while busy says so, so that work
// somebody waits for has the processor to itself. nil: it never stops. Only for
// a command nobody else waits for or holds a lock with, and without a deadline:
// that would go on running.
func RunAside(cmd *exec.Cmd, busy func() bool) error {
	if busy == nil {
		return cmd.Run()
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	ended := make(chan struct{})
	watched := make(chan struct{})
	go func() {
		defer close(watched)
		tick := time.NewTicker(asideEvery)
		defer tick.Stop()
		stopped := false
		for {
			select {
			case <-ended:
				return
			case <-tick.C:
				if b := busy(); b != stopped {
					halt(cmd.Process, b)
					stopped = b
				}
			}
		}
	}()
	err := cmd.Wait()
	close(ended)
	<-watched
	return err
}
