package api

import (
	"fmt"
	"testing"
)

func TestSeries(t *testing.T) {
	e := newEnv(t)
	e.add("S", "dir", 0, 1, false, "")
	for _, d := range []string{"S/vol.2", "S/vol.1", "S/bonus", "M", "M/MP3", "M/WAV", "H"} {
		e.add(d, "dir", 0, 1, false, "")
	}
	for _, f := range []string{"S/vol.1/a.mp4", "S/vol.2/b.mp3", "M/MP3/a.mp3", "M/WAV/a.wav"} {
		kind := "audio"
		if f[len(f)-4:] == ".mp4" {
			kind = "video"
		}
		e.add(f, kind, 1, 1, false, "")
	}
	// Looked-up works count as items.
	e.work("S/vol.1", "RJ000001", "One")
	e.work("S/vol.2", "RJ000002", "Two")
	c := e.login()

	var ls struct{ Series string }
	c.getJSON("/api/ls?path=media", &ls)
	c.getJSON("/api/ls?path=media/M", &ls)
	if ls.Series != "" {
		t.Fatalf("MP3/WAV: %q", ls.Series)
	}
	var v seriesView
	if code := c.getJSON("/api/series?path=media/S", &v); code != 200 || !v.Auto || len(v.Episodes) != 2 {
		t.Fatalf("detected: %d %+v", code, v)
	}
	if a := v.Episodes[0]; a.Entry.Name != "vol.1" || a.Number != 1 || len(a.Files) != 1 {
		t.Fatalf("first: %+v", a)
	}

	// "Show as folders" and back; a chosen folder is one even undetected.
	pref := func(p string, on bool, want string) {
		t.Helper()
		if code := c.sendJSON("PUT", "/api/series/pref", map[string]any{"path": "media/" + p, "on": on}, nil); code != 204 {
			t.Fatalf("pref: %d", code)
		}
		ls.Series = ""
		c.getJSON("/api/ls?path=media/"+p, &ls)
		if ls.Series != want {
			t.Fatalf("%s: %q, want %q", p, ls.Series, want)
		}
	}
	var page struct{ Series string }
	if c.getJSON("/api/folder?path=media/S", &page); page.Series != "on" {
		t.Fatalf("folder page: %q", page.Series)
	}
	pref("S", false, "off")
	if code := c.getJSON("/api/series?path=media/S", nil); code != 404 {
		t.Fatalf("off: %d", code)
	}
	pref("S", true, "on")
	pref("M", true, "on")

	// By hand: the order given is kept.
	paths := []string{"media/H", "media/S/vol.1"}
	var card seriesCard
	if code := c.sendJSON("POST", "/api/series", map[string]any{"name": "Mine", "paths": paths[:1]}, nil); code != 400 {
		t.Fatalf("one folder: %d", code)
	}
	if code := c.sendJSON("POST", "/api/series", map[string]any{"name": "Mine", "paths": paths}, &card); code != 200 {
		t.Fatalf("make: %d", code)
	}
	url := fmt.Sprintf("/api/series/%d", card.ID)
	c.getJSON(url, &v)
	if len(v.Episodes) != 2 || v.Episodes[0].Entry.Name != "H" || v.Episodes[1].Number != 2 {
		t.Fatalf("by hand: %+v", v)
	}
	var list []seriesCard
	c.getJSON("/api/series", &list)
	if len(list) != 1 || list[0].Count != 2 || list[0].Parent != "" {
		t.Fatalf("list: %+v", list)
	}

	// A folder that is gone shows as offline and may stay in the series.
	e.exec(`DELETE FROM files WHERE rel='H'`)
	c.getJSON(url, &v)
	if !v.Episodes[0].Entry.Offline {
		t.Fatalf("gone: %+v", v.Episodes[0])
	}
	if code := c.sendJSON("PUT", url, map[string]any{"name": "Mine 2", "paths": []string{paths[1], paths[0]}}, nil); code != 200 {
		t.Fatalf("edit: %d", code)
	}
	if code := c.sendJSON("DELETE", url, nil, nil); code != 204 {
		t.Fatalf("delete: %d", code)
	}
	var files int
	if err := e.db.QueryRow(`SELECT COUNT(*) FROM files WHERE rel LIKE 'S/vol.1%'`).Scan(&files); err != nil || files != 2 {
		t.Fatalf("files touched: %d %v", files, err)
	}
}
