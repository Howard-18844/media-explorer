package api

import "testing"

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
