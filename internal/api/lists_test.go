package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func (c *client) getJSON(p string, v any) int {
	c.t.Helper()
	return c.json("GET", p, "", v)
}

// sendJSON sends a body and decodes the answer into v, if wanted.
func (c *client) sendJSON(method, p string, body, v any) int {
	c.t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		c.t.Fatal(err)
	}
	return c.json(method, p, string(b), v)
}

func (c *client) playlistNames(id int64) (string, int) {
	c.t.Helper()
	var out struct {
		Count   int
		Entries []Entry
	}
	if code := c.getJSON(fmt.Sprintf("/api/playlists/%d", id), &out); code != 200 {
		c.t.Fatalf("playlist: %d", code)
	}
	var names []string
	for _, e := range out.Entries {
		names = append(names, e.Name)
	}
	return strings.Join(names, " "), out.Count
}

func TestPlaylists(t *testing.T) {
	e := newEnv(t)
	e.add("W", "dir", 0, 1, false, "")
	e.add("W/cover.mp4", "video", 1, 1, false, "")
	for _, n := range []string{"W/2.mp3", "W/1.mp3", "z.mp3", "a.mp4"} {
		kind := "audio"
		if strings.HasSuffix(n, "mp4") {
			kind = "video"
		}
		e.add(n, kind, 1, 1, false, "")
	}
	e.add("note.txt", "other", 1, 1, false, "")
	c := e.login()

	if code := c.sendJSON("POST", "/api/playlists", map[string]any{"name": "  "}, nil); code != 400 {
		t.Fatalf("empty name: %d", code)
	}
	var p playlist
	if code := c.sendJSON("POST", "/api/playlists", map[string]any{"name": " Night "}, &p); code != 200 || p.Name != "Night" || p.ID == 0 {
		t.Fatalf("create: %d %+v", code, p)
	}
	url := fmt.Sprintf("/api/playlists/%d", p.ID)
	add := func(paths ...string) int {
		return c.sendJSON("POST", url+"/items", map[string]any{"paths": paths}, nil)
	}
	if code := add("media/z.mp3", "media/W"); code != 204 {
		t.Fatalf("add: %d", code)
	}
	add("media/a.mp4", "media/z.mp3") // z is there already and stays first
	if got, n := c.playlistNames(p.ID); got != "z.mp3 1.mp3 2.mp3 a.mp4" || n != 4 {
		t.Fatalf("got %q %d", got, n)
	}
	if code := add("media/note.txt"); code != 400 {
		t.Fatalf("a text file: %d", code)
	}
	change := func(body map[string]any, want string) {
		t.Helper()
		if code := c.putJSON(url, body); code != 204 {
			t.Fatalf("%v: %d", body, code)
		}
		if got, _ := c.playlistNames(p.ID); got != want {
			t.Fatalf("%v: %q, want %q", body, got, want)
		}
	}
	change(map[string]any{"move": "media/a.mp4", "after": ""}, "a.mp4 z.mp3 1.mp3 2.mp3")
	change(map[string]any{"move": "media/a.mp4", "after": "media/W/1.mp3"}, "z.mp3 1.mp3 a.mp4 2.mp3")
	change(map[string]any{"move": "media/z.mp3", "after": "media/W/2.mp3"}, "1.mp3 a.mp4 2.mp3 z.mp3")
	change(map[string]any{"move": "media/note.txt", "after": ""}, "1.mp3 a.mp4 2.mp3 z.mp3") // not in it
	change(map[string]any{"remove": []string{"media/W/2.mp3", "media/note.txt"}}, "1.mp3 a.mp4 z.mp3")
	if code := c.putJSON(url, map[string]any{"move": "media/a.mp4", "after": "media/W/2.mp3"}); code != 409 {
		t.Fatalf("behind a file that was taken out: %d", code)
	}
	// Too many are refused as a whole, not cut short.
	maxPlaylist = 3
	code := add("media/W")
	maxPlaylist = 5000
	if got, _ := c.playlistNames(p.ID); code != 400 || got != "1.mp3 a.mp4 z.mp3" {
		t.Fatalf("over the limit: %d %q", code, got)
	}
	// A file that has gone is kept, in its place, for when it comes back.
	if _, err := e.db.Exec(`DELETE FROM files WHERE rel='z.mp3'`); err != nil {
		t.Fatal(err)
	}
	change(map[string]any{"move": "media/a.mp4", "after": "", "name": "Late"}, "a.mp4 1.mp3")
	var list []playlist
	if c.getJSON("/api/playlists", &list); len(list) != 1 || list[0].Name != "Late" || list[0].Count != 3 {
		t.Fatalf("list: %+v", list)
	}

	// Someone else's playlist does not exist for this user.
	if _, err := e.db.Exec(`INSERT INTO users(id, username, pass_hash, is_admin, created_at) VALUES(99,'x','x',0,0);
		INSERT INTO playlists(id, user_id, name, updated_at) VALUES(500, 99, 'theirs', 0)`); err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{"PUT", "DELETE"} {
		if code := c.sendJSON(m, "/api/playlists/500", map[string]any{"name": "mine"}, nil); code != 404 {
			t.Errorf("%s someone else's: %d", m, code)
		}
	}
	if code := c.getJSON("/api/playlists/abc", nil); code != 404 {
		t.Errorf("not a number: %d", code)
	}
	if code := c.sendJSON("DELETE", url, nil, nil); code != 204 {
		t.Fatalf("delete: %d", code)
	}
	var left int
	e.db.QueryRow(`SELECT COUNT(*) FROM playlist_items`).Scan(&left)
	if left != 0 {
		t.Errorf("%d items left behind", left)
	}
}

