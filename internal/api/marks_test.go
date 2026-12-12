package api

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func (c *client) mark(kind, p string, on bool) int {
	c.t.Helper()
	field := map[string]string{"watched": "watched", "favorite": "favorite"}[kind]
	return c.putJSON("/api/"+kind, map[string]any{"path": p, field: on})
}

func TestWatched_FileFolderAndCounts(t *testing.T) {
	e := newEnv(t)
	e.add("ASMR", "dir", 0, 1, false, "")
	e.add("ASMR/Work", "dir", 0, 1, false, "")
	e.add("ASMR/Work/cover.mp4", "video", 1, 1, false, "")
	e.add("ASMR/Work/mp3", "dir", 0, 1, false, "")
	for _, n := range []string{"1.mp3", "2.mp3", "3.mp3"} {
		e.setMeta(e.add("ASMR/Work/mp3/"+n, "audio", 1, 1, false, ""), 0, 0, 600_000)
	}
	e.add("ASMR/Work/note.txt", "other", 1, 1, false, "")
	e.add("ASMR/Work2", "dir", 0, 1, false, "") // shares the name's start
	e.add("ASMR/Work2/x.mp3", "audio", 1, 1, false, "")
	c := e.login()

	get := func(c *client, dir, name string) Entry {
		out, code := c.ls("path=" + dir)
		if code != 200 {
			t.Fatalf("ls %s: %d", dir, code)
		}
		return entryNamed(t, out.Entries, name)
	}
	if w := get(c, "media/ASMR", "Work"); w.Watched || w.MediaCount != 0 {
		t.Fatalf("untouched: %+v", w)
	}
	// Playing to the end marks it, and the folders above count it.
	if code := c.progress("media/ASMR/Work/mp3/1.mp3", 590_000, 600_000); code != 204 {
		t.Fatalf("progress %d", code)
	}
	if !get(c, "media/ASMR/Work/mp3", "1.mp3").Watched {
		t.Fatal("finished file not watched")
	}
	if w := get(c, "media/ASMR", "Work"); w.Watched || w.WatchedCount != 1 || w.MediaCount != 3 {
		t.Fatalf("one of three: %+v", w)
	}
	if w := get(c, "media", "ASMR"); w.WatchedCount != 1 || w.MediaCount != 4 {
		t.Fatalf("top: %d/%d", w.WatchedCount, w.MediaCount)
	}
	// Starting it again does not un-mark it.
	c.progress("media/ASMR/Work/mp3/1.mp3", 60_000, 600_000)
	if f := get(c, "media/ASMR/Work/mp3", "1.mp3"); !f.Watched || f.Progress == nil {
		t.Fatalf("replayed: %+v", f)
	}
	// The whole folder at once; a neighbour with a longer name is left alone.
	if code := c.mark("watched", "media/ASMR/Work", true); code != 204 {
		t.Fatalf("mark folder %d", code)
	}
	if w := get(c, "media/ASMR", "Work"); !w.Watched || w.WatchedCount != 3 {
		t.Fatalf("all: %+v", w)
	}
	if get(c, "media/ASMR", "Work2").WatchedCount != 0 {
		t.Fatal("Work2 marked too")
	}
	if f := get(c, "media/ASMR/Work/mp3", "1.mp3"); f.Progress != nil {
		t.Fatal("marking should forget the position")
	}
	if b := e.user("bob"); get(b, "media/ASMR", "Work").Watched {
		t.Fatal("another user sees it")
	}
	c.mark("watched", "media/ASMR/Work/mp3/2.mp3", false)
	if w := get(c, "media/ASMR", "Work"); w.Watched || w.WatchedCount != 2 {
		t.Fatalf("after un-marking one: %+v", w)
	}
	c.mark("watched", "media/ASMR/Work", false)
	if w := get(c, "media/ASMR", "Work"); w.WatchedCount != 0 {
		t.Fatalf("after un-marking all: %+v", w)
	}
	for p, want := range map[string]int{"media/ASMR/Work/note.txt": 400, "media": 400, "media/none": 404} {
		if code := c.mark("watched", p, true); code != want {
			t.Errorf("%s: %d, want %d", p, code, want)
		}
	}
}

func TestProgressFinished(t *testing.T) {
	for _, c := range []struct {
		pos, dur int64
		want     bool
	}{
		{570_000, 600_000, true}, {560_000, 600_000, false},
		{6_840_000, 7_200_000, true}, {6_000_000, 7_200_000, false},
		{10_000, 35_000, false}, {30_000, 35_000, true}, // a short clip has to be played
		{100_000, 0, false},
	} {
		if got := progressFinished(c.pos, c.dur); got != c.want {
			t.Errorf("progressFinished(%d, %d) = %v", c.pos, c.dur, got)
		}
	}
}

