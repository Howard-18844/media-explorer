package api

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func (c *client) smart(name string, rule any) playlist {
	c.t.Helper()
	var p playlist
	if code := c.sendJSON("POST", "/api/playlists", map[string]any{"name": name, "rule": rule}, &p); code != 200 || !p.Smart {
		c.t.Fatalf("create %v: %d %+v", rule, code, p)
	}
	return p
}

type jm = map[string]any

func TestSmartPlaylist_Contents(t *testing.T) {
	_, c := shelf(t)
	for _, tc := range []struct {
		rule m
		want string
	}{
		// A work becomes its tracks, in order; the newest first.
		{jm{"search": jm{"actor": "甲"}, "sort": "released", "desc": true, "limit": 50}, "1.mp3 2.mp3 b.mp3"},
		{jm{"search": jm{"actor": []string{"甲"}}, "sort": "released", "limit": 50}, "b.mp3 1.mp3 2.mp3"},
		// Of a folder, the minutes of everything in it count.
		{jm{"search": jm{"actor": "甲", "minutesTo": "30"}, "limit": 50}, "b.mp3"},
		{jm{"search": jm{"actor": "甲"}, "sort": "released", "desc": true, "limit": 2}, "1.mp3 2.mp3"},
		// A file the search finds, and the folder it is in, give it once.
		{jm{"search": jm{"kind": "audio", "minutesTo": "22"}, "limit": 50}, "1.mp3 b.mp3"},
		{jm{"search": jm{"q": "film"}, "limit": 50}, "film.mkv"},
		{jm{"search": jm{"tag": "Sleep", "in": "media/ASMR/B"}, "limit": 50}, ""},
		{jm{"search": jm{"kind": "audio", "in": "media/ASMR/B"}, "limit": 50}, "b.mp3"},
	} {
		p := c.smart("s", tc.rule)
		got, n := c.playlistNames(p.ID)
		if got != tc.want || n != len(strings.Fields(tc.want)) {
			t.Errorf("%v: %q %d, want %q", tc.rule, got, n, tc.want)
		}
	}

	// It follows the library and what is played.
	p := c.smart("new", jm{"search": jm{"actor": "甲", "progress": "new"}, "limit": 50})
	c.mark("watched", "media/ASMR/B/b.mp3", true)
	if got, _ := c.playlistNames(p.ID); got != "1.mp3 2.mp3" {
		t.Errorf("after playing one: %q", got)
	}
	// A blocked tag leaves out what is inside what was found too.
	p = c.smart("all", jm{"search": jm{"q": "ASMR", "kind": "dir"}, "limit": 50})
	before, _ := c.playlistNames(p.ID)
	c.sendJSON("PUT", "/api/blocked", jm{"tag": "Horror", "blocked": true}, nil)
	if after, _ := c.playlistNames(p.ID); before != "1.mp3 2.mp3 b.mp3 c.mp3" || after != "1.mp3 2.mp3 b.mp3" {
		t.Errorf("blocked: %q then %q", before, after)
	}
}

func TestSmartPlaylist_ShuffleByDay(t *testing.T) {
	e := newEnv(t)
	c := e.login()
	for i := range 30 {
		e.add(fmt.Sprintf("%02d.mp3", i), "audio", 1, 1, false, "")
	}
	old := today
	defer func() { today = old }()
	today = func() string { return "2026-01-01" }
	p := c.smart("mix", jm{"search": jm{"kind": "audio"}, "limit": 10, "shuffle": true})
	first, n := c.playlistNames(p.ID)
	if again, _ := c.playlistNames(p.ID); n != 10 || again != first || strings.HasPrefix(first, "00.mp3 01.mp3 02.mp3") {
		t.Fatalf("same day: %d %q %q", n, first, again)
	}
	today = func() string { return "2026-01-02" }
	if next, _ := c.playlistNames(p.ID); next == first {
		t.Fatalf("the next day is the same: %q", next)
	}
}

