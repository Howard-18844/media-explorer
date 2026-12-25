package api

import (
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/davidho/media-explorer/internal/logbook"
)

func logEnv(t *testing.T, files ...string) (*env, *client) {
	t.Helper()
	e, _ := filesEnv(t, files...)
	book, err := logbook.Open(t.TempDir(), 9)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(book.Close)
	d := e.deps
	d.Log = book
	h := New(d)
	t.Cleanup(h.Close)
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	e.srv = srv
	c := e.anon()
	if code := c.json("POST", "/api/login", `{"username":"admin","password":"wrong-secret"}`, nil); code != 401 {
		t.Fatal(code)
	}
	c.json("POST", "/api/login", `{"username":"typed-secret","password":"x"}`, nil)
	var out struct{ CSRF string }
	if code := c.json("POST", "/api/login", `{"username":"admin","password":"password123"}`, &out); code != 200 {
		t.Fatal(code)
	}
	c.csrf = out.CSRF
	return e, c
}

func TestLog(t *testing.T) {
	e, c := logEnv(t, "a/1.mp3", "b/2.mp3")
	read := func(q string) (l []logbook.Entry) {
		t.Helper()
		var p struct{ Entries []logbook.Entry }
		if code := c.getJSON("/api/log?"+q, &p); code != 200 {
			t.Fatal(code)
		}
		return p.Entries
	}
	if l := read("do=POST+/api/login"); len(l) != 3 || l[0].Failed != "" || l[0].User != "admin" || l[1].User != "" || l[1].Failed == "" || l[2].Failed == "" || l[2].User != "admin" {
		t.Fatalf("%+v", l)
	}

	c.sendJSON("PUT", "/api/favorite", m{"paths": []string{"media/a/1.mp3"}, "favorite": true}, nil)
	if l := read("do=PUT+/api/favorite"); len(l) != 1 || l[0].On[0] != "media/a/1.mp3" || l[0].With["favorite"] != true || l[0].User != "admin" {
		t.Fatalf("%+v", l)
	}

	// The place is saved again and again; the play is one.
	for _, ms := range []int{1000, 6000, 11000} {
		c.sendJSON("PUT", "/api/progress", m{"path": "media/a/1.mp3", "positionMs": ms, "durationMs": 99000}, nil)
	}
	if l := read("do=play"); len(l) != 1 || l[0].On[0] != "media/a/1.mp3" {
		t.Fatalf("%+v", l)
	}

	// Two devices at once are two plays, not one with each place saved.
	for range 3 {
		c.sendJSON("PUT", "/api/progress", m{"path": "media/b/2.mp3", "positionMs": 5000, "durationMs": 99000}, nil)
		c.sendJSON("PUT", "/api/progress", m{"path": "media/a/1.mp3", "positionMs": 15000, "durationMs": 99000}, nil)
	}
	if l := read("do=play"); len(l) != 2 {
		t.Fatalf("%+v", l)
	}
	c.sendJSON("PUT", "/api/watched", m{"paths": []string{"", ""}, "watched": true}, nil)
	if l := read("do=PUT+/api/watched"); len(l) != 1 || l[0].Count != 0 {
		t.Fatalf("%+v", l)
	}
	resp0 := c.do("GET", "/api/zip?path=media/a&path=media/b", "")
	io.Copy(io.Discard, resp0.Body)
	resp0.Body.Close()
	if l := read("do=GET+/api/zip"); len(l) != 1 || len(l[0].On) != 2 {
		t.Fatalf("%+v", l)
	}
	c.sendJSON("POST", "/api/users", m{"username": "second", "password": "password123", "isAdmin": true}, nil)
	if l := read("q=zz&or=POST+/api/users"); len(l) != 1 || l[0].With["isAdmin"] != true {
		t.Fatalf("%+v", l)
	}

	var made struct{ ID int64 }
	if code := c.sendJSON("POST", "/api/playlists", m{"name": "Rain"}, &made); code != 200 {
		t.Fatal(code)
	}
	c.sendJSON("DELETE", "/api/playlists/"+itoa(made.ID), nil, nil)
	if l := read("do=DELETE+/api/playlists/{id}"); len(l) != 1 || l[0].Failed != "" || len(l[0].On) != 1 || l[0].On[0] != "Rain" {
		t.Fatalf("%+v", l)
	}

	c.change("/api/files/delete", m{"paths": []string{"media/b"}})
	if l := read("q=media/b&do=POST+/api/files/delete"); len(l) != 1 {
		t.Fatalf("%+v", l)
	}
	// What could not be done is told as that, although the request itself was fine.
	c.sendJSON("POST", "/api/files/delete", m{"paths": []string{"media/none.mp3"}}, nil)
	if l := read("q=none.mp3"); len(l) != 1 || l[0].Failed == "" || l[0].On[0] != "media/none.mp3" {
		t.Fatalf("%+v", l)
	}
	c.change("/api/files/rename", m{"items": []m{{"path": "media/a/1.mp3", "name": "one.mp3"}}})
	if l := read("do=POST+/api/files/rename"); len(l) != 1 || l[0].Failed != "" || l[0].On[0] != "media/a/1.mp3" || l[0].With["to"] != "one.mp3" {
		t.Fatalf("%+v", l)
	}
	c.sendJSON("PUT", "/api/rating", m{"path": "media/none", "stars": 3}, nil)
	if l := read("failed=1&do=PUT+/api/rating"); len(l) != 1 || l[0].Failed == "" {
		t.Fatalf("%+v", l)
	}
	c.sendJSON("PUT", "/api/me/password", m{"current": "password123", "old": "password123", "new": "another-secret"}, nil)

	resp := c.do("GET", "/api/log/file", "")
	all, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	for _, s := range []string{"password123", "secret", "PUT /api/progress"} {
		if strings.Contains(string(all), s) {
			t.Fatalf("%q in the log:\n%s", s, all)
		}
	}
	for _, line := range strings.Split(strings.TrimSpace(string(all)), "\n") {
		if !json.Valid([]byte(line)) {
			t.Fatal(line)
		}
	}

	u := e.user("guest")
	for _, p := range []string{"/api/log", "/api/log/file"} {
		if code := u.getJSON(p, nil); code != 403 {
			t.Fatalf("%s: %d", p, code)
		}
	}
}
