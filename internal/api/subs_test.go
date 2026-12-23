package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/davidho/media-explorer/internal/subs"
)

func (c *client) addSub(query, name, body string) (int, string) {
	c.t.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	f, _ := w.CreateFormFile("file", name)
	io.WriteString(f, body)
	w.Close()
	req, _ := http.NewRequest("POST", c.base+"/api/subs/add?"+query, &b)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("X-CSRF-Token", c.csrf)
	resp, err := c.hc.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(out)
}

func (c *client) text(p string) (int, string) {
	c.t.Helper()
	resp := c.do("GET", p, "")
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// put writes a file into the media root and indexes it.
func (e *env) put(rel, kind, body string) int64 {
	e.t.Helper()
	abs := filepath.Join(e.media, filepath.FromSlash(rel))
	os.MkdirAll(filepath.Dir(abs), 0o755)
	if err := os.WriteFile(abs, []byte(body), 0o644); err != nil {
		e.t.Fatal(err)
	}
	return e.add(rel, kind, int64(len(body)), 1, false, "")
}

const vttHi = "WEBVTT\n\n00:00:01.000 --> 00:00:02.000\nhi\n"


func TestSubsFlow(t *testing.T) {
	e := newEnv(t)
	c := e.login()
	os.MkdirAll(filepath.Join(e.media, "W"), 0o755)
	e.add("W", "dir", 0, 1, false, "")
	e.add("V", "dir", 0, 1, false, "")
	song := e.put("W/01 おやすみ.wav", "audio", "x")
	e.put("V/01 おやすみ.vtt", "subtitle", vttHi)
	const p = "path=media/W/01%20%E3%81%8A%E3%82%84%E3%81%99%E3%81%BF.wav"
	const jp = `"media/W/01 おやすみ.wav"`

	code, body := c.addSub(p, "words.txt", "first\nsecond")
	if code != 200 {
		t.Fatal(code, body)
	}
	var tracks []subTrack
	list := func() []subTrack {
		tracks = nil
		if code := c.json("GET", "/api/subtitles/"+itoa(song), "", &tracks); code != 200 {
			t.Fatal("list", code)
		}
		return tracks
	}
	if l := list(); len(l) != 1 || l[0].From != "added" || !l[0].Untimed || !l[0].Removable {
		t.Fatalf("%+v", l)
	}
	added := tracks[0]
	if code, got := c.text(added.URL); code != 200 || !strings.Contains(got, "second") {
		t.Fatal(code, got)
	}

	var found []subMatch
	if code := c.json("GET", "/api/subs/matches?"+p, "", &found); code != 200 || len(found) != 1 || found[0].Path != "media/V/01 おやすみ.vtt" {
		t.Fatalf("matches %d %+v", code, found)
	}
	link := `{"path":` + jp + `,"from":"media/V/01 おやすみ.vtt","use":true}`
	if code := c.json("PUT", "/api/subs/link", link, nil); code != 204 {
		t.Fatal("link", code)
	}
	if l := list(); len(l) != 2 || l[0].From != "found" {
		t.Fatalf("%+v", l)
	}
	f := tracks[0]
	if code := c.json("PUT", "/api/subs/offset", `{"path":`+jp+`,"track":"`+f.ID+`","ms":500}`, nil); code != 204 {
		t.Fatal("offset", code)
	}
	if l := list(); l[0].Offset != 500 || l[1].Offset != 0 {
		t.Fatalf("%+v", l)
	}
	if code := c.json("PUT", "/api/subs/link", strings.Replace(link, "true", "false", 1), nil); code != 204 {
		t.Fatal("unlink", code)
	}
	if code := c.json("GET", "/api/subs/matches?"+p, "", &found); code != 200 || len(found) != 0 {
		t.Fatalf("a refused file is offered again: %+v", found)
	}

	// Another encoding, chosen by hand.
	if code, body := c.addSub(p, "big5.lrc", "[00:01.00]\xa7A\xa6n"); code != 200 {
		t.Fatal(code, body)
	}
	if code, got := c.text("/api/subtitle/" + itoa(song) + "?added=2&charset=cp1252"); code != 200 || strings.Contains(got, "你好") {
		t.Fatal(code, got)
	}
	if code, got := c.text("/api/subtitle/" + itoa(song) + "?added=2&charset=big5"); code != 200 || !strings.Contains(got, "你好") {
		t.Fatal(code, got)
	}

	// Saved beside: numbered when the name is taken, never over a file.
	os.WriteFile(filepath.Join(e.media, "W", "01 おやすみ.vtt"), []byte("mine"), 0o644)
	if code, body := c.addSub(p+"&beside=1", "x.vtt", vttHi); code != 200 || !strings.Contains(body, "(2).vtt") {
		t.Fatal(code, body)
	}
	if b, _ := os.ReadFile(filepath.Join(e.media, "W", "01 おやすみ.vtt")); string(b) != "mine" {
		t.Fatal("overwritten")
	}

	if code := c.json("DELETE", "/api/subs/added/"+added.ID[1:], "", nil); code != 204 {
		t.Fatal("delete", code)
	}
}

func TestSubsRefusals(t *testing.T) {
	e := newDrivesEnv(t, fakeVols{off: map[string]bool{"drives/USB1": true}})
	c := e.login()
	e.put("a.mp3", "audio", "x")
	e.addIn("drives", "USB1/b.mp3", "audio", 1, 1, false, "")
	for name, tc := range map[string]struct {
		query, file, body string
		want              int
	}{
		"type":    {"path=media/a.mp3", "a.exe", "hi", 415},
		"binary":  {"path=media/a.mp3", "a.srt", "a\x00b", 415},
		"big":     {"path=media/a.mp3", "a.txt", strings.Repeat("a\n", 3<<20), 413},
		"offline": {"path=drives/USB1/b.mp3", "a.txt", "hi", 409},
		"charset": {"path=media/a.mp3&beside=1", "a.txt", "hi", 422},
	} {
		if code, body := c.addSub(tc.query, tc.file, tc.body); code != tc.want {
			t.Errorf("%s: %d %s, want %d", name, code, body, tc.want)
		}
	}
	for _, p := range []string{"/api/subs/matches?path=drives/USB1/b.mp3"} {
		if code, _ := c.text(p); code != 409 {
			t.Error(p, code)
		}
	}
	e.db.Exec(`UPDATE users SET is_admin=0`)
	if code, _ := c.addSub("path=media/a.mp3&beside=1", "a.vtt", vttHi); code != 403 {
		t.Error("non-admin beside", code)
	}
}

type echo struct{}

func (echo) Text(_ context.Context, prompt string, _ int) (string, error) {
	var in map[string]string
	if err := json.Unmarshal([]byte(prompt[strings.LastIndex(prompt, "Lines to translate: ")+20:]), &in); err != nil {
		return "", err
	}
	for k, v := range in {
		in[k] = "T:" + v
	}
	b, err := json.Marshal(in)
	return string(b), err
}

func TestTranslationOfATrackAndAWork(t *testing.T) {
	e := newEnv(t)
	tr := &subs.Translator{DB: e.db, Services: []subs.Chat{echo{}}}
	deps := e.deps
	deps.Subs = tr
	e.srv.Config.Handler = New(deps)
	c := e.login()
	os.MkdirAll(filepath.Join(e.media, "W"), 0o755)
	e.add("W", "dir", 0, 1, false, "")
	song := e.put("W/1.mp3", "audio", "x")
	e.put("W/1.vtt", "subtitle", vttHi)
	e.put("W/2.mp3", "audio", "x")

	step := func() {
		for range 5 {
			if wait, err := tr.Step(context.Background()); err != nil {
				t.Fatal(err)
			} else if wait > 0 {
				return
			}
		}
	}
	var st translationState
	if code := c.json("POST", "/api/subs/translation", `{"path":"media/W/1.mp3","lang":"zh-hant"}`, nil); code != 200 {
		t.Fatal(code)
	}
	step()
	if c.json("GET", "/api/subs/translation?path=media/W/1.mp3&lang=zh-hant", "", &st); st.State != "done" || st.Done != 1 || st.Total != 1 {
		t.Fatalf("%+v", st)
	}
	var tracks []subTrack
	c.json("GET", "/api/subtitles/"+itoa(song), "", &tracks)
	if _, got := c.text(tracks[0].URL + "?lang=zh-hant&show=both"); !strings.Contains(got, "hi\nT:hi") {
		t.Fatal(got)
	}
	if code := c.json("POST", "/api/subs/translation", `{"path":"media/W","lang":"en"}`, nil); code != 200 {
		t.Fatal(code)
	}
	step()
	if c.json("GET", "/api/subs/translation?path=media/W&lang=en", "", &st); st.State != "done" || st.Done != 2 || st.Total != 2 {
		t.Fatalf("%+v", st)
	}
}