func TestSmartPlaylist_Edits(t *testing.T) {
	_, c := shelf(t)
	ok := jm{"search": jm{"actor": "甲"}, "limit": 50}
	for _, bad := range []any{
		nil,
		jm{},
		jm{"search": jm{}, "limit": 50},
		jm{"search": jm{"actor": "甲"}},
		jm{"search": jm{"actor": "甲"}, "limit": 501},
		jm{"search": jm{"actor": "甲"}, "limit": 50, "sort": "nope"},
		jm{"search": jm{"actor": "甲"}, "limit": 50, "seed": "x"},
		jm{"search": jm{"actor": "甲", "blocked": "show"}, "limit": 50},
		jm{"search": jm{"actor": "甲", "subs": "yes"}, "limit": 50},
		jm{"search": jm{"actor": 5}, "limit": 50},
		jm{"search": jm{"age": "old"}, "limit": 50},
		jm{"search": jm{"q": "a", "in": "media/nope"}, "limit": 50},
		jm{"search": jm{"q": strings.Repeat("a", maxRuleSize)}, "limit": 50},
	} {
		if code := c.sendJSON("POST", "/api/playlists", jm{"name": "n", "rule": bad}, nil); code != 400 && bad != nil {
			t.Errorf("%.80v: %d", bad, code)
		}
	}
	p := c.smart("Night", ok)
	url := fmt.Sprintf("/api/playlists/%d", p.ID)
	for _, x := range []struct {
		method, url string
		body        jm
		code        int
	}{
		{"POST", url + "/items", jm{"paths": []string{"media/Films/film.mkv"}}, 409},
		{"PUT", url, jm{"remove": []string{"media/ASMR/B/b.mp3"}}, 409},
		{"PUT", url, jm{"move": "media/ASMR/B/b.mp3"}, 409},
		{"PUT", url, jm{"rule": jm{"search": jm{"actor": "甲"}, "limit": 0}}, 400},
		{"PUT", url, jm{"name": "Late"}, 204},
		{"PUT", url, jm{"rule": jm{"search": jm{"actor": "丙"}, "limit": 5}}, 204},
	} {
		if code := c.sendJSON(x.method, x.url, x.body, nil); code != x.code {
			t.Errorf("%s %s %v: %d, want %d", x.method, x.url, x.body, code, x.code)
		}
	}
	var one struct {
		Name  string
		Smart bool
		Rule  smartRule
	}
	c.getJSON(url, &one)
	if got, _ := c.playlistNames(p.ID); got != "c.mp3" || one.Name != "Late" || !one.Smart || one.Rule.Limit != 5 {
		t.Errorf("after the edits: %q %+v", got, one)
	}

	// An ordinary list is as before, and takes no rule.
	var plain playlist
	c.sendJSON("POST", "/api/playlists", jm{"name": "plain"}, &plain)
	if code := c.sendJSON("PUT", fmt.Sprintf("/api/playlists/%d", plain.ID), jm{"rule": ok}, nil); code != 409 {
		t.Errorf("a rule on a list made by hand: %d", code)
	}
	var list []json.RawMessage
	c.getJSON("/api/playlists", &list)
	if len(list) != 2 || strings.Contains(string(list[0]), "smart") || !strings.Contains(string(list[1]), `"smart":true`) {
		t.Errorf("list: %s", list)
	}
	if code := c.sendJSON("DELETE", url, nil, nil); code != 204 {
		t.Errorf("delete: %d", code)
	}
}

// A folder that was found does not bring in what the search rules out.
func TestSmartPlaylist_FolderKeepsExclusions(t *testing.T) {
	for _, tc := range []struct {
		name string
		do   func(*env, *client)
		rule jm
		want string
	}{
		{"a tag to leave out, on a work inside", func(*env, *client) {},
			jm{"q": "ASMR", "notag": "Horror"}, "1.mp3 2.mp3 b.mp3"},
		{"a tag put on a file by hand", func(_ *env, c *client) {
			c.putJSON("/api/tags", jm{"path": "media/ASMR/B/b.mp3", "tags": []string{"Horror"}})
		}, jm{"q": "ASMR", "notag": "Horror"}, "1.mp3 2.mp3"},
		{"finished inside a started folder", func(_ *env, c *client) { c.mark("watched", "media/ASMR/B/b.mp3", true) },
			jm{"q": "ASMR", "kind": "dir", "progress": "new,started"}, "1.mp3 2.mp3 c.mp3"},
		{"stars of a folder inside", func(_ *env, c *client) {
			c.putJSON("/api/rating", jm{"path": "media/ASMR", "stars": 5})
			c.putJSON("/api/rating", jm{"path": "media/ASMR/B", "stars": 1})
		}, jm{"stars": "4"}, "1.mp3 2.mp3 c.mp3"},
		{"a work inside a work", func(e *env, _ *client) {
			e.work("ASMR", "RJ000009", "all of them")
			e.exec(`INSERT INTO work_facts(code, age, langs) VALUES('RJ000009','all','')`)
		}, jm{"age": "all"}, "b.mp3"},
		{"without subtitles inside", func(*env, *client) {}, jm{"q": "ASMR", "subs": "1"}, "2.mp3"},
	} {
		e, c := shelf(t)
		tc.do(e, c)
		p := c.smart("s", jm{"search": tc.rule, "limit": 50})
		if got, _ := c.playlistNames(p.ID); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestSmartPlaylist_ManyFoldersFast(t *testing.T) {
	e := newEnv(t)
	c := e.login()
	for i := range 3000 {
		d := fmt.Sprintf("p%04d", i)
		e.add(d, "dir", 0, 1, false, "")
		e.add(d+"/1.jpg", "image", 1, 1, false, "")
	}
	e.add("z p", "dir", 0, 1, false, "")
	e.add("z p/a.mp3", "audio", 1, 1, false, "")
	p := c.smart("s", jm{"search": jm{"q": "p", "kind": "dir"}, "limit": 50})
	start := time.Now()
	got, _ := c.playlistNames(p.ID)
	if took := time.Since(start); got != "a.mp3" || took > 2*time.Second {
		t.Fatalf("%q in %v", got, took)
	}
}
