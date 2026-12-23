package fileops

import (
	"testing"
	"time"

	"github.com/davidho/media-explorer/internal/volumes"
)

// soon fails when f waits for a drive that does not answer.
func (e *env) soon(f func() *Result) *Result {
	e.t.Helper()
	got := make(chan *Result, 1)
	go func() { got <- f() }()
	select {
	case r := <-got:
		return r
	case <-time.After(5 * time.Second):
		e.t.Fatal("waits for the other drive")
		return nil
	}
}

// Deleting on one drive, with a look at another that hangs: it gives up, and
// the first drive is free again.
func TestDeleteIf_OtherDriveSilent(t *testing.T) {
	e := library(t)
	e.s.wait = 100 * time.Millisecond
	other := volumes.Ref{Root: e.s.Roots.List()[1], Rel: "D1"}
	beside := func(string) []volumes.Ref { return []volumes.Ref{other} }
	del := func(check func(string, *Result) error) *Result {
		return e.soon(func() *Result { return e.s.DeleteIf(ctx, []string{"M/Film.mkv"}, beside, check) })
	}
	fine := func(string, *Result) error { return nil }
	// Its lock is taken by something that does not come back.
	unlock := e.s.lock(other)
	e.refused(del(fine), "The other drive does not answer")
	unlock()
	e.exists("M/Film.mkv", true)
	// Its lock is free, but looking at it hangs.
	hang := make(chan struct{})
	e.refused(del(func(string, *Result) error { <-hang; return nil }), "The other drive does not answer")
	e.exists("M/Film.mkv", true)
	e.ok(e.soon(func() *Result { return e.s.Delete(ctx, []string{"M/Film 2.srt"}) }))
	close(hang)
	e.ok(del(fine))
}

// The start does not wait for a drive; changes on it do until it is put right.
func TestRecoverInBackground(t *testing.T) {
	e := library(t)
	e.db.Exec(`INSERT INTO file_ops(batch, kind, root, from_rel, to_rel, is_dir, size, mtime, state, at) VALUES(1,'rename','R','D1/gone','D1/neu',0,1,1,'started',?)`, time.Now().UnixMilli())
	unlock := e.s.lock(volumes.Ref{Root: e.s.Roots.List()[1], Rel: "D1"}) // the drive hangs
	done := e.s.RecoverInBackground()
	<-done["M"]
	if e.s.Recovered("R") || !e.s.Recovered("M") {
		t.Fatal("pending:", e.s.Recovered("R"), e.s.Recovered("M"))
	}
	e.ok(e.soon(func() *Result { return e.s.Delete(ctx, []string{"M/Film.mkv"}) }))
	e.refused(e.soon(func() *Result { return e.s.Delete(ctx, []string{"R/D1/a/d.mp3"}) }), "still putting right")
	e.exists("R/D1/a/d.mp3", true)
	unlock()
	<-done["R"]
	e.ok(e.s.Delete(ctx, []string{"R/D1/a/d.mp3"}))
}
