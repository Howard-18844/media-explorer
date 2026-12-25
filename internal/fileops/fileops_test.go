package fileops

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"sort"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/db"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/pathsafe"
	"github.com/davidho/media-explorer/internal/volumes"
)

type env struct {
	t   *testing.T
	dir string
	db  *sql.DB
	s   *Service
	off map[string]bool
}

// newEnv has a normal root M and a removable one R with the drives D1 and D2.
func newEnv(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	d, err := db.Open(filepath.Join(t.TempDir(), "me.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	e := &env{t: t, dir: dir, db: d, off: map[string]bool{}}
	for _, p := range []string{"M", "R/D1", "R/D2"} {
		if err := os.MkdirAll(filepath.Join(dir, p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	roots := pathsafe.New([]config.Root{{Name: "M", Path: filepath.Join(dir, "M")}, {Name: "R", Path: filepath.Join(dir, "R"), Removable: true}})
	scan := &index.Scanner{Store: index.Store{DB: d}, Roots: roots, Moving: &volumes.Locks{}}
	e.s = &Service{DB: d, Roots: roots, Scan: scan, Online: func(root, vol string) bool { return !e.off[root+"/"+vol] }}
	t.Cleanup(func() { e.s.Stop() })
	if _, err := d.Exec(`INSERT INTO users(id, username, pass_hash, is_admin, created_at) VALUES(1,'a','x',1,0),(2,'b','x',0,0);
		INSERT INTO playlists(id, user_id, name, updated_at) VALUES(1,1,'p',0);
		INSERT INTO tags(id, name) VALUES(1,'t');
		INSERT INTO libraries(id, name, type, position, created_at) VALUES(1,'l','mixed',0,0);
		CREATE TABLE later(id INTEGER PRIMARY KEY, root TEXT, rel TEXT, cover_root TEXT, cover_rel TEXT, clip_rel TEXT, src_path TEXT)`); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *env) abs(p string) string { return filepath.Join(e.dir, filepath.FromSlash(p)) }

func (e *env) write(paths ...string) {
	e.t.Helper()
	for _, p := range paths {
		if err := os.MkdirAll(filepath.Dir(e.abs(p)), 0o755); err != nil {
			e.t.Fatal(err)
		}
		if err := os.WriteFile(e.abs(p), []byte("bytes of "+p), 0o644); err != nil {
			e.t.Fatal(err)
		}
	}
}

func (e *env) scan() {
	e.t.Helper()
	if err := e.s.Scan.ScanAll(context.Background()); err != nil {
		e.t.Fatal(err)
	}
}

// mark stores something in every table about the client path p.
func (e *env) mark(p string) {
	e.t.Helper()
	root, rel, _ := strings.Cut(p, "/")
	for _, q := range []string{
		`INSERT INTO watched VALUES(1,?1,?2,1)`, `INSERT INTO favorites VALUES(1,?1,?2,1)`, `INSERT INTO ratings VALUES(2,?1,?2,4)`,
		`INSERT INTO watch_progress VALUES(1,?1,?2,5,6,7)`, `INSERT INTO play_history VALUES(1,?1,?2,8,1)`,
		`INSERT INTO file_tags VALUES(?1,?2,1)`, `INSERT INTO playlist_items VALUES(1,?1,?2,1)`, `INSERT INTO library_folders VALUES(1,?1,?2)`,
		`INSERT INTO works(root, rel, state, code, title, checked_at) VALUES(?1,?2,'ok','RJ1','T',1)`,
		`INSERT INTO work_terms(root, rel, kind, name) VALUES(?1,?2,'maker','C')`, `INSERT INTO work_guesses VALUES(?1,?2,'[]',1)`,
		`INSERT INTO file_hashes(root, rel, size, mtime, full) VALUES(?1,?2,1,1,'f')`,
		`INSERT INTO later(root, rel, cover_root, cover_rel, clip_rel, src_path) VALUES(?1,?2,?1,?2,?2,?1||'/'||?2)`,
	} {
		if _, err := e.db.Exec(q, root, rel); err != nil {
			e.t.Fatalf("%s: %v", q, err)
		}
	}
}

// marks lists what is stored about each path: "table path".
func (e *env) marks() []string {
	e.t.Helper()
	out := []string{}
	for _, c := range [][3]string{{"watched", "root", "rel"}, {"favorites", "root", "rel"}, {"ratings", "root", "rel"}, {"watch_progress", "root", "rel"},
		{"play_history", "root", "rel"}, {"file_tags", "root", "rel"}, {"playlist_items", "root", "rel"}, {"library_folders", "root", "rel"},
		{"works", "root", "rel"}, {"work_terms", "root", "rel"}, {"work_guesses", "root", "rel"}, {"file_hashes", "root", "rel"},
		{"later", "root", "rel"}, {"later", "cover_root", "cover_rel"}, {"later", "root", "clip_rel"}} {
		out = append(out, e.strs(`SELECT '`+c[0]+"."+c[2]+` ' || `+c[1]+` || '/' || `+c[2]+` FROM `+c[0])...)
	}
	out = append(out, e.strs(`SELECT 'later.src_path ' || src_path FROM later`)...)
	sort.Strings(out)
	return out
}

func (e *env) strs(q string, args ...any) []string {
	e.t.Helper()
	rows, err := e.db.Query(q, args...)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			e.t.Fatal(err)
		}
		out = append(out, s)
	}
	return out
}

// disk lists every file and empty folder with its content.
func (e *env) disk() []string {
	out := []string{}
	filepath.WalkDir(e.dir, func(p string, d fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(e.dir, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			out = append(out, rel+"/")
		} else if d.Name() != volumes.TrashMark {
			b, _ := os.ReadFile(p)
			out = append(out, rel+"="+string(b))
		}
		return nil
	})
	return out
}

// index lists the index without the times of folders, which change with what
// is in them.
func (e *env) index() []string {
	return e.strs(`SELECT root || '/' || rel || ' <' || parent_rel || ' ' || name || ' ' || kind || ' ' || size || ' ' || COALESCE(duration_ms,0) || ' ' || added_at || ' ' || iif(is_dir,0,mtime) || ' ' ||
		COALESCE((SELECT group_concat(rowid) IS NOT NULL FROM files_fts WHERE files_fts.rowid=files.id),0) FROM files ORDER BY root, rel`)
}

type state struct{ disk, index, marks, open []string }

func (e *env) state() state {
	return state{e.disk(), e.index(), e.marks(), e.strs(`SELECT id || state FROM file_ops WHERE state='started'`)}
}

func (e *env) same(what string, want, got any) {
	e.t.Helper()
	if !reflect.DeepEqual(want, got) {
		e.t.Fatalf("%s\nwant %v\n got %v", what, want, got)
	}
}

// drop takes away a Delete folder that has nothing left in it.
func (e *env) drop(p string) {
	e.t.Helper()
	os.Remove(e.abs(p + "/" + volumes.TrashMark))
	if err := os.Remove(e.abs(p)); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) ok(r *Result) *Result {
	e.t.Helper()
	e.s.bg.Wait() // what goes on after the answer
	if len(r.Failed) > 0 {
		e.t.Fatalf("failed: %+v", r.Failed)
	}
	return r
}

func (e *env) refused(r *Result, part string) {
	e.t.Helper()
	if len(r.Failed) == 0 || !strings.Contains(r.Failed[0].Error, part) {
		e.t.Fatalf("want a refusal with %q, got %+v (done %+v)", part, r.Failed, r.Done)
	}
}

func (e *env) exists(p string, want bool) {
	e.t.Helper()
	_, err := os.Lstat(e.abs(p))
	if (err == nil) != want {
		e.t.Fatalf("%s: exists %v, want %v", p, err == nil, want)
	}
}

// swap says what marks become when a path changes.
func swap(list []string, from, to string) []string {
	out := []string{}
	for _, m := range list {
		t, p, _ := strings.Cut(m, " ")
		if p == from || strings.HasPrefix(p, from+"/") {
			p = to + p[len(from):]
		}
		out = append(out, t+" "+p)
	}
	sort.Strings(out)
	return out
}

var ctx = context.Background()

func library(t *testing.T) *env {
	e := newEnv(t)
	e.write("M/作品/音声/01 はじめに.mp3", "M/作品/音声/02.mp3", "M/作品/cover.jpg", "M/作品/.hidden", "M/作品2/x.mp3", "M/Film.mkv", "M/Film.en.srt", "M/Film 2.srt",
		"R/D1/a/b/c.mp3", "R/D1/a/d.mp3", "R/D2/a/e.mp3")
	e.scan()
	for _, p := range []string{"M/作品", "M/作品/音声", "M/作品/音声/01 はじめに.mp3", "M/作品2/x.mp3", "M/Film.mkv", "R/D1/a", "R/D1/a/b/c.mp3"} {
		e.mark(p)
	}
	if _, err := e.db.Exec(`UPDATE files SET duration_ms=id*1000, probed_mtime=mtime, added_at=id WHERE is_dir=0`); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestRenameFolder_TakesEverythingAlong_AndUndo(t *testing.T) {
	e := library(t)
	before := e.state()
	ids := e.strs(`SELECT id FROM files ORDER BY id`)
	r := e.ok(e.s.Rename(ctx, []NewName{{"M/作品", "新しい名前"}}, false))
	e.same("marks", swap(before.marks, "M/作品", "M/新しい名前"), e.marks())
	e.same("ids", ids, e.strs(`SELECT id FROM files ORDER BY id`))
	e.same("parents", []string{"新しい名前/音声"}, e.strs(`SELECT DISTINCT parent_rel FROM files WHERE name LIKE '01%'`))
	e.exists("M/新しい名前/.hidden", true)
	e.exists("M/作品", false)
	after := e.index()
	e.scan()
	e.same("a scan finds nothing to change", after, e.index())
	if got := e.strs(`SELECT name FROM first_names`); !reflect.DeepEqual(got, []string{"作品"}) {
		t.Fatal(got)
	}
	if p, ok := e.s.Follow("M", "作品/音声/02.mp3"); !ok || p != "新しい名前/音声/02.mp3" {
		t.Fatal(p, ok)
	}
	e.ok(e.s.Undo(ctx, r.Batch))
	e.same("undone", before, e.state())
	e.same("no first name left", []string{}, e.strs(`SELECT name FROM first_names`))
	e.refused(e.s.Undo(ctx, r.Batch), "no longer be undone")
}

func TestRename_LoopsFollow(t *testing.T) {
	e := library(t)
	put := func(name, v string) {
		if _, err := e.db.Exec(`INSERT INTO users(username, pass_hash, is_admin, created_at) VALUES(?,'x',0,0)`, name); err != nil {
			t.Fatal(err)
		}
		if _, err := e.db.Exec(`INSERT INTO user_settings(user_id, key, value) SELECT id, 'sound', ? FROM users WHERE username=?`, v, name); err != nil {
			t.Fatal(err)
		}
	}
	put("l1", `{"volumeCap":80,"loops":{"M/作品2/x.mp3":{"a":1,"b":2,"on":true},"M/作品/音声/02.mp3":{"a":3.5,"b":4,"on":false},"M/作品":7}}`)
	put("l2", `not json`)
	put("l3", `{"volumeCap":50}`)
	put("l4", `{"loops":"odd"}`)
	r := e.ok(e.s.Rename(ctx, []NewName{{"M/作品", "neu"}}, false))
	all := `SELECT s.value FROM user_settings s JOIN users u ON u.id=s.user_id WHERE s.key='sound' AND u.username LIKE 'l_' ORDER BY u.username`
	e.same("loops", []string{`{"volumeCap":80,"loops":{"M/作品2/x.mp3":{"a":1,"b":2,"on":true},"M/neu/音声/02.mp3":{"a":3.5,"b":4,"on":false}}}`,
		`not json`, `{"volumeCap":50}`, `{"loops":"odd"}`}, e.strs(all))
	e.ok(e.s.Undo(ctx, r.Batch))
	if got := e.strs(all)[0]; !strings.Contains(got, `"M/作品/音声/02.mp3":{"a":3.5`) {
		t.Fatal(got)
	}
}

func TestRename_File_Beside_Kind_Work(t *testing.T) {
	e := library(t)
	a, err := e.s.About("M/Film.mkv")
	if err != nil || !reflect.DeepEqual(a.Beside, []string{"Film.en.srt"}) {
		t.Fatal(a, err)
	}
	e.ok(e.s.Rename(ctx, []NewName{{"M/Film.mkv", "Kino.mkv"}}, true))
	e.exists("M/Kino.en.srt", true)
	e.exists("M/Film 2.srt", true)
	// Another extension: another kind, to be looked at again.
	e.ok(e.s.Rename(ctx, []NewName{{"M/Kino.mkv", "Kino.txt"}}, false))
	e.same("kind", []string{"other"}, e.strs(`SELECT kind FROM files WHERE name='Kino.txt' AND probed_mtime IS NULL AND duration_ms IS NULL`))
	// A folder not recognised before is tried again under its new name.
	e.db.Exec(`INSERT INTO works(root, rel, state, checked_at) VALUES('M','作品2','none',1)`)
	e.ok(e.s.Rename(ctx, []NewName{{"M/作品2", "RJ123456"}}, false))
	e.same("work", []string{}, e.strs(`SELECT rel FROM works WHERE state='none'`))
}

func TestRename_Refusals(t *testing.T) {
	e := library(t)
	before := e.state()
	for _, c := range []struct{ path, name, why string }{
		{"M/Film.mkv", "", "Type a name"}, {"M/Film.mkv", "a/b", "/"}, {"M/Film.mkv", "..", "/"}, {"M/Film.mkv", ".x", "dot"}, {"M/Film.mkv", "a:b", "contain"},
		{"M/Film.mkv", "a.", "end with"}, {"M/Film.mkv", "nul.mkv", "Windows"}, {"M/Film.mkv", strings.Repeat("長", 256), "too long"},
		{"M/Film.mkv", "Film.en.srt", "already has"}, {"M/作品", "作品2", "already has"}, {"M/作品", "delete", "deleted files"}, {"M/作品", "x.trickplay", "hidden"},
		{"M/Film.mkv", "a\nb", "control"}, {"M", "x", "drive"}, {"R/D1", "x", "drive"}, {"M/nope", "x", "no longer"}, {"M/../x", "y", "outside"}, {"Z/x", "y", "outside"},
	} {
		e.refused(e.s.Rename(ctx, []NewName{{c.path, c.name}}, false), c.why)
	}
	e.same("nothing changed", before, e.state())
	e.off["R/D1"] = true
	e.refused(e.s.Rename(ctx, []NewName{{"R/D1/a", "z"}}, false), "not connected")
	e.refused(e.s.Delete(ctx, []string{"R/D1/a"}), "not connected")
}

func TestRename_CaseOnly(t *testing.T) {
	e := library(t)
	before := e.state()
	r := e.ok(e.s.Rename(ctx, []NewName{{"M/Film.mkv", "FILM.mkv"}, {"R/D1/a", "A"}}, false))
	d, err := e.s.open(e.s.Roots.List()[0], "")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if there, _ := listed(d, "FILM.mkv"); !there {
		t.Fatal(e.disk())
	}
	e.same("marks", swap(swap(before.marks, "M/Film.mkv", "M/FILM.mkv"), "R/D1/a", "R/D1/A"), e.marks())
	n := e.index()
	e.scan()
	e.same("scan", n, e.index())
	e.ok(e.s.Undo(ctx, r.Batch))
	e.same("undone", before, e.state())
}

// What is left in the tables of a file that has gone stays, unless the moved
// one says otherwise; the terms of a work never mix.
func TestRename_OntoWhatIsLeftOfAnother(t *testing.T) {
	e := library(t)
	e.mark("M/gone")
	e.db.Exec(`UPDATE works SET title='old' WHERE rel='gone'`)
	e.db.Exec(`UPDATE work_terms SET name='old' WHERE rel='gone'`)
	e.db.Exec(`INSERT INTO favorites VALUES(2,'M','gone',1)`)
	e.ok(e.s.Rename(ctx, []NewName{{"M/作品", "gone"}}, false))
	e.same("work", []string{"T C"}, e.strs(`SELECT w.title || ' ' || t.name FROM works w JOIN work_terms t ON t.root=w.root AND t.rel=w.rel WHERE w.rel='gone'`))
	e.same("favourites", []string{"1", "2"}, e.strs(`SELECT user_id FROM favorites WHERE rel='gone' ORDER BY 1`))
}

func testMove(a, b string) error {
	x, err := os.OpenRoot(filepath.Dir(a))
	if err != nil {
		return err
	}
	defer x.Close()
	y, err := os.OpenRoot(filepath.Dir(b))
	if err != nil {
		return err
	}
	defer y.Close()
	return moveIn(&dir{x, filepath.Dir(a)}, filepath.Base(a), &dir{y, filepath.Dir(b)}, filepath.Base(b))
}

// purge removes what the list shows at these paths now.
func (e *env) purge(paths ...string) *Result {
	list, _ := e.s.Trash()
	var items []Doomed
	for _, p := range paths {
		d := Doomed{Path: p}
		for _, t := range list {
			if t.Path == p {
				d.Stamp = t.Stamp
			}
		}
		items = append(items, d)
	}
	for i, p := range e.s.PlanPurge(items) {
		if p.Error == "" {
			items[i] = p.Doomed
		}
	}
	return e.s.Purge(ctx, items)
}

// A list read earlier must not remove something else that has the name now.
func TestPurge_OnlyWhatWasListed(t *testing.T) {
	e := library(t)
	e.ok(e.s.Delete(ctx, []string{"M/Film.mkv"}))
	list, err := e.s.Trash()
	if err != nil || len(list) != 1 || list[0].Stamp == "" {
		t.Fatalf("%+v %v", list, err)
	}
	old := []Doomed{{list[0].Path, list[0].Stamp}}
	e.ok(e.s.Restore(ctx, []int64{list[0].ID}))
	os.WriteFile(e.abs("M/Film.mkv"), []byte("something else now"), 0o644)
	e.scan()
	e.ok(e.s.Delete(ctx, []string{"M/Film.mkv"}))
	if p := e.s.PlanPurge(old); !strings.Contains(p[0].Error, "has changed") {
		t.Fatalf("%+v", p)
	}
	e.refused(e.s.Purge(ctx, old), "has changed")
	e.refused(e.s.Purge(ctx, []Doomed{{Path: "M/Delete/Film.mkv"}}), "has changed")
	e.exists("M/Delete/Film.mkv", true)
	e.write("M/Delete/foreign.txt")
	e.refused(e.purge("M/Delete/foreign.txt"), "Only what this app put")
	e.exists("M/Delete/foreign.txt", true)
	e.ok(e.purge("M/Delete/Film.mkv"))
	e.exists("M/Delete/Film.mkv", false)
}

func TestDelete_Restore_Purge(t *testing.T) {
	e := library(t)
	before := e.state()
	r := e.ok(e.s.Delete(ctx, []string{"M/作品", "M/作品/音声/02.mp3", "R/D1/a/b", "M/Film.mkv"}))
	if len(r.Done) != 3 { // the song goes with its folder
		t.Fatalf("%+v", r.Done)
	}
	e.exists("M/Delete/作品/.hidden", true)
	e.exists("R/D1/Delete/b/c.mp3", true)
	e.exists("R/Delete", false)
	e.same("marks went along", swap(swap(swap(before.marks, "M/作品", "M/Delete/作品"), "M/Film.mkv", "M/Delete/Film.mkv"), "R/D1/a/b", "R/D1/Delete/b"), e.marks())
	e.scan()
	e.same("not indexed", []string{}, e.strs(`SELECT rel FROM files WHERE rel LIKE '%Delete%' OR rel LIKE '%作品/%'`))

	// The same name once more gets a number, and somebody else's file is shown.
	e.write("M/Film.mkv", "M/Delete/foreign.txt")
	e.scan()
	e.ok(e.s.Delete(ctx, []string{"M/Film.mkv"}))
	e.exists("M/Delete/Film (2).mkv", true)
	list, err := e.s.Trash()
	if err != nil || len(list) != 5 {
		t.Fatalf("%+v %v", list, err)
	}
	byPath := map[string]Deleted{}
	for _, d := range list {
		byPath[d.Path] = d
	}
	if d := byPath["M/Delete/作品"]; d.From != "M" || d.Files != 3 || !d.Dir || d.Size == 0 || d.Kind != "dir" {
		t.Fatalf("%+v", d)
	}
	if d := byPath["M/Delete/foreign.txt"]; d.ID != 0 || d.From != "" {
		t.Fatalf("%+v", d)
	}
	second := byPath["M/Delete/Film (2).mkv"]
	if second.Name != "Film.mkv" {
		t.Fatalf("%+v", second)
	}
	p := e.purge("M/Delete/Film (2).mkv")
	os.Remove(e.abs("M/Delete/foreign.txt"))
	e.ok(p)
	e.exists("M/Delete/Film (2).mkv", false)
	for _, bad := range []string{"M/Film 2.srt", "M/Delete", "M", "M/Delete/作品/cover.jpg", "R/D1", "R/D1/Delete", "R/D1/a", "M/Delete/../Film 2.srt"} {
		e.refused(e.purge(bad), "Only what this app put")
	}
	e.ok(e.s.Undo(ctx, r.Batch))
	e.drop("M/Delete")
	e.drop("R/D1/Delete")
	e.scan()
	e.same("as before", before, e.state())
}

func TestRestore_TakenName_MissingFolder_RenamedFolder(t *testing.T) {
	e := library(t)
	e.ok(e.s.Delete(ctx, []string{"M/Film.mkv"}))
	e.write("M/Film.mkv")
	e.scan()
	id := func(name string) int64 {
		list, _ := e.s.Trash()
		for _, d := range list {
			if d.Name == name {
				return d.ID
			}
		}
		t.Fatal("not in Delete: ", name)
		return 0
	}
	r := e.ok(e.s.Restore(ctx, []int64{id("Film.mkv")}))
	e.exists("M/Film (2).mkv", true)
	if !strings.Contains(r.Note, "Film (2).mkv") {
		t.Fatal(r.Note)
	}
	e.ok(e.s.Undo(ctx, r.Batch)) // back into Delete
	e.exists("M/Film (2).mkv", false)
	e.refused(e.s.Restore(ctx, []int64{999}), "no longer")

	// Its folder was renamed meanwhile: it goes there.
	e.ok(e.s.Delete(ctx, []string{"M/作品/音声/02.mp3"}))
	e.ok(e.s.Rename(ctx, []NewName{{"M/作品", "neu"}}, false))
	e.ok(e.s.Restore(ctx, []int64{id("02.mp3")}))
	e.exists("M/neu/音声/02.mp3", true)

	// Its folder was deleted after it: the folder is made again.
	e.ok(e.s.Delete(ctx, []string{"R/D1/a/b/c.mp3"}))
	e.ok(e.s.Delete(ctx, []string{"R/D1/a"}))
	e.ok(e.s.Restore(ctx, []int64{id("c.mp3")}))
	e.exists("R/D1/a/b/c.mp3", true)
	e.same("indexed with its folders", []string{"D1/a", "D1/a/b", "D1/a/b/c.mp3"}, e.strs(`SELECT rel FROM files WHERE rel LIKE 'D1/a%' ORDER BY rel`))
	e.ok(e.s.Restore(ctx, []int64{id("a")})) // the name is taken now
	e.exists("R/D1/a (2)/d.mp3", true)
}

func TestMoveUp(t *testing.T) {
	e := library(t)
	before := e.state()
	pl := e.s.PlanUp([]string{"M/作品/音声", "M/作品"}, false)
	if len(pl) != 1 || pl[0].Error == "" { // 音声 is inside 作品; 作品 is at the top
		t.Fatalf("%+v", pl)
	}
	pl = e.s.PlanUp([]string{"M/作品/音声"}, false)
	if pl[0].To != "M" || pl[0].NewName != "" || pl[0].Error != "" {
		t.Fatalf("%+v", pl)
	}
	r := e.ok(e.s.MoveUp(ctx, []string{"M/作品/音声"}, false))
	e.exists("M/音声/02.mp3", true)
	e.same("marks", swap(before.marks, "M/作品/音声", "M/音声"), e.marks())
	e.ok(e.s.Undo(ctx, r.Batch))
	e.same("undone", before, e.state())

	// Contents, hidden files too; a taken name gets a number.
	e.write("M/cover.jpg")
	e.scan()
	before = e.state()
	pl = e.s.PlanUp([]string{"M/作品"}, true)
	if pl[0].Count != 3 || len(pl[0].Renamed) != 1 || pl[0].Renamed[0].Name != "cover (2).jpg" {
		t.Fatalf("%+v", pl)
	}
	r = e.ok(e.s.MoveUp(ctx, []string{"M/作品"}, true))
	for _, p := range []string{"M/音声/02.mp3", "M/.hidden", "M/cover (2).jpg", "M/Delete/作品"} {
		e.exists(p, true)
	}
	n := e.index()
	e.scan()
	e.same("scan", n, e.index())
	e.ok(e.s.Undo(ctx, r.Batch))
	e.drop("M/Delete")
	e.same("undone", before, e.state())
}

func TestMoveUp_FolderInItsNamesake(t *testing.T) {
	e := newEnv(t)
	e.write("M/k/X/X/1.mp3", "M/k/X/2.mp3")
	e.scan()
	e.mark("M/k/X/X/1.mp3")
	before := e.state()
	r := e.ok(e.s.MoveUp(ctx, []string{"M/k/X"}, true))
	e.exists("M/k/X/1.mp3", true)
	e.exists("M/k/2.mp3", true)
	e.same("marks", swap(before.marks, "M/k/X/X", "M/k/X"), e.marks())
	e.ok(e.s.Undo(ctx, r.Batch))
	e.drop("M/Delete")
	e.same("undone", before, e.state())
}

// Whatever fails in the middle, disk and database are as they were.
func TestFailureInTheMiddle(t *testing.T) {
	acts := map[string]func(e *env) *Result{
		"rename":  func(e *env) *Result { return e.s.Rename(ctx, []NewName{{"M/作品", "neu"}}, false) },
		"delete":  func(e *env) *Result { return e.s.Delete(ctx, []string{"M/作品"}) },
		"move up": func(e *env) *Result { return e.s.MoveUp(ctx, []string{"M/作品/音声"}, false) },
	}
	for name, act := range acts {
		t.Run(name, func(t *testing.T) {
			e := library(t)
			os.Mkdir(e.abs("M/Delete"), 0o755) // made on the way; stays
			before := e.state()
			e.s.move = func(string, string) error { return syscall.EROFS }
			e.refused(act(e), map[bool]string{true: "refused", false: "read-only"}[runtime.GOOS == "windows"])
			e.same("the disk refused", before, e.state())

			e.s.move = nil
			e.s.commit = func(tx *sql.Tx) error { return errors.New("disk full") }
			e.refused(act(e), "nothing was changed")
			e.same("the database refused", before, e.state())

			e.db.Exec(`CREATE TRIGGER no BEFORE UPDATE ON ratings BEGIN SELECT RAISE(ABORT, 'no'); END`)
			e.s.commit = nil
			e.refused(act(e), "nothing was changed")
			e.same("half way through the tables", before, e.state())
			e.db.Exec(`DROP TRIGGER no`)
			e.ok(act(e))
		})
	}
}

// The program ends between the disk and the database, or before the disk.
func TestCrash_Recover(t *testing.T) {
	type crash struct{}
	run := func(e *env, act func()) {
		defer func() {
			if r := recover(); r != nil {
				if _, ok := r.(crash); !ok {
					panic(r)
				}
			}
		}()
		act()
	}
	acts := map[string]func(e *env) *Result{
		"rename":    func(e *env) *Result { return e.s.Rename(ctx, []NewName{{"M/作品", "neu"}}, false) },
		"case only": func(e *env) *Result { return e.s.Rename(ctx, []NewName{{"M/Film.mkv", "FILM.mkv"}}, false) },
		"delete":    func(e *env) *Result { return e.s.Delete(ctx, []string{"M/作品"}) },
		"move up":   func(e *env) *Result { return e.s.MoveUp(ctx, []string{"M/作品/音声"}, false) },
	}
	for name, act := range acts {
		for _, late := range []bool{true, false} {
			t.Run(fmt.Sprint(name, " after the disk: ", late), func(t *testing.T) {
				want := library(t)
				e := library(t)
				if name == "delete" {
					os.Mkdir(want.abs("M/Delete"), 0o755)
					os.Mkdir(e.abs("M/Delete"), 0o755)
				}
				before := e.state()
				if late {
					want.ok(act(want))
					e.s.commit = func(*sql.Tx) error { panic(crash{}) }
				} else {
					e.s.move = func(string, string) error { panic(crash{}) }
				}
				run(e, func() { act(e) })
				if got := e.strs(`SELECT state FROM file_ops`); !reflect.DeepEqual(got, []string{"started"}) {
					t.Fatal(got)
				}
				// Started again, with a scan right after.
				e.s = &Service{DB: e.db, Roots: e.s.Roots, Scan: &index.Scanner{Store: index.Store{DB: e.db}, Roots: e.s.Roots, Moving: &volumes.Locks{}}, Online: e.s.Online}
				e.off["M/"] = true
				e.s.Recover()
				e.same("waits for its drive", []string{"started"}, e.strs(`SELECT state FROM file_ops`))
				e.off["M/"] = false
				e.s.Recover()
				e.scan()
				e.same("nothing open", []string{}, e.state().open)
				if late {
					want.scan()
					e.same("disk", want.disk(), e.disk())
					e.same("marks", want.marks(), e.marks())
					e.same("index", want.strs(`SELECT rel || kind || COALESCE(duration_ms,0) FROM files ORDER BY rel`), e.strs(`SELECT rel || kind || COALESCE(duration_ms,0) FROM files ORDER BY rel`))
					return
				}
				e.same("as before", before, e.state())
			})
		}
	}
}

// Of a crash at the moment something new took one of the places.
func TestRecover_BothThere(t *testing.T) {
	for _, made := range []bool{true, false} {
		e := library(t)
		fi, _ := os.Stat(e.abs("M/Film.mkv"))
		e.db.Exec(`INSERT INTO file_ops(batch, kind, root, from_rel, to_rel, is_dir, size, mtime, state, at) VALUES(1,'rename','M','Film.mkv','Neu.mkv',0,?,?,'started',?)`,
			fi.Size(), fi.ModTime().UnixMilli(), time.Now().UnixMilli())
		if made {
			os.Rename(e.abs("M/Film.mkv"), e.abs("M/Neu.mkv"))
			os.WriteFile(e.abs("M/Film.mkv"), []byte("something new"), 0o644)
		} else {
			os.WriteFile(e.abs("M/Neu.mkv"), []byte("something new"), 0o644)
		}
		e.s.Recover()
		want := map[bool]string{true: "Neu.mkv", false: "Film.mkv"}[made]
		e.same("rating", []string{want}, e.strs(`SELECT rel FROM ratings WHERE rel IN ('Neu.mkv','Film.mkv')`))
	}
}

func TestLinksAndKeptFolders(t *testing.T) {
	e := library(t)
	outside := t.TempDir()
	os.WriteFile(filepath.Join(outside, "keep.txt"), []byte("x"), 0o644)
	if err := os.Symlink(outside, e.abs("M/作品/link")); err != nil {
		t.Skip("no links here: ", err)
	}
	e.ok(e.s.Delete(ctx, []string{"M/作品"}))
	e.ok(e.purge("M/Delete/作品"))
	if _, err := os.Stat(filepath.Join(outside, "keep.txt")); err != nil {
		t.Fatal("removing followed a link")
	}
	os.Symlink(outside, e.abs("R/D2/Delete"))
	e.ok(e.s.Delete(ctx, []string{"R/D2/a/e.mp3"})) // not through the link
	e.exists("R/D2/Delete (Media Explorer)/e.mp3", true)
	os.Symlink("x.mp3", e.abs("M/作品2/rel.mp3"))
	e.scan()
	e.refused(e.s.MoveUp(ctx, []string{"M/作品2/rel.mp3"}, false), "link")
	e.s.Keep = []string{e.abs("R/D1/a/b")}
	e.refused(e.s.Delete(ctx, []string{"R/D1/a"}), "itself works from")
}

func TestHardLinkIsAnotherFile(t *testing.T) {
	e := library(t)
	if err := os.Link(e.abs("M/Film.mkv"), e.abs("M/film2.mkv")); err != nil {
		t.Skip(err)
	}
	e.scan()
	e.refused(e.s.Rename(ctx, []NewName{{"M/Film.mkv", "film2.mkv"}}, false), "already has")
}

// With the real watcher running, a folder with watched folders below moves,
// keeps its rows and is watched under its new name.
func TestWithWatcher(t *testing.T) {
	e := library(t)
	w := index.NewWatcher(e.s.Scan, 50*time.Millisecond, 20*time.Millisecond, time.Hour, nil)
	c, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { w.Run(c); close(done) }()
	defer func() { stop(); <-done }()
	time.Sleep(200 * time.Millisecond)
	e.s.Watch = w
	ids := e.strs(`SELECT id FROM files ORDER BY id`)
	r := e.ok(e.s.Rename(ctx, []NewName{{"M/作品", "neu"}}, false))
	time.Sleep(300 * time.Millisecond)
	e.same("ids", ids, e.strs(`SELECT id FROM files ORDER BY id`))
	e.write("M/neu/音声/03.mp3")
	for i := 0; len(e.strs(`SELECT rel FROM files WHERE rel='neu/音声/03.mp3'`)) == 0; i++ {
		if i > 100 {
			t.Fatal("not watched under its new name")
		}
		time.Sleep(50 * time.Millisecond)
	}
	e.ok(e.s.Undo(ctx, r.Batch))
	d := e.ok(e.s.Delete(ctx, []string{"M/作品"}))
	e.write("M/Delete/作品/more.mp3")
	time.Sleep(300 * time.Millisecond)
	e.same("Delete is not indexed", []string{}, e.strs(`SELECT rel FROM files WHERE rel LIKE 'Delete%' OR rel LIKE '作品/%'`))
	e.ok(e.s.Undo(ctx, d.Batch))
	time.Sleep(300 * time.Millisecond)
	e.same("back with what was added", []string{"作品/more.mp3"}, e.strs(`SELECT rel FROM files WHERE name='more.mp3'`))
}

// Scans going on all the while neither lose nor double a row.
func TestScansMeanwhile(t *testing.T) {
	e := library(t)
	before := e.state()
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
				e.s.Scan.ScanAll(ctx)
			}
		}
	}()
	for range 15 {
		r := e.ok(e.s.Rename(ctx, []NewName{{"M/作品", "neu"}}, false))
		e.ok(e.s.Undo(ctx, r.Batch))
		r = e.ok(e.s.Delete(ctx, []string{"M/作品"}))
		e.ok(e.s.Undo(ctx, r.Batch))
	}
	close(stop)
	<-done
	e.drop("M/Delete")
	e.scan()
	e.same("as before", before, e.state())
}

// Undoing an old change never puts anything inside a deleted folder.
func TestUndo_IntoADeletedFolder(t *testing.T) {
	e := library(t)
	up := e.ok(e.s.MoveUp(ctx, []string{"M/作品/音声"}, false))
	del := e.ok(e.s.Delete(ctx, []string{"M/作品"}))
	e.refused(e.s.Undo(ctx, up.Batch), "is in Delete")
	e.exists("M/音声/02.mp3", true)
	e.ok(e.s.Undo(ctx, del.Batch))
	e.ok(e.s.Undo(ctx, up.Batch))

	// The folder can't come back (its name is taken): what was in it stays.
	up = e.ok(e.s.MoveUp(ctx, []string{"R/D1/a"}, true))
	e.write("R/D1/a/other.mp3")
	r := e.s.Undo(ctx, up.Batch)
	if len(r.Failed) != 3 || len(r.Done) != 0 {
		t.Fatalf("%+v", r)
	}
	e.exists("R/D1/b/c.mp3", true)
}

// A drive that went away leaves an empty folder: nothing is made in it, and
// the index keeps its rows.
func TestUndo_DriveGone(t *testing.T) {
	e := library(t)
	r := e.ok(e.s.Delete(ctx, []string{"R/D1/a/b"}))
	rows := e.index()
	os.Rename(e.abs("R/D1"), e.abs("away"))
	os.Mkdir(e.abs("R/D1"), 0o755)
	if u := e.s.Undo(ctx, r.Batch); len(u.Failed) != 1 {
		t.Fatalf("%+v", u)
	}
	if left, _ := os.ReadDir(e.abs("R/D1")); len(left) != 0 {
		t.Fatal(left)
	}
	e.same("index", rows, e.index())
}

func TestRecover_DriveGone(t *testing.T) {
	e := library(t)
	e.s.commit = func(*sql.Tx) error { return errors.New("x") }
	n := 0
	e.s.move = func(a, b string) error { // done, but can't be put back
		if n++; n > 1 {
			return syscall.EACCES
		}
		return testMove(a, b)
	}
	e.s.Rename(ctx, []NewName{{"R/D1/a", "neu"}}, false)
	e.s.commit, e.s.move = nil, nil
	os.Rename(e.abs("R/D1"), e.abs("away"))
	os.Mkdir(e.abs("R/D1"), 0o755)
	e.s.Recover()
	e.same("waits", []string{"started"}, e.strs(`SELECT state FROM file_ops`))
	os.Remove(e.abs("R/D1"))
	os.Rename(e.abs("away"), e.abs("R/D1"))
	e.s.Recover()
	e.same("rating moved", []string{"D1/neu", "D1/neu/b/c.mp3"}, e.strs(`SELECT rel FROM ratings WHERE rel LIKE 'D1/%' ORDER BY rel`))
}

// The error came although the drive had done it.
func TestRename_DoneInSpiteOfAnError(t *testing.T) {
	e := library(t)
	before := e.marks()
	e.s.move = func(a, b string) error { testMove(a, b); return syscall.EIO }
	e.ok(e.s.Rename(ctx, []NewName{{"M/作品", "neu"}}, false))
	e.same("marks", swap(before, "M/作品", "M/neu"), e.marks())
}

func TestUndo_NotAnotherOfThatName(t *testing.T) {
	e := library(t)
	e.write("M/作品2/Film.mkv")
	e.scan()
	first := e.ok(e.s.Delete(ctx, []string{"M/Film.mkv"}))
	os.Remove(e.abs("M/Delete/Film.mkv"))
	e.ok(e.s.Delete(ctx, []string{"M/作品2/Film.mkv"}))
	e.refused(e.s.Undo(ctx, first.Batch), "no longer be undone")
	e.exists("M/Film.mkv", false)
}

func TestBeside_NotOfALongerName(t *testing.T) {
	e := library(t)
	e.write("M/Film.Extended.mkv", "M/Film.Extended.srt", "M/Film.srt")
	e.scan()
	a, _ := e.s.About("M/Film.mkv")
	if !reflect.DeepEqual(a.Beside, []string{"Film.en.srt", "Film.srt"}) {
		t.Fatal(a.Beside)
	}
}

// Covers and the PV chosen for a folder are kept by path: they follow it, also
// when what they show lies inside, and go back with Undo.
func TestRename_CoversFollow(t *testing.T) {
	e := library(t)
	for _, q := range []string{
		`INSERT INTO folder_covers(root, rel, source, src_root, src_rel, at) VALUES('M','作品','file','M','作品/cover.jpg',1)`,
		`INSERT INTO folder_pv(root, rel, choice, src_root, src_rel) VALUES('M','作品2','file','M','作品/音声/02.mp3')`,
	} {
		if _, err := e.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	all := `SELECT rel || ' ' || src_rel FROM folder_covers UNION ALL SELECT rel || ' ' || src_rel FROM folder_pv`
	r := e.ok(e.s.Rename(ctx, []NewName{{"M/作品", "neu"}}, false))
	e.same("followed", []string{"neu neu/cover.jpg", "作品2 neu/音声/02.mp3"}, e.strs(all))
	e.ok(e.s.Undo(ctx, r.Batch))
	e.same("back", []string{"作品 作品/cover.jpg", "作品2 作品/音声/02.mp3"}, e.strs(all))
}

// The move itself refuses a taken name, whatever was checked before it.
func TestMove_NeverReplaces(t *testing.T) {
	d := t.TempDir()
	a, b := filepath.Join(d, "a"), filepath.Join(d, "b")
	os.WriteFile(a, []byte("a"), 0o644)
	os.WriteFile(b, []byte("b"), 0o644)
	if err := testMove(a, b); !errors.Is(err, errTaken) {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(b); string(got) != "b" {
		t.Fatal(string(got))
	}
}

func TestRename_PlaylistRulesFollow(t *testing.T) {
	e := library(t)
	rules := []string{`{"search":{"in":["M/作品"]},"limit":5}`, `{"search":{"in":["M/作品/音声"],"q":["a"]},"limit":5}`,
		`{"search":{"in":["M/作品2"]},"limit":5}`, `{"search":{"q":["M/作品"]},"limit":5}`, ``}
	for _, v := range rules {
		if _, err := e.db.Exec(`INSERT INTO playlists(user_id, name, updated_at, rule) VALUES(1,'ruled',1,?)`, v); err != nil {
			t.Fatal(err)
		}
	}
	all := `SELECT rule FROM playlists WHERE name='ruled' ORDER BY rule`
	r := e.ok(e.s.Rename(ctx, []NewName{{"M/作品", "neu"}}, false))
	e.same("rules", sorted([]string{`{"search":{"in":["M/neu"]},"limit":5}`, `{"search":{"in":["M/neu/音声"],"q":["a"]},"limit":5}`,
		rules[2], rules[3], ``}), e.strs(all))
	e.ok(e.s.Undo(ctx, r.Batch))
	e.same("undone", sorted(rules), e.strs(all))
}

// sorted is v in the order strs gives.
func sorted(v []string) []string { return slices.Sorted(slices.Values(v)) }
