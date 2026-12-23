package helpers

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/db"
	"github.com/davidho/media-explorer/internal/execx"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/jobs"
	"github.com/davidho/media-explorer/internal/pathsafe"
)

// fakeFFmpeg writes size bytes to the last argument, or fails.
type fakeFFmpeg struct {
	size  int
	err   error
	runs  int
	lasts []string
}

func (f *fakeFFmpeg) Run(_ context.Context, _ string, args ...string) ([]byte, error) {
	f.runs++
	f.lasts = args
	if f.err != nil {
		return nil, f.err
	}
	return nil, os.WriteFile(args[len(args)-1], make([]byte, f.size), 0o600)
}

func newMaker(t *testing.T) (*Maker, *fakeFFmpeg, func(rel, codecs string, opened time.Duration) index.FileRow) {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "me.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	dir := t.TempDir()
	ff := &fakeFFmpeg{size: 100}
	m := &Maker{Store: index.Store{DB: d}, Roots: pathsafe.New([]config.Root{{Name: "media", Path: dir}}), R: ff,
		Q: jobs.New(d, 1), Dir: filepath.Join(t.TempDir(), "helpers"), Free: func(string) (int64, error) { return 1 << 40, nil }}
	add := func(rel, codecs string, opened time.Duration) index.FileRow {
		t.Helper()
		abs := filepath.Join(dir, rel)
		if err := os.WriteFile(abs, make([]byte, 100), 0o600); err != nil {
			t.Fatal(err)
		}
		st, _ := os.Stat(abs)
		res, err := d.Exec(`INSERT INTO files(root,rel,parent_rel,name,is_dir,kind,size,mtime,codecs) VALUES('media',?,'',?,0,'video',?,?,?)`,
			rel, rel, st.Size(), st.ModTime().UnixMilli(), codecs)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		f, err := m.Store.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		if opened > 0 {
			if _, err := d.Exec(`INSERT INTO opened_files(root,rel,at) VALUES('media',?,?)`, rel, time.Now().Add(-opened).UnixMilli()); err != nil {
				t.Fatal(err)
			}
		}
		return f
	}
	return m, ff, add
}

const ac3 = `{"video":"h264","audio":"ac3"}`

func run(t *testing.T, m *Maker, f index.FileRow) {
	t.Helper()
	if err := m.Handler()(context.Background(), jobs.Job{TargetID: f.ID}); err != nil {
		t.Fatal(err)
	}
}

func queued(t *testing.T, m *Maker) (ids []int64) {
	t.Helper()
	rows, err := m.Store.DB.Query(`SELECT target_id FROM jobs WHERE kind=?`, Job)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	return ids
}

func TestWanted(t *testing.T) {
	m, _, add := newMaker(t)
	add("aac.mkv", `{"video":"h264","audio":"aac"}`, time.Minute)
	add("mpeg2.mkv", `{"video":"mpeg2video","audio":"ac3"}`, time.Minute)
	add("never.mkv", ac3, 0)
	add("old.mkv", ac3, 60*24*time.Hour)
	if err := m.Kick(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := queued(t, m); len(got) != 0 {
		t.Fatalf("nothing needs a copy: %v", got)
	}
	dts := add("dts.mkv", `{"video":"hevc","audio":"dts"}`, time.Hour)
	noIndex := add("noindex.avi", `{"video":"h264","audio":"aac"}`, time.Minute)
	if _, err := m.Store.DB.Exec(`INSERT INTO jump_points VALUES('media','noindex.avi',?,?,NULL,0,0)`, noIndex.Size, noIndex.MTime); err != nil {
		t.Fatal(err)
	}
	if err := m.Kick(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := queued(t, m); len(got) != 1 || got[0] != noIndex.ID {
		t.Fatalf("the newest first: %v, want %d (then %d)", got, noIndex.ID, dts.ID)
	}
}

func TestMakeFindAndClear(t *testing.T) {
	m, ff, add := newMaker(t)
	f := add("a.mkv", ac3, time.Minute)
	run(t, m, f)
	p, ok := m.Find(f)
	if !ok || filepath.Ext(p) != ".mp4" {
		t.Fatal("no copy", p, ff.lasts)
	}
	if n, c, _ := m.Used(); n != 100 || c != 1 {
		t.Fatal(n, c)
	}
	changed := f
	changed.MTime++
	if _, ok := m.Find(changed); ok {
		t.Fatal("a copy of another version")
	}
	run(t, m, f)
	if ff.runs != 1 {
		t.Fatal("made again")
	}
	if err := m.Clear(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("still there")
	}
}

func TestLimitAndDisk(t *testing.T) {
	m, ff, add := newMaker(t)
	older := add("older.mkv", ac3, 2*time.Hour)
	newer := add("newer.mkv", ac3, time.Minute)
	run(t, m, newer)
	// Room for one copy of the usual size only.
	if _, err := m.Store.DB.Exec(`UPDATE helper_copies SET bytes=?`, int64(defaultGB)<<30); err != nil {
		t.Fatal(err)
	}
	run(t, m, older)
	if _, ok := m.Find(newer); !ok || ff.runs != 1 {
		t.Fatal("an older video pushed out a newer one")
	}
	if _, err := m.Store.DB.Exec(`UPDATE helper_copies SET used_at=0`); err != nil {
		t.Fatal(err)
	}
	run(t, m, older)
	if _, ok := m.Find(older); !ok {
		t.Fatal("the longest unused should have made way")
	}
	if _, ok := m.Find(newer); ok {
		t.Fatal("still over the limit")
	}
	m.Free = func(string) (int64, error) { return minFree, nil }
	full := add("full.mkv", ac3, time.Second)
	run(t, m, full)
	if _, ok := m.Find(full); ok {
		t.Fatal("made with the disk nearly full")
	}
}

// A video that fails must not stand in front of the next one.
func TestOneBadVideo(t *testing.T) {
	m, ff, add := newMaker(t)
	good := add("good.mkv", ac3, time.Hour)
	bad := add("bad.mkv", ac3, time.Minute)
	ff.err = &execx.ExitError{Code: -1, Signaled: true}
	run(t, m, bad)
	if got := queued(t, m); len(got) != 1 || got[0] != good.ID {
		t.Fatal("the next one is not queued", got)
	}
}

func TestFailures(t *testing.T) {
	m, ff, add := newMaker(t)
	f := add("bad.mkv", ac3, time.Minute)
	ff.err = &execx.ExitError{Code: -1, Signaled: true}
	run(t, m, f)
	var rows int
	m.Store.DB.QueryRow(`SELECT COUNT(*) FROM helper_copies`).Scan(&rows)
	if rows != 0 {
		t.Fatal("a killed ffmpeg is tried again later")
	}
	ff.err, ff.runs = &execx.ExitError{Code: 1}, 0
	run(t, m, f)
	run(t, m, f)
	if ff.runs != 2 { // MP4, then MKV, and never again for this version
		t.Fatal(ff.runs)
	}
	if _, ok := m.Find(f); ok {
		t.Fatal("found")
	}
	left, _ := filepath.Glob(filepath.Join(m.Dir, "*"))
	if len(left) != 0 {
		t.Fatal(left)
	}
}
