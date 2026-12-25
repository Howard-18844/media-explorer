package api

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

type marksAnswer struct {
	Bookmarks []bookmark
	Entries   []Entry
}

func (c *client) marks(q string) marksAnswer {
	c.t.Helper()
	var a marksAnswer
	if code := c.getJSON("/api/bookmarks"+q, &a); code != 200 {
		c.t.Fatalf("GET /api/bookmarks%s: %d", q, code)
	}
	return a
}

func (c *client) bookmark(body m) (bookmark, int) {
	c.t.Helper()
	var b bookmark
	code := c.sendJSON("POST", "/api/bookmarks", body, &b)
	return b, code
}

func TestBookmarks_AddChangeList(t *testing.T) {
	e, c := filesEnv(t, "a/1.mp3", "a/sub/2.mp3", "ab/3.mp3", "a/n.txt")
	two, code := c.bookmark(m{"path": "media/a/1.mp3", "atMs": 9000, "note": "  second  "})
	if code != 200 || two.ID == 0 || two.Note != "second" {
		t.Fatal(code, two)
	}
	c.bookmark(m{"path": "media/a/1.mp3", "atMs": 0})
	c.bookmark(m{"path": "media/a/sub/2.mp3", "atMs": 5})
	c.bookmark(m{"path": "media/ab/3.mp3", "atMs": 5}) // beside the folder, not below it

	for _, bad := range []m{{"path": "media/a/1.mp3"}, {"path": "media/a/1.mp3", "atMs": -1}, {"path": "media/a", "atMs": 1},
		{"path": "media/a/n.txt", "atMs": 1}, {"path": "media/a/1.mp3", "atMs": 1, "note": strings.Repeat("字", 501)}} {
		if _, code := c.bookmark(bad); code != 400 {
			t.Fatal(bad, code)
		}
	}
	if _, code := c.bookmark(m{"path": "media/a/1.mp3", "atMs": 1, "note": strings.Repeat("字", 500)}); code != 200 {
		t.Fatal("500 characters", code)
	}

	if a := c.marks("?path=media/a/1.mp3"); len(a.Bookmarks) != 3 || a.Bookmarks[0].AtMs != 0 || a.Bookmarks[2].Note != "second" || len(a.Entries) != 1 {
		t.Fatalf("%+v", a)
	}
	if a := c.marks("?path=media/a"); len(a.Bookmarks) != 4 || len(a.Entries) != 2 || a.Entries[1].Path != "media/a/sub/2.mp3" {
		t.Fatalf("%+v", a)
	}
	if a := c.marks("?path=media"); len(a.Bookmarks) != 5 {
		t.Fatalf("%+v", a)
	}
	if a := c.marks(""); len(a.Bookmarks) != 5 || a.Bookmarks[1].Path != "media/ab/3.mp3" || len(a.Entries) != 3 {
		t.Fatalf("latest first: %+v", a)
	}

	p := fmt.Sprintf("/api/bookmarks/%d", two.ID)
	if code := c.sendJSON("PUT", p, m{"note": "changed"}, nil); code != 204 {
		t.Fatal(code)
	}
	if code := c.sendJSON("PUT", p, m{"atMs": 10000}, nil); code != 204 {
		t.Fatal(code)
	}
	if b := c.marks("?path=media/a/1.mp3").Bookmarks[2]; b.Note != "changed" || b.AtMs != 10000 {
		t.Fatalf("%+v", b)
	}
	if code := c.sendJSON("PUT", p, m{"note": strings.Repeat("x", 501)}, nil); code != 400 {
		t.Fatal(code)
	}

	// A file that is gone: left out, not deleted.
	e.exec(`DELETE FROM files WHERE root='media' AND rel='a/1.mp3'`)
	if a := c.marks(""); len(a.Bookmarks) != 2 {
		t.Fatalf("%+v", a)
	}
	if code := c.sendJSON("DELETE", p, nil, nil); code != 404 {
		t.Fatal(code)
	}
	var n int
	e.db.QueryRow(`SELECT COUNT(*) FROM bookmarks`).Scan(&n)
	if n != 5 {
		t.Fatal(n)
	}
}

