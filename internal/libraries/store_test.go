package libraries

import (
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/db"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/media"
	"github.com/davidho/media-explorer/internal/pathsafe"
)

func newStore(t *testing.T) Store {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "me.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	add := func(rel string, isDir bool) {
		parent, name := "", rel
		if i := lastSlash(rel); i >= 0 {
			parent, name = rel[:i], rel[i+1:]
		}
		kind := "other"
		if isDir {
			kind = "dir"
		}
		dir := 0
		if isDir {
			dir = 1
		}
		if _, err := d.Exec(`INSERT INTO files(root, rel, parent_rel, name, is_dir, kind) VALUES('media',?,?,?,?,?)`,
			rel, parent, name, dir, kind); err != nil {
			t.Fatal(err)
		}
	}
	add("Movies", true)
	add("Movies/Item A", true)
	add("Movies 2", true)
	add("Music", true)
	add("Movies/a.mkv", false)
	roots := []config.Root{{Name: "media", Path: t.TempDir()}}
	return Store{DB: d, Roots: pathsafe.New(roots), Index: index.Store{DB: d}}
}

func lastSlash(s string) int {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == '/' {
			return i
		}
	}
	return -1
}

func lib(name string, folders ...string) Library {
	l := Library{Name: name, Type: "movies"}
	for _, f := range folders {
		l.Folders = append(l.Folders, Folder{Root: "media", Rel: f})
	}
	return l
}

func wantValidation(t *testing.T, err error, field, msg string) {
	t.Helper()
	var ve ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("want ValidationError, got %v", err)
	}
	if ve.Field != field || (msg != "" && ve.Msg != msg) {
		t.Fatalf("got %q, want field %q msg %q", ve.Error(), field, msg)
	}
}

