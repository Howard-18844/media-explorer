package libraries

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/db"
	"github.com/davidho/media-explorer/internal/events"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/jobs"
	"github.com/davidho/media-explorer/internal/pathsafe"
)

func writeFiles(t *testing.T, dir string, rels ...string) {
	t.Helper()
	for _, rel := range rels {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// fixture indexes real temp trees with an index.Scanner: root "media" and
// removable root "drives".
func fixture(t *testing.T) Store {
	t.Helper()
	mediaDir, drivesDir := t.TempDir(), t.TempDir()
	var files []string
	for _, item := range []string{"Movies/Item A", "Movies/Item B", "Movies 2/Item C"} {
		files = append(files, item+"/video.mp4", item+"/cover.mp4")
	}
	files = append(files, "Movies/clip.mp4", "Movies/notes.txt", "Music/song.mp3", "Music/album/track.flac",
		"日本 #1/写真 100%.jpg", "日本 #1/sub/other.jpg")
	writeFiles(t, mediaDir, files...)
	files = nil
	for _, item := range []string{"USB1/Films/Item A", "USB1/Films/Item D"} {
		files = append(files, item+"/video.mp4", item+"/cover.mp4")
	}
	writeFiles(t, drivesDir, files...)

	d, err := db.Open(filepath.Join(t.TempDir(), "me.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	roots := []config.Root{{Name: "media", Path: mediaDir}, {Name: "drives", Path: drivesDir, Removable: true}}
	sc := &index.Scanner{Store: index.Store{DB: d}, Roots: pathsafe.New(roots), Q: jobs.New(d, 1), Bus: events.NewBus()}
	if err := sc.ScanAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	return Store{DB: d, Roots: sc.Roots, Index: sc.Store}
}

func names(rows []index.FileRow) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r.Root+"/"+r.Rel)
	}
	sort.Strings(out)
	return out
}

func eq(t *testing.T, got []string, want ...string) {
	t.Helper()
	sort.Strings(want)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func moviesLib() Library {
	return Library{Name: "m", Type: TypeMovies, Folders: []Folder{{"media", "Movies"}, {"drives", "USB1/Films"}}}
}

func TestContents_ItemsMergedAcrossRoots(t *testing.T) {
	s := fixture(t)
	rows, states, err := s.Contents(context.Background(), moviesLib(), ViewItems, nil)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, names(rows), "media/Movies/Item A", "media/Movies/Item B", "media/Movies/clip.mp4",
		"drives/USB1/Films/Item A", "drives/USB1/Films/Item D")
	if len(states) != 2 || states[0].State != "ok" || states[1].State != "ok" {
		t.Fatalf("states %+v", states)
	}
}

func TestContents_SiblingPrefixExcluded(t *testing.T) {
	s := fixture(t)
	for _, v := range []View{ViewItems, ViewFiles, ViewFolders} {
		rows, _, err := s.Contents(context.Background(), moviesLib(), v, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range names(rows) {
			if strings.Contains(n, "Movies 2") {
				t.Fatalf("%s view leaked %s", v, n)
			}
		}
	}
}

func TestContents_UnicodeFolder(t *testing.T) {
	s := fixture(t)
	lib := Library{Name: "p", Type: TypePhotos, Folders: []Folder{{"media", "日本 #1"}}}
	rows, _, err := s.Contents(context.Background(), lib, ViewFiles, nil)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, names(rows), "media/日本 #1/写真 100%.jpg", "media/日本 #1/sub/other.jpg")
}

func TestContents_FoldersView(t *testing.T) {
	s := fixture(t)
	rows, _, err := s.Contents(context.Background(), moviesLib(), ViewFolders, nil)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, names(rows), "media/Movies/Item A", "media/Movies/Item B", "media/Movies/clip.mp4",
		"drives/USB1/Films/Item A", "drives/USB1/Films/Item D")
}

func TestContents_FilesViewKinds(t *testing.T) {
	s := fixture(t)
	lib := Library{Name: "mu", Type: TypeMusic, Folders: []Folder{{"media", ""}}}
	rows, _, err := s.Contents(context.Background(), lib, ViewFiles, nil)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, names(rows), "media/Music/song.mp3", "media/Music/album/track.flac")
}