func TestBookmarks_OwnOnlyAndLimits(t *testing.T) {
	l := newLimited(t)
	path := "media/Both/Kids/Work/a.mp4"
	mine, code := l.admin.bookmark(m{"path": path, "atMs": 1, "note": "admin's"})
	if code != 200 {
		t.Fatal(code)
	}
	p := fmt.Sprintf("/api/bookmarks/%d", mine.ID)
	if a := l.kid.marks("?path=" + path); len(a.Bookmarks) != 0 {
		t.Fatalf("another's: %+v", a)
	}
	for _, try := range [][2]string{{"PUT", `{"note":"x"}`}, {"DELETE", ""}} {
		if code, _ := l.kid.body(try[0], p, try[1]); code != 404 {
			t.Fatal(try, code)
		}
	}

	// From before the limit: hidden now, kept, and back when seen again.
	hidden := "media/Both/" + secret + "/" + secret + ".mp4"
	l.exec(`INSERT INTO bookmarks(id,user_id,root,rel,at_ms,note,created_at) VALUES(90,?,'media',?,1,'old',1)`, l.kidID, "Both/"+secret+"/"+secret+".mp4")
	for _, q := range []string{"", "?path=media/Both", "?path=media"} {
		if a := l.kid.marks(q); len(a.Bookmarks) != 0 || len(a.Entries) != 0 {
			t.Fatalf("%s: %+v", q, a)
		}
	}
	if code, _ := l.kid.body("DELETE", "/api/bookmarks/90", ""); code != 404 {
		t.Fatal(code)
	}
	if _, code := l.kid.bookmark(m{"path": hidden, "atMs": 1}); code != 404 {
		t.Fatal(code)
	}

	defer func(f, u int) { maxMarksFile, maxMarksUser = f, u }(maxMarksFile, maxMarksUser)
	maxMarksFile, maxMarksUser = 2, 5
	add := func(p string) int { _, code := l.kid.bookmark(m{"path": p, "atMs": 1}); return code }
	if add(path) != 200 || add(path) != 200 || add(path) != 400 {
		t.Fatal("per file")
	}
	os.MkdirAll(l.media+"/Both/Kids/Work", 0o755)
	l.diskFile("Both/Kids/Work/b.mp4", "video")
	if add("media/Both/Kids/Work/b.mp4") != 200 || add("media/Both/Kids/Work/b.mp4") != 400 { // 5 of 5 with the two old ones
		t.Fatal("per user")
	}

	// Deleting the account takes its bookmarks along.
	if code, b := l.admin.body("DELETE", fmt.Sprintf("/api/users/%d", l.kidID), ""); code >= 300 {
		t.Fatal(code, b)
	}
	var n int
	l.db.QueryRow(`SELECT COUNT(*) FROM bookmarks WHERE user_id=?`, l.kidID).Scan(&n)
	if n != 0 {
		t.Fatal(n)
	}
}

// Renaming and moving take bookmarks along; deleting hides them until Undo.
func TestBookmarks_Moved(t *testing.T) {
	// A busy machine takes longer than the server waits before it answers 202.
	defer func(d time.Duration) { taskPatience = d }(taskPatience)
	taskPatience = time.Minute
	_, c := filesEnv(t, "a/b/1.mp3")
	c.bookmark(m{"path": "media/a/b/1.mp3", "atMs": 1, "note": "one"})
	c.bookmark(m{"path": "media/a/b/1.mp3", "atMs": 2, "note": "two"})
	moved := func(path string) {
		t.Helper()
		if a := c.marks("?path=" + path); len(a.Bookmarks) != 2 || a.Bookmarks[1].Path != path || a.Bookmarks[1].Note != "two" {
			t.Fatalf("%s: %+v", path, a)
		}
	}
	c.change("/api/files/rename", m{"items": []m{{"path": "media/a/b/1.mp3", "name": "2.mp3"}}})
	moved("media/a/b/2.mp3")
	c.change("/api/files/rename", m{"items": []m{{"path": "media/a", "name": "c"}}})
	moved("media/c/b/2.mp3")
	c.change("/api/files/up", m{"paths": []string{"media/c/b"}})
	moved("media/b/2.mp3")
	d := c.change("/api/files/delete", m{"paths": []string{"media/b/2.mp3"}})
	if a := c.marks(""); len(a.Bookmarks) != 0 {
		t.Fatalf("deleted: %+v", a)
	}
	c.change("/api/files/undo", m{"batch": d.Batch})
	moved("media/b/2.mp3")
}
