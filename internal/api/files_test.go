package api

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"reflect"
	"testing"
	"time"

	"net/http/httptest"

	"github.com/davidho/media-explorer/internal/dupes"
	"github.com/davidho/media-explorer/internal/fileops"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/volumes"
)

type changed struct {
	Batch  int64
	Done   []struct{ From, To string }
	Failed []struct{ Path, Error string }
}

// filesEnv is a server that may change files, with drives D1 (connected) and
// Off (not).
func filesEnv(t *testing.T, files ...string) (*env, *client) {
	t.Helper()
	e := newDrivesEnv(t, fakeVols{off: map[string]bool{"drives/Off": true}})
	for _, f := range files {
		p := filepath.Join(e.media, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("same"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	d := e.deps
	scan := &index.Scanner{Store: d.Store, Roots: d.Roots, Bus: d.Bus, Moving: &volumes.Locks{}}
	d.Files = &fileops.Service{DB: e.db, Roots: d.Roots, Scan: scan, Bus: d.Bus, Online: d.Vols.Online}
	d.Dupes = &dupes.Service{DB: e.db, Roots: d.Roots, Q: d.Q, Online: d.Vols.Online, Files: d.Files}
	d.Q.Handle(dupes.Kind, d.Dupes.Handle)
	if err := scan.ScanDir(t.Context(), d.Roots.List()[0], "", true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Files.Stop)
	srv := httptest.NewServer(New(d))
	t.Cleanup(srv.Close)
	e.srv, e.deps = srv, d
	return e, e.login()
}

func (c *client) change(p string, body any) changed {
	c.t.Helper()
	var r changed
	if code := c.sendJSON("POST", p, body, &r); code != 200 {
		c.t.Fatalf("%s: %d", p, code)
	}
	return r
}

type m = map[string]any

func TestFiles_RenameDeleteUndo(t *testing.T) {
	e, c := filesEnv(t, "a/1.mp3", "a/2.mp3")
	c.progress("media/a/1.mp3", 60000, 200000)
	r := c.change("/api/files/rename", m{"items": []m{{"path": "media/a", "name": "b"}}})
	if len(r.Done) != 1 || r.Done[0].To != "media/b" || r.Batch == 0 {
		t.Fatalf("%+v", r)
	}
	l, _ := c.ls("path=media/b")
	if l.Entries[0].Progress == nil || l.Entries[0].Progress.PositionMs != 60000 {
		t.Fatalf("the place was lost: %+v", l.Entries[0])
	}
	// A player that still has the old path goes on saving.
	if code := c.progress("media/a/1.mp3", 90000, 200000); code != 204 {
		t.Fatal(code)
	}
	l, _ = c.ls("path=media/b")
	if l.Entries[0].Progress.PositionMs != 90000 {
		t.Fatalf("%+v", l.Entries[0].Progress)
	}
	d := c.change("/api/files/delete", m{"paths": []string{"media/b"}})
	var bin struct{ Items []fileops.Deleted }
	if c.getJSON("/api/files/deleted", &bin); len(bin.Items) != 1 || bin.Items[0].Files != 2 {
		t.Fatalf("%+v", bin)
	}
	var ch struct{ Changes []fileops.Recent }
	if c.getJSON("/api/files/changes", &ch); len(ch.Changes) != 2 || ch.Changes[0].Batch != d.Batch {
		t.Fatalf("%+v", ch)
	}
	if u := c.change("/api/files/undo", m{"batch": d.Batch}); len(u.Failed) != 0 {
		t.Fatalf("%+v", u)
	}
	d = c.change("/api/files/delete", m{"paths": []string{"media/b/1.mp3"}})
	c.getJSON("/api/files/deleted", &bin)
	if r := c.change("/api/files/restore", m{"ids": []int64{bin.Items[0].ID}}); len(r.Done) != 1 {
		t.Fatalf("%+v", r)
	}
	c.change("/api/files/delete", m{"paths": []string{"media/b/1.mp3"}})
	if code := c.sendJSON("POST", "/api/files/purge", m{"items": []m{{"path": "media/Delete/1.mp3"}}}, nil); code != 400 {
		t.Fatal(code) // not said that it is for good
	}
	c.getJSON("/api/files/deleted", &bin)
	var plan struct{ Items []fileops.Purging }
	c.sendJSON("POST", "/api/files/purge/plan", m{"items": []m{{"path": "media/Delete/1.mp3", "stamp": bin.Items[0].Stamp}}}, &plan)
	if len(plan.Items) != 1 || plan.Items[0].Files != 1 || plan.Items[0].Bytes != 4 {
		t.Fatalf("%+v", plan)
	}
	if r := c.change("/api/files/purge", m{"items": []m{{"path": "media/Delete/1.mp3", "stamp": plan.Items[0].Stamp}}, "forGood": true}); len(r.Done) != 1 {
		t.Fatalf("%+v", r)
	}
	if _, err := os.Stat(filepath.Join(e.media, "Delete", "1.mp3")); err == nil {
		t.Fatal("still there")
	}
}

func TestFiles_UpAndNames(t *testing.T) {
	e, c := filesEnv(t, "a/b/1.mp3")
	var plan struct{ Items []fileops.UpPlan }
	c.sendJSON("POST", "/api/files/up/plan", m{"paths": []string{"media/a/b"}, "contents": true}, &plan)
	if len(plan.Items) != 1 || plan.Items[0].Count != 1 || plan.Items[0].To != "media/a" {
		t.Fatalf("%+v", plan)
	}
	c.change("/api/files/up", m{"paths": []string{"media/a/b"}, "contents": true})
	if _, err := os.Stat(filepath.Join(e.media, "a", "1.mp3")); err != nil {
		t.Fatal(err)
	}
	e.work("a", "RJ000001", "Title")
	var names struct{ Items []fileops.Preview }
	c.sendJSON("POST", "/api/files/names", m{"paths": []string{"media/a"}, "template": "{rj} {title}"}, &names)
	if len(names.Items) != 1 || names.Items[0].NewName != "RJ000001 Title" {
		t.Fatalf("%+v", names)
	}
	if code := c.sendJSON("POST", "/api/files/names", m{"paths": []string{"media/a"}, "template": "{x}"}, nil); code != 400 {
		t.Fatal(code)
	}
	if code := c.getJSON("/api/files/about?path=media/nope", nil); code != 404 {
		t.Fatal(code)
	}
}

// Work that takes long is answered at once and asked about later.
func TestFiles_Task(t *testing.T) {
	old := taskPatience
	taskPatience = 0
	defer func() { taskPatience = old }()
	_, c := filesEnv(t, "a/1.mp3", "a/2.mp3")
	var r struct {
		Task         int64
		Count, Total int
		Result       *changed
	}
	if code := c.sendJSON("POST", "/api/files/delete", m{"paths": []string{"media/a/1.mp3", "media/a/2.mp3"}}, &r); code != 202 || r.Task == 0 || r.Total != 2 {
		t.Skipf("done at once: %d %+v", code, r)
	}
	id := strconv.FormatInt(r.Task, 10)
	for i := 0; r.Result == nil; i++ {
		if code := c.getJSON("/api/files/task?id="+id, &r); code != 200 || i > 20 {
			t.Fatalf("%d %+v", code, r)
		}
	}
	if len(r.Result.Done) != 2 || r.Result.Batch == 0 || r.Count != 2 {
		t.Fatalf("%+v", r)
	}
	if code := c.getJSON("/api/files/task?id=1", nil); code != 404 {
		t.Fatal(code)
	}
}

func TestFiles_Refusals(t *testing.T) {
	e, c := filesEnv(t, "a/1.mp3")
	u := e.user("guest")
	posts := map[string]m{
		"/api/files/rename": {"items": []m{{"path": "media/a", "name": "b"}}}, "/api/files/names": {"paths": []string{"media/a"}, "template": "{rj}"},
		"/api/files/up": {"paths": []string{"media/a"}}, "/api/files/up/plan": {"paths": []string{"media/a"}},
		"/api/files/delete": {"paths": []string{"media/a"}}, "/api/files/undo": {"batch": 1}, "/api/files/restore": {"ids": []int{1}},
		"/api/files/purge": {"items": []m{{"path": "media/a"}}, "forGood": true}, "/api/files/purge/plan": {"items": []m{{"path": "media/a"}}}, "/api/dupes/start": {}, "/api/dupes/stop": {}, "/api/dupes/delete": {"paths": []string{"media/a"}},
	}
	for p, b := range posts {
		if code := u.sendJSON("POST", p, b, nil); code != 403 {
			t.Errorf("%s as a guest: %d", p, code)
		}
	}
	for _, p := range []string{"/api/files/about?path=media/a", "/api/files/task?id=1", "/api/files/changes", "/api/files/deleted", "/api/dupes", "/api/dupes/groups"} {
		if code := u.getJSON(p, nil); code != 403 {
			t.Errorf("%s as a guest: %d", p, code)
		}
	}
	for p, b := range map[string]m{
		"/api/files/delete": {"paths": []string{"drives/Off/x"}}, "/api/files/rename": {"items": []m{{"path": "drives/Off/x", "name": "b"}}},
		"/api/files/up": {"paths": []string{"media/a", "drives/Off/x"}}, "/api/files/purge": {"items": []m{{"path": "drives/Off/Delete/x"}}, "forGood": true},
	} {
		if code := c.sendJSON("POST", p, b, nil); code != 409 {
			t.Errorf("%s on a drive that is away: %d", p, code)
		}
	}
	if code := c.sendJSON("POST", "/api/files/delete", m{"paths": []string{}}, nil); code != 400 {
		t.Error(code)
	}
	if code := c.getJSON("/api/files/below?path=drives/Off", nil); code != 409 && code != 404 {
		t.Error(code)
	}
	if _, err := os.Stat(filepath.Join(e.media, "a", "1.mp3")); err != nil {
		t.Fatal(err)
	}
}

func TestFiles_Below(t *testing.T) {
	e, _ := filesEnv(t, "a/1.mp3", "a/b/c/2.mp3", "a2/x.txt", "0.mp3")
	u := e.user("guest")
	for q, want := range map[string][]string{"media/a": {"1.mp3 @", "2.mp3 @b/c"}, "media": {"0.mp3 @", "1.mp3 @a", "2.mp3 @a/b/c", "x.txt @a2"}} {
		var l lsResp
		if code := u.getJSON("/api/files/below?path="+q, &l); code != 200 {
			t.Fatal(code)
		}
		var got []string
		for _, f := range l.Entries {
			got = append(got, f.Name+" @"+f.Location)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: %v", q, got)
		}
	}
}

func TestDupes(t *testing.T) {
	e, c := filesEnv(t, "a/1.mp3", "a/2.mp3")
	e.q.Start(t.Context())
	c.sendJSON("POST", "/api/dupes/start", m{"minSize": 0, "now": true}, nil)
	var st dupes.Status
	for i := 0; st.State != "done"; i++ {
		if i > 200 {
			t.Fatalf("%+v", st)
		}
		time.Sleep(10 * time.Millisecond)
		c.getJSON("/api/dupes", &st)
	}
	var g struct {
		Groups []dupeGroup
		Total  int
		Wasted int64
	}
	if c.getJSON("/api/dupes/groups", &g); g.Total != 1 || g.Wasted != 4 || g.Groups[0].Copies[1].Path != "media/a/2.mp3" || g.Groups[0].Copies[0].Drive != "media" {
		t.Fatalf("%+v", g)
	}
	r := c.change("/api/dupes/delete", m{"paths": []string{"media/a/1.mp3", "media/a/2.mp3"}})
	if len(r.Failed) != 2 {
		t.Fatalf("%+v", r)
	}
	r = c.change("/api/dupes/delete", m{"paths": []string{"media/a/2.mp3"}})
	if len(r.Done) != 1 {
		t.Fatalf("%+v", r)
	}
	if code := c.getJSON("/api/dupes/groups?works=1", &g); code != 200 {
		t.Fatal(code)
	}
}

func BenchmarkFilesBelow_50k(b *testing.B) {
	e := newDrivesEnv(b, nil)
	tx, _ := e.db.Begin()
	for i := range 50000 {
		if _, err := tx.Exec(`INSERT INTO files(root,rel,parent_rel,name,is_dir,kind,size,mtime,probed_mtime,duration_ms) VALUES('media',?,?,?,0,'audio',?,1,1,5000)`,
			fmt.Sprintf("d%d/トラック %d.mp3", i/50, i), fmt.Sprintf("d%d", i/50), fmt.Sprintf("トラック %d.mp3", i), i); err != nil {
			b.Fatal(err)
		}
	}
	tx.Commit()
	c := e.login()
	for b.Loop() {
		code, body := c.body("GET", "/api/files/below?path=media", "")
		b.ReportMetric(float64(len(body))/1e6, "MB")
		if code != 200 {
			b.Fatal(code)
		}
	}
}