func TestRatingAndHistory(t *testing.T) {
	e := newEnv(t)
	e.add("F", "dir", 0, 1, false, "")
	for _, n := range []string{"a.mp3", "b.mp3", "F/c.mp3"} {
		e.setMeta(e.add(n, "audio", 1, 1, false, ""), 0, 0, 600_000)
	}
	c := e.login()
	rate := func(p string, n int) int { return c.putJSON("/api/rating", map[string]any{"path": p, "stars": n}) }
	if rate("media/a.mp3", 3) != 204 || rate("media/a.mp3", 5) != 204 || rate("media/F", 2) != 204 {
		t.Fatal("rating refused")
	}
	if rate("media/a.mp3", 6) != http.StatusBadRequest || rate("media/nope.mp3", 1) != http.StatusNotFound {
		t.Error("bad ratings accepted")
	}
	out, _ := c.ls("path=media")
	if a, f := entryNamed(t, out.Entries, "a.mp3"), entryNamed(t, out.Entries, "F"); a.Stars != 5 || f.Stars != 2 {
		t.Errorf("stars: %d %d", a.Stars, f.Stars)
	}
	var found searchResponse
	if code := c.getJSON("/api/search?stars=4", &found); code != 200 || len(found.Entries) != 1 || found.Entries[0].Name != "a.mp3" {
		t.Errorf("search by stars: %d %+v", code, found.Entries)
	}
	rate("media/a.mp3", 0)
	found = searchResponse{}
	if c.getJSON("/api/search?stars=1", &found); len(found.Entries) != 1 || found.Entries[0].Name != "F" {
		t.Errorf("after clearing: %+v", found.Entries)
	}

	c.progress("media/a.mp3", 20_000, 600_000)
	c.progress("media/b.mp3", 3_000, 600_000) // not really played
	if _, err := e.db.Exec(`UPDATE play_history SET played_at=played_at-1000`); err != nil {
		t.Fatal(err)
	}
	c.progress("media/F/c.mp3", 599_000, 600_000) // finished: no position kept, but played
	var h struct{ Entries []Entry }
	if code := c.getJSON("/api/history", &h); code != 200 || len(h.Entries) != 2 || h.Entries[0].Name != "c.mp3" || h.Entries[1].Name != "a.mp3" {
		t.Fatalf("history: %d %+v", code, h.Entries)
	}
	if h.Entries[0].Location != "media/F" {
		t.Errorf("location %q", h.Entries[0].Location)
	}
	// A place that arrives late does not undo what was played since.
	late := func(at int64, pos int) {
		if code := c.putJSON("/api/progress", map[string]any{"path": "media/a.mp3", "positionMs": pos, "durationMs": 600_000, "at": at}); code != 204 {
			t.Fatalf("late: %d", code)
		}
	}
	place := func() int64 {
		out, _ := c.ls("path=media")
		return entryNamed(t, out.Entries, "a.mp3").Progress.PositionMs
	}
	if late(1, 300_000); place() != 20_000 {
		t.Errorf("an old place won: %d", place())
	}
	if late(time.Now().UnixMilli(), 300_000); place() != 300_000 {
		t.Errorf("a new place was dropped: %d", place())
	}
	// It counts from when it was reached, also after the history was cleared.
	if _, err := e.db.Exec(`DELETE FROM play_history; UPDATE watch_progress SET updated_at=5000`); err != nil {
		t.Fatal(err)
	}
	if late(4000, 100_000); place() != 300_000 {
		t.Errorf("older than the saved place: %d", place())
	}
	if late(6000, 100_000); place() != 100_000 {
		t.Errorf("newer than the saved place: %d", place())
	}
	var at int64
	if e.db.QueryRow(`SELECT played_at FROM play_history WHERE rel='a.mp3'`).Scan(&at); at != 6000 {
		t.Errorf("played at %d", at)
	}
	if code := c.sendJSON("DELETE", "/api/history", nil, nil); code != 204 {
		t.Fatalf("clear: %d", code)
	}
	h.Entries = nil
	if c.getJSON("/api/history", &h); len(h.Entries) != 0 {
		t.Errorf("still there: %+v", h.Entries)
	}
}
