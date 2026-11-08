package index

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"syscall"
	"testing"

	"github.com/davidho/media-explorer/internal/execx"
	"github.com/davidho/media-explorer/internal/jobs"
)

// eioFile opens but fails every read, like a file on a drive pulled a moment
// ago (stat still answered from cache).
type eioFile struct{}

func (eioFile) Read([]byte) (int, error) { return 0, syscall.EIO }
func (eioFile) Close() error             { return nil }

func withEIO(t *testing.T) {
	t.Helper()
	old := openSource
	openSource = func(string) (io.ReadCloser, error) { return eioFile{}, nil }
	t.Cleanup(func() { openSource = old })
}

func brokenProbe() *execx.Fake {
	return &execx.Fake{Respond: func(string, []string) ([]byte, error) {
		return nil, &execx.ExitError{Code: 1, Stderr: "Input/output error"}
	}}
}

func probeState(t *testing.T, e *env, id int64) (sql.NullInt64, sql.NullString) {
	t.Helper()
	var pm sql.NullInt64
	var broken sql.NullString
	if err := e.d.QueryRow(`SELECT probed_mtime, broken FROM files WHERE id=?`, id).Scan(&pm, &broken); err != nil {
		t.Fatal(err)
	}
	return pm, broken
}

func TestProbeHandler_NoBrokenWhenVolumeOffline(t *testing.T) {
	e := setup(t)
	e.write(t, "x.mp4", "x")
	e.scan(t)
	row := e.rel(t, "x.mp4")
	g := &fakeGate{}
	g.set("media", "", false) // went offline while ffprobe ran
	called := false
	h := ProbeHandler(e.sc.Store, e.sc.Roots, g, brokenProbe(), nil, func(FileRow, int) { called = true })
	err := h(context.Background(), jobs.Job{Kind: "probe", TargetID: row.ID})
	if !errors.Is(err, ErrSourceUnavailable) {
		t.Fatalf("err = %v, want a retryable ErrSourceUnavailable", err)
	}
	if pm, broken := probeState(t, e, row.ID); pm.Valid || broken.Valid {
		t.Fatalf("persisted probed_mtime=%v broken=%q", pm, broken.String)
	}
	if called {
		t.Fatal("callback must not run")
	}
}

func TestProbeHandler_NoBrokenWhenSourceUnreadable(t *testing.T) {
	e := setup(t)
	e.write(t, "x.mp4", "x")
	e.scan(t)
	row := e.rel(t, "x.mp4")
	withEIO(t)
	h := ProbeHandler(e.sc.Store, e.sc.Roots, &fakeGate{}, brokenProbe(), nil, nil)
	err := h(context.Background(), jobs.Job{Kind: "probe", TargetID: row.ID})
	if !errors.Is(err, ErrSourceUnavailable) || !errors.Is(err, syscall.EIO) {
		t.Fatalf("err = %v, want ErrSourceUnavailable wrapping EIO", err)
	}
	if pm, broken := probeState(t, e, row.ID); pm.Valid || broken.Valid {
		t.Fatalf("persisted probed_mtime=%v broken=%q", pm, broken.String)
	}
}

func TestProbeHandler_BrokenPersistedWhenSourceReadable(t *testing.T) {
	e := setup(t)
	e.write(t, "x.mp4", "x")
	e.scan(t)
	row := e.rel(t, "x.mp4")
	h := ProbeHandler(e.sc.Store, e.sc.Roots, &fakeGate{}, brokenProbe(), nil, nil)
	if err := h(context.Background(), jobs.Job{Kind: "probe", TargetID: row.ID}); err != nil {
		t.Fatal(err)
	}
	if pm, broken := probeState(t, e, row.ID); !pm.Valid || !broken.Valid {
		t.Fatalf("a readable source that fails to probe must be broken: probed_mtime=%v broken=%v", pm, broken)
	}
}

func TestSourceReadable(t *testing.T) {
	e := setup(t)
	abs := e.write(t, "x.jpg", "x")
	empty := e.write(t, "empty.jpg", "")
	if err := SourceReadable(nil, e.root, "x.jpg", abs); err != nil {
		t.Fatalf("readable file: %v", err)
	}
	if err := SourceReadable(nil, e.root, "empty.jpg", empty); err != nil {
		t.Fatalf("empty file is readable: %v", err)
	}
	if err := SourceReadable(nil, e.root, "gone.jpg", abs+".gone"); !errors.Is(err, ErrSourceUnavailable) {
		t.Fatalf("missing file: %v", err)
	}
	g := &fakeGate{}
	g.set("media", "", false)
	if err := SourceReadable(g, e.root, "x.jpg", abs); !errors.Is(err, ErrSourceUnavailable) {
		t.Fatalf("offline volume: %v", err)
	}
	withEIO(t)
	if err := SourceReadable(nil, e.root, "x.jpg", abs); !errors.Is(err, syscall.EIO) {
		t.Fatalf("EIO read: %v", err)
	}
}
