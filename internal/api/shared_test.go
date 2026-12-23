package api

import (
	"fmt"
	"strings"
	"testing"

	"github.com/davidho/media-explorer/internal/subs"
)

func TestSharedThingsNeedAnAdmin(t *testing.T) {
	e := newEnv(t)
	e.add("w", "dir", 0, 1, false, "")
	song := e.put("w/a.mp3", "audio", "x")
	e.put("w/a.vtt", "subtitle", vttHi)
	admin := e.login()
	if code := admin.json("POST", "/api/users", `{"username":"kid","password":"password123","isAdmin":false}`, nil); code != 200 {
		t.Fatal("make user:", code)
	}
	kid := e.anon()
	var out struct{ CSRF string }
	if code := kid.json("POST", "/api/login", `{"username":"kid","password":"password123"}`, &out); code != 200 {
		t.Fatal("login:", code)
	}
	kid.csrf = out.CSRF
	for _, x := range [][3]string{
		{"PUT", "/api/covers", `{"path":"media/w","source":""}`},
		{"PUT", "/api/covers/position", `{"path":"media/w","what":"cover"}`},
		{"PUT", "/api/covers/pv", `{"path":"media/w","choice":""}`},
		{"POST", "/api/series", `{"name":"n","paths":["media/w"]}`},
		{"PUT", "/api/series/1", `{"name":"n","paths":["media/w"]}`},
		{"DELETE", "/api/series/1", ""},
		{"PUT", "/api/series/pref", `{"path":"media/w","on":true}`},
		{"PUT", "/api/subs/link", `{"path":"media/w/a.mp3","from":"media/w/a.srt","use":false}`},
		{"PUT", "/api/tags", `{"path":"media/w","tags":["x"]}`},
		{"PUT", "/api/work", `{"path":"media/w","code":""}`},
		{"POST", "/api/work/by-cover", `{"path":"media/w"}`},
	} {
		if r := kid.do(x[0], x[1], x[2]); r.StatusCode != 403 {
			t.Errorf("%s %s: %d, want 403", x[0], x[1], r.StatusCode)
		}
	}
	for _, x := range [][3]string{
		{"PUT", "/api/watched", `{"paths":["media/w/a.mp3"],"watched":true}`},
		{"PUT", "/api/favorite", `{"paths":["media/w"],"favorite":true}`},
		{"PUT", "/api/progress", `{"path":"media/w/a.mp3","positionMs":1000,"durationMs":60000}`},
		{"PUT", "/api/rating", `{"path":"media/w","stars":4}`},
		{"POST", "/api/playlists", `{"name":"mine"}`},
		{"PUT", "/api/settings", `{}`},
		{"PUT", "/api/blocked", `{"tag":"y","blocked":true}`},
	} {
		if r := kid.do(x[0], x[1], x[2]); r.StatusCode == 403 || r.StatusCode >= 500 {
			t.Errorf("%s %s: %d, a user's own", x[0], x[1], r.StatusCode)
		} else if r.StatusCode >= 400 {
			t.Errorf("%s %s: %d", x[0], x[1], r.StatusCode)
		}
	}
	// A kid's own subtitle offset is kept.
	var tracks []subTrack
	kid.json("GET", "/api/subtitles/"+itoa(song), "", &tracks)
	if len(tracks) == 0 {
		t.Fatal("no track")
	}
	body := `{"path":"media/w/a.mp3","track":"` + tracks[0].ID + `","ms":500}`
	if r := kid.do("PUT", "/api/subs/offset", body); r.StatusCode >= 300 {
		t.Error("offset:", r.StatusCode)
	}
}

func TestTranslationQueueHasALimit(t *testing.T) {
	e := newEnv(t)
	deps := e.deps
	deps.Subs = &subs.Translator{DB: e.db}
	e.srv.Config.Handler = New(deps)
	e.add("W", "dir", 0, 1, false, "")
	e.add("V", "dir", 0, 1, false, "")
	for i := range 21 {
		e.add(fmt.Sprintf("W/%02d.mp3", i), "audio", 1, 1, false, "")
	}
	e.add("V/a.mp3", "audio", 1, 1, false, "")
	admin := e.login()
	kid := e.user("kid")
	ask := func(c *client, p string) int {
		return c.json("POST", "/api/subs/translation", `{"path":"`+p+`","lang":"en"}`, nil)
	}
	if code := ask(kid, "media/W"); code != 429 || e.count(`SELECT COUNT(*) FROM subtitle_tasks`) != 0 {
		t.Fatal("21 at once:", code)
	}
	for i := range 20 {
		if code := ask(kid, fmt.Sprintf("media/W/%02d.mp3", i)); code != 200 {
			t.Fatal(i, code)
		}
	}
	if code := ask(kid, "media/W/00.mp3"); code != 200 { // already waiting: not counted twice
		t.Fatal("again:", code)
	}
	if code := ask(kid, "media/V/a.mp3"); code != 429 {
		t.Fatal("21st:", code)
	}
	if code := ask(admin, "media/V/a.mp3"); code != 200 {
		t.Fatal("admin:", code)
	}
}

func TestAddedSubtitlesHaveLimits(t *testing.T) {
	defer func(n int, b int64) { maxAddedPerFile, maxAddedBytes = n, b }(maxAddedPerFile, maxAddedBytes)
	maxAddedPerFile, maxAddedBytes = 2, int64(3*len(vttHi))
	e := newEnv(t)
	for _, n := range []string{"a.mp3", "b.mp3"} {
		e.put(n, "audio", "x")
	}
	c := e.login()
	add := func(c *client, media, want string, code int) {
		t.Helper()
		if got, body := c.addSub("path=media/"+media, "s.vtt", vttHi); got != code || !strings.Contains(body, want) {
			t.Fatalf("%s: %d %s", media, got, body)
		}
	}
	add(c, "a.mp3", "", 200)
	add(c, "a.mp3", "", 200)
	add(c, "a.mp3", "already has", 413)
	add(c, "b.mp3", "", 200)
	add(c, "b.mp3", "200 MB", 413)
	add(e.user("kid"), "b.mp3", "", 200) // the bytes are counted for each account
}

func TestAskingAWorkAgainReachesTheRest(t *testing.T) {
	e := newEnv(t)
	deps := e.deps
	deps.Subs = &subs.Translator{DB: e.db}
	e.srv.Config.Handler = New(deps)
	e.add("W", "dir", 0, 1, false, "")
	for i := range maxWorkFiles + 1 {
		e.add(fmt.Sprintf("W/%03d.mp3", i), "audio", 1, 1, false, "")
	}
	c := e.login()
	for _, want := range []int{maxWorkFiles, maxWorkFiles + 1} {
		c.json("POST", "/api/subs/translation", `{"path":"media/W","lang":"en"}`, nil)
		if n := e.count(`SELECT COUNT(*) FROM subtitle_tasks`); n != want {
			t.Fatal(n, want)
		}
	}
}
