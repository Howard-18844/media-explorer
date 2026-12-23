package jumps

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/db"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/jobs"
	"github.com/davidho/media-explorer/internal/pathsafe"
)

type probeRunner func(args []string) ([]byte, error)

func (p probeRunner) Run(_ context.Context, _ string, args ...string) ([]byte, error) { return p(args) }

func TestReaderJob(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "me.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	dir := t.TempDir()
	// An AVI has no list this package reads, so the whole file is scanned.
	abs := filepath.Join(dir, "a.avi")
	if err := os.WriteFile(abs, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(abs)
	res, err := d.Exec(`INSERT INTO files(root,rel,parent_rel,name,is_dir,kind,size,mtime) VALUES('media','a.avi','','a.avi',0,'video',1,?)`, st.ModTime().UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	r := &Reader{Store: index.Store{DB: d}, Roots: pathsafe.New([]config.Root{{Name: "media", Path: dir}}), Q: jobs.New(d, 1),
		R: probeRunner(func([]string) ([]byte, error) {
			return []byte("packet,0.0,0.0,K__\npacket,2.0,2.0,K__\nformat,0.0\n"), nil
		})}
	if err := r.Kick(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := r.Handler()(t.Context(), jobs.Job{TargetID: id}); err != nil {
		t.Fatal(err)
	}
	f, _ := r.Store.Get(id)
	k, ok, err := Store{DB: d}.Get(f)
	if err != nil || !ok || k.Indexed || len(k.Points) != 2 {
		t.Fatal(k, ok, err)
	}
}