func TestContents_MissingFolderSkipped(t *testing.T) {
	s := fixture(t)
	lib := Library{Name: "x", Type: TypeMovies, Folders: []Folder{{"media", "Gone"}, {"media", "Movies"}}}
	rows, states, err := s.Contents(context.Background(), lib, ViewItems, nil)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, names(rows), "media/Movies/Item A", "media/Movies/Item B", "media/Movies/clip.mp4")
	if len(states) != 2 || states[0].State != "missing" || states[1].State != "ok" {
		t.Fatalf("states %+v", states)
	}
	lib.Folders = []Folder{{"nope", ""}}
	_, states, err = s.Contents(context.Background(), lib, ViewItems, nil)
	if err != nil || states[0].State != "missing" {
		t.Fatalf("unknown root: %+v err=%v", states, err)
	}
}

func TestContents_OfflineRowsKept(t *testing.T) {
	s := fixture(t)
	online := func(root, vol string) bool { return vol != "USB1" }
	rows, states, err := s.Contents(context.Background(), moviesLib(), ViewItems, online)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 5 {
		t.Fatalf("rows %v", names(rows))
	}
	if states[0].State != "ok" || states[1].State != "offline" {
		t.Fatalf("states %+v", states)
	}
}

func TestContents_UsesIndex(t *testing.T) {
	s := fixture(t)
	for _, f := range []Folder{{"media", "Movies"}, {"media", ""}} {
		where, args := subtreeWhere(f)
		rs, err := s.DB.Query(`EXPLAIN QUERY PLAN SELECT `+fileCols+` FROM files f WHERE `+where, args...)
		if err != nil {
			t.Fatal(err)
		}
		var plan []string
		for rs.Next() {
			var a, b, c int
			var detail string
			if err := rs.Scan(&a, &b, &c, &detail); err != nil {
				t.Fatal(err)
			}
			plan = append(plan, detail)
		}
		rs.Close()
		p := strings.Join(plan, "; ")
		if !strings.Contains(p, "USING INDEX") && !strings.Contains(p, "USING COVERING INDEX") || strings.Contains(p, "SCAN f") {
			t.Fatalf("folder %+v plan: %s", f, p)
		}
	}
}

func BenchmarkContents_20k(b *testing.B) { benchContents(b, 0) }

// BenchmarkContents_20kLoose adds 1000 plain dirs of 5 loose clips per root.
func BenchmarkContents_20kLoose(b *testing.B) { benchContents(b, 1000) }

func benchContents(b *testing.B, plainDirs int) {
	d, err := db.Open(filepath.Join(b.TempDir(), "me.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer d.Close()
	tx, _ := d.Begin()
	ins := func(root, rel, parent, name string, dir int, kind string) int64 {
		res, err := tx.Exec(`INSERT INTO files(root, rel, parent_rel, name, is_dir, kind) VALUES(?,?,?,?,?,?)`,
			root, rel, parent, name, dir, kind)
		if err != nil {
			b.Fatal(err)
		}
		id, _ := res.LastInsertId()
		return id
	}
	for _, root := range []string{"a", "b"} {
		ins(root, "Movies", "", "Movies", 1, "dir")
		for i := 0; i < plainDirs; i++ {
			rel := fmt.Sprintf("Movies/Extra %04d", i)
			ins(root, rel, "Movies", rel[7:], 1, "dir")
			for j := 0; j < 5; j++ {
				ins(root, fmt.Sprintf("%s/clip%d.mp4", rel, j), rel, fmt.Sprintf("clip%d.mp4", j), 0, "video")
			}
		}
		for i := 0; i < 10000; i++ {
			name := fmt.Sprintf("Item %05d", i)
			rel := "Movies/" + name
			dir := ins(root, rel, "Movies", name, 1, "dir")
			main := ins(root, rel+"/video.mp4", rel, "video.mp4", 0, "video")
			cover := ins(root, rel+"/cover.mp4", rel, "cover.mp4", 0, "video")
			if _, err := tx.Exec(`INSERT INTO item_folders(dir_id,cover_video_id,main_ids) VALUES(?,?,?)`,
				dir, cover, fmt.Sprintf("[%d]", main)); err != nil {
				b.Fatal(err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		b.Fatal(err)
	}
	roots := []config.Root{{Name: "a", Path: b.TempDir()}, {Name: "b", Path: b.TempDir()}}
	s := Store{DB: d, Roots: pathsafe.New(roots), Index: index.Store{DB: d}}
	lib := Library{Type: TypeMovies, Folders: []Folder{{"a", "Movies"}, {"b", "Movies"}}}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rows, _, err := s.Contents(context.Background(), lib, ViewItems, nil)
		if err != nil || len(rows) != 20000+10*plainDirs {
			b.Fatalf("rows=%d err=%v", len(rows), err)
		}
	}
}
