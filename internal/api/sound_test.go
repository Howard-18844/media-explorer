package api

import (
	"strings"
	"testing"

	"github.com/davidho/media-explorer/internal/volumes"
)

func TestSound_KeepsAndMerges(t *testing.T) {
	e := newEnv(t)
	if code := e.anon().json("GET", "/api/sound", "", nil); code != 401 {
		t.Fatalf("signed out: %d", code)
	}
	c := e.login()
	var got soundReply
	if code := c.json("GET", "/api/sound", "", &got); code != 200 || got.User != "admin" || got.Sound == nil || len(got.Sound) != 0 {
		t.Fatalf("%d %+v", code, got)
	}
	if code := c.json("PUT", "/api/sound", `{"balanceDb":-3,"eq":{"on":true}}`, nil); code != 200 {
		t.Fatal(code)
	}
	if code := c.json("PUT", "/api/sound", `{"skip":{"back":5,"forward":30},"eq":null}`, nil); code != 200 {
		t.Fatal(code)
	}
	got = soundReply{}
	c.json("GET", "/api/sound", "", &got)
	if len(got.Sound) != 2 || string(got.Sound["balanceDb"]) != "-3" || !strings.Contains(string(got.Sound["skip"]), "30") {
		t.Errorf("%s", got.Sound)
	}
	// The other settings are not disturbed by it.
	if code := c.json("GET", "/api/settings", "", nil); code != 200 {
		t.Error(code)
	}
	for _, bad := range []string{`{"boost":3}`, `{"eq":4}`, `{"balanceDb":"left"}`, `[]`, `{"skip":[]}`, `{"eq":{}`} {
		if code := c.json("PUT", "/api/sound", bad, nil); code != 400 {
			t.Errorf("%s: %d", bad, code)
		}
	}
	if code := c.json("PUT", "/api/sound", `{"loops":{"a":"`+strings.Repeat("x", soundMax)+`"}}`, nil); code != 413 {
		t.Errorf("too much: %d", code)
	}
}

func TestLoudness(t *testing.T) {
	e := newEnv(t)
	c := e.login()
	e.add("RJ111111", "dir", 0, 1, false, "")
	e.add("RJ111111/1.mp3", "audio", 5, 1, false, "")
	e.add("RJ111111/2.mp3", "audio", 5, 1, false, "")
	e.add("RJ111111/a.jpg", "image", 5, 1, false, "")
	var w struct {
		Path            string
		LUFS            *float64
		Measured, Total int
	}
	queued := func() (n int) {
		e.db.QueryRow(`SELECT COUNT(*) FROM jobs WHERE kind='loudness'`).Scan(&n)
		return n
	}
	if code := c.json("GET", "/api/loudness?path=media/RJ111111", "", &w); code != 200 || w.Total != 2 || w.LUFS != nil || queued() != 0 {
		t.Fatalf("%d %+v, %d queued", code, w, queued())
	}
	if c.json("GET", "/api/loudness?path=media/RJ111111/1.mp3", "", &w); w.Path != "media/RJ111111" || queued() != 2 {
		t.Fatalf("%+v, %d queued", w, queued())
	}
	if _, err := e.db.Exec(`INSERT INTO loudness VALUES('media','RJ111111/1.mp3',5,1,-20,0),('media','RJ111111/2.mp3',5,1,-20,0)`); err != nil {
		t.Fatal(err)
	}
	if c.json("GET", "/api/loudness?path=media/RJ111111/1.mp3", "", &w); w.LUFS == nil || *w.LUFS != -20 {
		t.Errorf("%+v", w)
	}
	for p, want := range map[string]int{"media/RJ111111/a.jpg": 400, "media/none": 404, "nowhere/x": 404, "": 400, "media": 400, "media/../x": 400} {
		if code := c.json("GET", "/api/loudness?path="+p, "", nil); code != want {
			t.Errorf("%q: %d, want %d", p, code, want)
		}
	}
	if code := e.anon().json("GET", "/api/loudness?path=media/RJ111111", "", nil); code != 401 {
		t.Errorf("signed out: %d", code)
	}
}

type allGone struct{}

func (allGone) List() []volumes.Volume     { return nil }
func (allGone) Online(string, string) bool { return false }

func TestLoudness_Offline(t *testing.T) {
	e := newDrivesEnv(t, allGone{})
	e.addIn("drives", "D/1.mp3", "audio", 5, 1, false, "")
	if code := e.login().json("GET", "/api/loudness?path=drives/D/1.mp3", "", nil); code != 409 {
		t.Errorf("%d", code)
	}
}