func TestFavorites(t *testing.T) {
	e := newEnv(t)
	e.add("ASMR", "dir", 0, 1, false, "")
	e.add("ASMR/b.mp3", "audio", 1, 1, false, "")
	e.add("ASMR/Work", "dir", 0, 1, false, "")
	c := e.login()
	c.mark("favorite", "media/ASMR/b.mp3", true)
	c.mark("favorite", "media/ASMR/Work", true)
	c.mark("favorite", "media/ASMR/Work", true) // twice is fine
	var out struct{ Entries []Entry }
	c.decode("GET", "/api/favorites", "", &out)
	if got := names(out.Entries); !reflect.DeepEqual(got, []string{"Work", "b.mp3"}) {
		t.Fatalf("favourites %v", got)
	}
	if f := out.Entries[1]; !f.Favorite || f.Location != "media/ASMR" {
		t.Fatalf("entry %+v", f)
	}
	var bob struct{ Entries []Entry }
	e.user("bob").decode("GET", "/api/favorites", "", &bob)
	if len(bob.Entries) != 0 {
		t.Fatal("another user sees them")
	}
	c.mark("favorite", "media/ASMR/Work", false)
	out.Entries = nil
	c.decode("GET", "/api/favorites", "", &out)
	if got := names(out.Entries); !reflect.DeepEqual(got, []string{"b.mp3"}) {
		t.Fatalf("after removing %v", got)
	}
}

func TestCovers_FromFolderAbove(t *testing.T) {
	e := newEnv(t)
	e.add("ASMR", "dir", 0, 1, false, "")
	e.add("ASMR/W", "dir", 0, 1, false, "")
	e.add("ASMR/W/cover.jpg", "image", 7, 1, false, "")
	fol := e.add("ASMR/W/folder.jpg", "image", 8, 1, false, "")
	clip := e.add("ASMR/W/cover.mp4", "video", 9, 1, false, "")
	e.add("ASMR/W/mp3", "dir", 0, 1, false, "")
	e.add("ASMR/W/mp3/1.mp3", "audio", 1, 1, false, "")
	art := e.add("ASMR/W/mp3/2.mp3", "audio", 1, 1, true, "")
	e.add("ASMR/W/docs", "dir", 0, 1, false, "") // no audio: stays a plain folder
	e.add("ASMR/Bare", "dir", 0, 1, false, "")
	e.add("ASMR/Bare/1.mp3", "audio", 1, 1, false, "")
	c := e.login()
	folURL := thumbURL(e.row(fol), false, "")

	out, _ := c.ls("path=media/ASMR/W/mp3")
	if got := entryNamed(t, out.Entries, "1.mp3").Thumb; got != folURL {
		t.Fatalf("1.mp3 thumb %q, want %q", got, folURL)
	}
	if got := entryNamed(t, out.Entries, "2.mp3").Thumb; got != thumbURL(e.row(art), true, "") {
		t.Fatalf("embedded art should win: %q", got)
	}
	out, _ = c.ls("path=media/ASMR/W")
	if got := entryNamed(t, out.Entries, "mp3").Cover; got != folURL {
		t.Fatalf("mp3 folder cover %q", got)
	}
	if got := entryNamed(t, out.Entries, "docs").Cover; got != "" {
		t.Fatalf("docs cover %q", got)
	}
	out, _ = c.ls("path=media/ASMR")
	if got := entryNamed(t, out.Entries, "W").Cover; got != folURL {
		t.Fatalf("W shows its own cover, got %q", got)
	}
	if got := entryNamed(t, out.Entries, "Bare").Cover; got != "" {
		t.Fatalf("Bare cover %q", got)
	}

	var f folderResp
	c.decode("GET", "/api/folder?path=media/ASMR/W/mp3", "", &f)
	if f.Poster != folURL || !strings.HasSuffix(f.CoverVideo, "/"+strconv.FormatInt(clip, 10)) {
		t.Fatalf("poster %q clip %q", f.Poster, f.CoverVideo)
	}
	var w folderResp
	c.decode("GET", "/api/folder?path=media/ASMR/W", "", &w)
	if len(w.Tracks) != 0 || !reflect.DeepEqual(names(w.Folders), []string{"docs", "mp3"}) {
		t.Fatalf("tracks %v folders %v", names(w.Tracks), names(w.Folders))
	}
}
