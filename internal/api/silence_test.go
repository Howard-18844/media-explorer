package api

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestSilences(t *testing.T) {
	e := newEnv(t)
	c := e.login()
	e.add("RJ111111", "dir", 0, 1, false, "")
	id := e.add("RJ111111/1.mp3", "audio", 5, 1, false, "")
	e.add("RJ111111/v.mp4", "video", 5, 1, false, "")
	for _, n := range []string{"1.mp3", "v.mp4"} {
		full := filepath.Join(e.media, "RJ111111", n)
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("12345"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	kept := filepath.Join(e.gen.CacheDir, "silence", fmt.Sprintf("%d-5-1-65.json", id))
	if err := os.MkdirAll(filepath.Dir(kept), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(kept, []byte(`{"spans":[[1000,7000]]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var got silenceReply
	if code := c.json("GET", "/api/silences?path=media/RJ111111/1.mp3", "", &got); code != 200 || got.State != "ready" || len(got.Spans) != 1 || got.Spans[0][1] != 7000 {
		t.Fatalf("%d %+v", code, got)
	}
	for _, p := range []string{"media/RJ111111/v.mp4", "media/RJ111111"} {
		got = silenceReply{}
		if code := c.json("GET", "/api/silences?path="+p, "", &got); code != 200 || got.State != "none" || got.Spans == nil {
			t.Errorf("%s: %d %+v", p, code, got)
		}
	}
	for p, want := range map[string]int{"media/none.mp3": 404, "nowhere/x": 404, "": 400, "media/../x": 400} {
		if code := c.json("GET", "/api/silences?path="+p, "", nil); code != want {
			t.Errorf("%q: %d, want %d", p, code, want)
		}
	}
	if code := e.anon().json("GET", "/api/silences?path=media/RJ111111/1.mp3", "", nil); code != 401 {
		t.Errorf("signed out: %d", code)
	}
	if code := c.json("PUT", "/api/sound", `{"silence":{"on":true,"s":4}}`, nil); code != 200 {
		t.Error(code)
	}
	if code := c.json("PUT", "/api/sound", `{"silence":true}`, nil); code != 400 {
		t.Error(code)
	}
}
