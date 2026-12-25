package api

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/davidho/media-explorer/internal/metadata"
)

// lookingUp serves e's library again with looking up details on. Nothing is
// asked of any site.
func (e *env) lookingUp() {
	e.deps.Meta = &metadata.Service{DB: e.db, C: metadata.NewClient(nil)}
	h := New(e.deps)
	e.t.(*testing.T).Cleanup(h.Close)
	e.srv = httptest.NewServer(h)
	e.t.(*testing.T).Cleanup(e.srv.Close)
}

func TestFollows(t *testing.T) {
	e := newEnv(t)
	e.lookingUp()
	e.add("A", "dir", 0, 1, false, "")
	e.work("A", "RJ01000001", "Here", "actor:Voice", "maker:Circle", "tag:Common")
	c, other := e.login(), e.user("other")
	put := func(who *client, kind, name string, on bool, want int) {
		t.Helper()
		if code, b := who.body("PUT", "/api/follows", fmt.Sprintf(`{"kind":%q,"name":%q,"on":%v}`, kind, name, on)); code != want {
			t.Fatal(kind, name, code, b)
		}
	}
	put(c, "tag", "Common", true, 400)
	put(c, "actor", "Nobody", true, 404)
	put(c, "actor", "Voice", true, 204)
	woken := func() bool {
		select {
		case <-e.deps.Meta.FollowedC():
			return true
		default:
			return false
		}
	}
	put(c, "maker", "Circle", true, 204)
	if !woken() {
		t.Fatal("a new follow is not asked for")
	}
	put(c, "maker", "Circle", true, 204)
	if woken() {
		t.Fatal("following again asks again")
	}
	if _, b := c.body("GET", "/api/follows", ""); b != `{"follows":[{"kind":"actor","name":"Voice"},{"kind":"maker","name":"Circle"}]}`+"\n" {
		t.Fatal(b)
	}
	if _, b := other.body("GET", "/api/follows", ""); b != `{"follows":[]}`+"\n" {
		t.Fatal(b)
	}

	now := time.Now()
	day := now.Format("2006-01-02")
	e.exec(`INSERT INTO releases(code, title, circle, released, cover, found_at) VALUES('RJ01000001','Here','Circle','2020-01-01','/resize/a.jpg',?),
		('RJ01000009','Fresh','Circle',?,'/resize/b.jpg',?),('RJ01000008','Undated','Circle','','',?)`, now.UnixMilli(), day, now.UnixMilli(), now.UnixMilli())
	e.exec(`INSERT INTO release_of VALUES('maker','Circle','RJ01000001'),('actor','Voice','RJ01000001'),('maker','Circle','RJ01000009'),('maker','Circle','RJ01000008')`)
	e.exec(`INSERT INTO work_facts(code, age) VALUES('RJ01000001','all')`)
	var out struct{ Releases []release }
	if code := c.json("GET", "/api/releases", "", &out); code != 200 || len(out.Releases) != 3 {
		t.Fatal(code, out)
	}
	fresh, old, undated := out.Releases[0], out.Releases[1], out.Releases[2]
	if fresh.Code != "RJ01000009" || !fresh.New || fresh.AllAges || fresh.Owned != "" || !strings.HasSuffix(fresh.Cover, "&rated=0") {
		t.Fatalf("%+v", fresh)
	}
	if old.New || !old.AllAges || old.Owned != "media/A" || old.Entry == nil || len(old.Names) != 2 || !strings.HasSuffix(old.Cover, "&rated=1") {
		t.Fatalf("%+v", old)
	}
	if undated.New || undated.Cover != "" {
		t.Fatalf("%+v", undated)
	}
	if code := c.json("GET", "/api/releases?limit=1", "", &out); code != 200 || len(out.Releases) != 1 {
		t.Fatal(code, out)
	}
	if _, b := other.body("GET", "/api/releases", ""); b != `{"releases":[]}`+"\n" {
		t.Fatal(b)
	}

	put(c, "maker", "Circle", false, 204)
	if c.json("GET", "/api/releases", "", &out); len(out.Releases) != 1 || out.Releases[0].Code != "RJ01000001" {
		t.Fatal(out)
	}
	// At most 100 of each user; what is followed already stays followed.
	for i := range 99 {
		e.exec(`INSERT INTO follows SELECT id,'maker',?,1 FROM users WHERE is_admin=1`, fmt.Sprint("n", i))
	}
	put(c, "maker", "Circle", true, 409)
	put(c, "actor", "Voice", true, 204)
	put(other, "maker", "Circle", true, 204)
}

func TestFollows_LimitedOwned(t *testing.T) {
	l := newLimited(t)
	l.lookingUp()
	kid := l.signIn()
	admin := l.anon()
	var in struct{ CSRF string }
	if code := admin.json("POST", "/api/login", `{"username":"admin","password":"password123"}`, &in); code != 200 {
		t.Fatal(code)
	}
	admin.csrf = in.CSRF
	l.exec(`INSERT INTO follows SELECT id,'actor','Someone',1 FROM users`)
	l.exec(`INSERT INTO follows VALUES(?,'actor',?,1)`, l.kidID, secret+"cv")
	l.exec(`INSERT INTO releases(code, title, found_at) VALUES('RJ01000002','On DLsite',1)`)
	l.exec(`INSERT INTO release_of VALUES('actor','Someone','RJ01000002')`)
	// The rating of a work it can't see is not told.
	l.exec(`INSERT OR REPLACE INTO work_facts(code, age) VALUES('RJ01000002','all')`)
	if _, b := admin.body("GET", "/api/releases", ""); !strings.Contains(b, `"allAges":true`) {
		t.Fatal(b)
	}
	if _, b := kid.body("GET", "/api/releases", ""); !strings.Contains(b, `"allAges":false`) {
		t.Fatal(b)
	}
	if _, b := admin.body("GET", "/api/releases", ""); !strings.Contains(b, `"owned":"media/`+secret+`/W"`) {
		t.Fatal(b)
	}
	if _, b := kid.body("GET", "/api/releases", ""); strings.Contains(b, secret) || strings.Contains(b, `"owned"`) || !strings.Contains(b, "RJ01000002") {
		t.Fatal(b)
	}
	if _, b := kid.body("GET", "/api/follows", ""); strings.Contains(b, secret) || !strings.Contains(b, "Someone") {
		t.Fatal(b)
	}
}