func TestCreate_AndList(t *testing.T) {
	s := newStore(t)
	a, err := s.Create(lib("Movies", "Movies", "Music"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.Create(lib("Other", "Movies 2"))
	if err != nil {
		t.Fatal(err)
	}
	if a.ID == 0 || b.Position <= a.Position {
		t.Fatalf("ids/positions: %+v %+v", a, b)
	}
	got, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Name != "Movies" || got[1].Name != "Other" {
		t.Fatalf("list: %+v", got)
	}
	want := []Folder{{"media", "Movies"}, {"media", "Music"}}
	if !reflect.DeepEqual(got[0].Folders, want) {
		t.Fatalf("folders: %+v", got[0].Folders)
	}
}

func TestCreate_DuplicateNameCaseInsensitive(t *testing.T) {
	s := newStore(t)
	if _, err := s.Create(lib("Movies", "Movies")); err != nil {
		t.Fatal(err)
	}
	_, err := s.Create(lib("movies", "Music"))
	wantValidation(t, err, "name", "already used")
}

func TestCreate_NestedFolderRefused(t *testing.T) {
	s := newStore(t)
	_, err := s.Create(lib("X", "Movies", "Movies/Item A"))
	wantValidation(t, err, "folders", `"media/Movies/Item A" is inside "media/Movies"`)
	_, err = s.Create(lib("Y", "Movies/Item A", "Movies"))
	wantValidation(t, err, "folders", `"media/Movies/Item A" is inside "media/Movies"`)
	_, err = s.Create(lib("Z", "", "Music"))
	wantValidation(t, err, "folders", `"media/Music" is inside "media/"`)
}

func TestCreate_SiblingPrefixAllowed(t *testing.T) {
	s := newStore(t)
	if _, err := s.Create(lib("X", "Movies", "Movies 2")); err != nil {
		t.Fatal(err)
	}
}

func TestCreate_SameFolderInTwoLibraries(t *testing.T) {
	s := newStore(t)
	if _, err := s.Create(lib("A", "Movies")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(lib("B", "Movies")); err != nil {
		t.Fatal(err)
	}
}

func TestCreate_UnknownRootOrNotDir(t *testing.T) {
	s := newStore(t)
	l := lib("A")
	l.Folders = []Folder{{"nope", "x"}}
	_, err := s.Create(l)
	wantValidation(t, err, "folders", "")
	_, err = s.Create(lib("B", "Movies/a.mkv"))
	wantValidation(t, err, "folders", "")
	_, err = s.Create(lib("C", "Missing"))
	wantValidation(t, err, "folders", "")
	_, err = s.Create(lib("D", "Movies", "Movies"))
	wantValidation(t, err, "folders", "")
	_, err = s.Create(lib("E"))
	wantValidation(t, err, "folders", "")
	if _, err := s.Create(lib("Root", "")); err != nil {
		t.Fatalf("whole root: %v", err)
	}
}

func TestCreate_FieldValidation(t *testing.T) {
	s := newStore(t)
	l := lib("  ", "Movies")
	_, err := s.Create(l)
	wantValidation(t, err, "name", "")
	l = lib("ok", "Movies")
	l.Type = "bogus"
	_, err = s.Create(l)
	wantValidation(t, err, "type", "")
	l = lib("ok", "Movies")
	l.Icon = "123456789"
	_, err = s.Create(l)
	wantValidation(t, err, "icon", "")
	got, err := s.Create(lib("  Trim  ", "Movies"))
	if err != nil || got.Name != "Trim" {
		t.Fatalf("%v %+v", err, got)
	}
}

func TestUpdate_ReplacesFolders(t *testing.T) {
	s := newStore(t)
	a, _ := s.Create(lib("A", "Movies"))
	b, _ := s.Create(lib("B", "Music"))
	a.Name, a.Folders = "A2", []Folder{{"media", "Music"}}
	got, err := s.Update(a)
	if err != nil || got.Name != "A2" || len(got.Folders) != 1 || got.Folders[0].Rel != "Music" {
		t.Fatalf("%v %+v", err, got)
	}
	b.Name = "a2"
	_, err = s.Update(b)
	wantValidation(t, err, "name", "already used")
	b.Name = "B"
	if _, err := s.Update(b); err != nil {
		t.Fatalf("keep own name: %v", err)
	}
	a.ID = 999
	if _, err := s.Update(a); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v", err)
	}
}

func TestGet_NotFound(t *testing.T) {
	s := newStore(t)
	if _, err := s.Get(5); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v", err)
	}
}

func TestReorder_RequiresPermutation(t *testing.T) {
	s := newStore(t)
	a, _ := s.Create(lib("A", "Movies"))
	b, _ := s.Create(lib("B", "Music"))
	c, _ := s.Create(lib("C", "Movies 2"))
	for _, ids := range [][]int64{{a.ID, b.ID}, {a.ID, b.ID, c.ID, 99}, {a.ID, a.ID, b.ID}, {a.ID, b.ID, 99}} {
		if err := s.Reorder(ids); err == nil {
			t.Fatalf("ids %v accepted", ids)
		}
	}
	if err := s.Reorder([]int64{c.ID, a.ID, b.ID}); err != nil {
		t.Fatal(err)
	}
	got, _ := s.List()
	if got[0].ID != c.ID || got[1].ID != a.ID || got[2].ID != b.ID {
		t.Fatalf("order: %+v", got)
	}
}

func TestDelete_CascadesFoldersOnly(t *testing.T) {
	s := newStore(t)
	a, _ := s.Create(lib("A", "Movies"))
	var before int
	s.DB.QueryRow(`SELECT COUNT(*) FROM files`).Scan(&before)
	if err := s.Delete(a.ID); err != nil {
		t.Fatal(err)
	}
	var folders, after int
	s.DB.QueryRow(`SELECT COUNT(*) FROM library_folders WHERE library_id=?`, a.ID).Scan(&folders)
	s.DB.QueryRow(`SELECT COUNT(*) FROM files`).Scan(&after)
	if folders != 0 || after != before {
		t.Fatalf("folders=%d files %d->%d", folders, before, after)
	}
	if err := s.Delete(a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v", err)
	}
}

func TestKindsFor(t *testing.T) {
	v, a, i := media.KindVideo, media.KindAudio, media.KindImage
	cases := map[Type][]media.Kind{
		"movies": {v}, "tv": {v}, "music": {a}, "photos": {i}, "mixed": {v, a, i},
	}
	for ty, want := range cases {
		if got := KindsFor(ty); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v", ty, got)
		}
	}
}
