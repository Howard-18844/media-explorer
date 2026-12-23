package jobs

import (
	"path/filepath"
	"testing"

	"github.com/davidho/media-explorer/internal/db"
)

// Background jobs of a file on a resting drive stay queued; what a user asks
// for runs.
func TestSkipLeavesBackgroundJobsQueued(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "me.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Exec(`INSERT INTO files(id, root, rel, parent_rel, name, is_dir, kind, size, mtime) VALUES(7,'M','usb/a.mp3','usb','a.mp3',0,'audio',1,1)`); err != nil {
		t.Fatal(err)
	}
	q := New(d, 1)
	q.Skip = func() (string, []any) { return "root=?", []any{"M"} }
	if err := q.Enqueue("probe", 7, "", PrioBackground); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := q.claim(false); ok || err != nil {
		t.Fatalf("claimed a job of a resting drive: %v", err)
	}
	if err := q.Enqueue("probe", 7, "", PrioVisible); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := q.claim(false); !ok || err != nil {
		t.Fatalf("what a user asks for runs: %v", err)
	}
}
