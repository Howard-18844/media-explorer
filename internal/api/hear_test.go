package api

import (
	"bytes"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/davidho/media-explorer/internal/hear"
)

// withHear serves e again with a speech worker that has its models; it is
// never run, so no program is needed.
func (e *env) withHear(t *testing.T) *hear.Worker {
	dir := t.TempDir()
	w := &hear.Worker{DB: e.db, Dir: dir, Temp: t.TempDir(), Binary: "whisper-cli"}
	for _, f := range []string{"ggml-kotoba-whisper-v2.0-q5_0.bin", "ggml-silero-v6.2.0.bin"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	e.deps.Hear = w
	h := New(e.deps)
	t.Cleanup(h.Close)
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	e.srv = srv
	return w
}

func TestHear_AskAndCallOff(t *testing.T) {
	e := newEnv(t)
	w := e.withHear(t)
	admin := e.login()
	other := e.user("kid")
	os.MkdirAll(filepath.Join(e.media, "W"), 0o755)
	e.add("W", "dir", 0, 1, false, "")
	e.diskFile("W/a.mp3", "audio")
	e.diskFile("W/b.mp3", "audio")
	e.diskFile("W/b.lrc", "subtitle") // b has words already

	var st hearState
	if c := admin.decode("GET", "/api/subs/hear?path=media/W/a.mp3", "", &st); c != 200 || !st.Ready || st.State != "none" {
		t.Fatal(c, st)
	}
	if c, b := admin.body("POST", "/api/subs/hear", `{"path":"media/W","lang":"ja"}`); c != 200 || !strings.Contains(b, `"files":1`) {
		t.Fatal(c, b)
	}
	// The folder asked for it when idle; asking for the file makes it somebody's now.
	if c, b := other.body("POST", "/api/subs/hear", `{"path":"media/W/a.mp3","lang":"ja"}`); c != 200 {
		t.Fatal(c, b)
	}
	var direct, gen, id int
	e.db.QueryRow(`SELECT direct, gen, id FROM hear_tasks`).Scan(&direct, &gen, &id)
	if direct != 1 || gen != 0 {
		t.Fatal(direct, gen)
	}
	if c, _ := other.body("DELETE", "/api/subs/hear?path=media/W/a.mp3", ""); c != 403 {
		t.Fatal("another's task called off", c)
	}
	if c, _ := other.body("POST", "/api/subs/hear", `{"path":"media/W/a.mp3","lang":"en"}`); c != 403 {
		t.Fatal(c) // the admin asked first
	}
	// Another language starts over.
	e.exec(`INSERT INTO hear_parts VALUES(?,0,5,'[]')`, id)
	admin.body("POST", "/api/subs/hear", `{"path":"media/W/a.mp3","lang":"en"}`)
	var parts int
	e.db.QueryRow(`SELECT gen, (SELECT COUNT(*) FROM hear_parts) FROM hear_tasks`).Scan(&gen, &parts)
	if gen != 1 || parts != 0 {
		t.Fatal(gen, parts)
	}
	if c := admin.decode("GET", "/api/subs/hear?path=media/W", "", &st); c != 200 || st.State != "waiting" || st.Files != 1 || !st.Cancel {
		t.Fatal(c, st)
	}
	if c, _ := admin.body("DELETE", "/api/subs/hear?path=media/W", ""); c != 204 {
		t.Fatal(c)
	}
	var n int
	e.db.QueryRow(`SELECT COUNT(*) FROM hear_tasks`).Scan(&n)
	if n != 0 {
		t.Fatal(n)
	}

	// An account may have only so many waiting.
	os.MkdirAll(filepath.Join(e.media, "Many"), 0o755)
	e.add("Many", "dir", 0, 1, false, "")
	for i := range maxWaiting + 1 {
		e.diskFile(fmt.Sprintf("Many/%02d.mp3", i), "audio")
	}
	if c, b := other.body("POST", "/api/subs/hear", `{"path":"media/Many","lang":"ja"}`); c != 429 {
		t.Fatal(c, b)
	}
	if c, b := admin.body("POST", "/api/subs/hear", `{"path":"media/Many","lang":"ja"}`); c != 200 {
		t.Fatal(c, b)
	}

	// Without a model it says so.
	os.Remove(filepath.Join(w.Dir, "ggml-silero-v6.2.0.bin"))
	if c, b := admin.body("POST", "/api/subs/hear", `{"path":"media/W/a.mp3","lang":"ja"}`); c != 503 || !strings.Contains(b, msgHearSetup) {
		t.Fatal(c, b)
	}
	if c := admin.decode("GET", "/api/subs/hear?path=media/W/a.mp3", "", &st); c != 200 || st.Ready || st.Why != "model" {
		t.Fatal(c, st)
	}
}

func TestHear_Settings(t *testing.T) {
	e := newEnv(t)
	e.withHear(t)
	admin := e.login()
	other := e.user("kid")
	for _, r := range [][2]string{{"GET", "/api/hear"}, {"PUT", "/api/hear"}, {"POST", "/api/hear/model"}, {"DELETE", "/api/hear/model"}, {"POST", "/api/hear/test"},
		{"POST", "/api/hear/colab"}, {"PUT", "/api/hear/colab"}, {"DELETE", "/api/hear/colab"}, {"POST", "/api/hear/colab/test"}} {
		if c, _ := other.body(r[0], r[1], "{}"); c != 403 {
			t.Error(r, c)
		}
	}
	var out hearSetup
	if c := admin.decode("GET", "/api/hear", "", &out); c != 200 || out.Model != "kotoba" || out.Threads != 2 || !out.Program || len(out.Models) != 4 || !out.Models[0].Installed {
		t.Fatal(c, out)
	}
	if c := admin.decode("PUT", "/api/hear", `{"model":"turbo","threads":3,"address":"http://pc:8080/"}`, &out); c != 200 || out.Address != "http://pc:8080" || out.Threads != 3 {
		t.Fatal(c, out)
	}
	// ASMR has its own address, and is refused without one.
	e.diskFile("a.mp3", "audio")
	if c, _ := admin.body("POST", "/api/subs/hear", `{"path":"media/a.mp3","lang":"zh-hant"}`); c != 503 {
		t.Fatal(c)
	}
	if c := admin.decode("PUT", "/api/hear", `{"model":"turbo","threads":3,"address":"","asmr":"http://pc:8790/"}`, &out); c != 200 || out.Asmr != "http://pc:8790" {
		t.Fatal(c, out)
	}
	var tried struct{ Detail string }
	if c := admin.decode("POST", "/api/hear/test", `{"address":"http://127.0.0.1:1","asmr":true}`, &tried); c != 200 || tried.Detail != msgHearAway {
		t.Fatal(c, tried)
	}
	// Google is not used before somebody signed in, nor where its tool is missing.
	if c, _ := admin.body("PUT", "/api/hear", `{"colab":true}`); c != 400 {
		t.Fatal(c)
	}
	if c, _ := admin.body("POST", "/api/hear/colab", ""); c != 503 {
		t.Fatal(c)
	}
	// A page from before knows nothing of it, and must not take it away.
	if c := admin.decode("PUT", "/api/hear", `{"model":"turbo","threads":3,"address":""}`, &out); c != 200 || out.Asmr != "http://pc:8790" {
		t.Fatal(c, out)
	}
	var st hearState
	if c, b := admin.body("POST", "/api/subs/hear", `{"path":"media/a.mp3","lang":"zh-hant"}`); c != 200 || admin.decode("GET", "/api/subs/hear?path=media/a.mp3", "", &st) != 200 || !st.Asmr || st.State != "waiting" {
		t.Fatal(c, b, st)
	}
	for _, b := range []string{`{"model":"x","threads":2,"address":""}`, `{"model":"turbo","threads":9,"address":""}`, `{"model":"turbo","threads":2,"address":"http://a:b@pc"}`} {
		if c, _ := admin.body("PUT", "/api/hear", b); c != 400 {
			t.Error(b, c)
		}
	}
}

// The subtitle it made is listed, does not count against the limits and is not
// what a translation starts from when somebody's own file is there.
func TestHear_Track(t *testing.T) {
	e := newEnv(t)
	e.withHear(t)
	admin := e.login()
	v := e.diskFile("a.mp3", "audio")
	e.exec(`INSERT INTO subtitle_added(root,rel,name,format,body,user_id,at,heard) VALUES('media','a.mp3','From the sound (ja).srt','srt','1
00:00:01,000 --> 00:00:02,000
x
',1,1,1)`)
	var tracks []subTrack
	admin.decode("GET", fmt.Sprintf("/api/subtitles/%d", v), "", &tracks)
	if len(tracks) != 1 || tracks[0].Lang != "ja" || !tracks[0].Heard || !tracks[0].Removable {
		t.Fatal(tracks)
	}
	var st hearState
	admin.decode("GET", "/api/subs/hear?path=media/a.mp3", "", &st)
	if st.Track != tracks[0].ID {
		t.Fatal(st)
	}
	best, _ := bestTrack([]subTrack{tracks[0], {ID: "f9", From: "beside"}}, "zh-hant")
	if best.ID != "f9" {
		t.Fatal(best)
	}
	// With room for one file, a person's still fits beside it.
	old := maxAddedPerFile
	maxAddedPerFile = 1
	defer func() { maxAddedPerFile = old }()
	var form bytes.Buffer
	m := multipart.NewWriter(&form)
	part, _ := m.CreateFormFile("file", "mine.srt")
	io.WriteString(part, "1\n00:00:01,000 --> 00:00:02,000\ny\n")
	m.Close()
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/subs/add?path=media/a.mp3", &form)
	req.Header.Set("Content-Type", m.FormDataContentType())
	req.Header.Set("X-CSRF-Token", admin.csrf)
	resp, err := admin.hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(tracks[0].URL, "&at=1") {
		t.Fatal(resp.StatusCode, tracks[0].URL)
	}
	e.exec(`INSERT INTO hear_tasks(root,rel,lang,state,at) VALUES('media','a.mp3','ja','done',1)`)
	if c, _ := admin.body("DELETE", "/api/subs/added/"+tracks[0].ID[1:], ""); c != 204 {
		t.Fatal(c)
	}
	var left int
	e.db.QueryRow(`SELECT COUNT(*) FROM hear_tasks`).Scan(&left)
	if left != 0 {
		t.Fatal("still called made")
	}
}

// What one account had made is not another's to make again.
func TestHear_MadeBySomebody(t *testing.T) {
	e := newEnv(t)
	e.withHear(t)
	admin := e.login()
	kid := e.user("kid")
	e.diskFile("a.mp3", "audio")
	e.exec(`INSERT INTO hear_tasks(root,rel,lang,state,user_id,at) VALUES('media','a.mp3','ja','done',1,1)`)
	e.exec(`INSERT INTO subtitle_added(root,rel,name,format,body,user_id,at,heard) VALUES('media','a.mp3','From the sound (ja).srt','srt','x',1,1,1)`)
	refused := func(why string) {
		t.Helper()
		var st hearState
		kid.decode("GET", "/api/subs/hear?path=media/a.mp3", "", &st)
		if c, b := kid.body("POST", "/api/subs/hear", `{"path":"media/a.mp3","lang":"en"}`); c != 403 || !st.Locked {
			t.Fatal(why, c, b, st)
		}
		if c, b := kid.body("POST", "/api/subs/hear", `{"path":"media/a.mp3","lang":"ja"}`); c != 403 {
			t.Fatal(why, c, b)
		}
	}
	refused("done by another")
	// The account that had it made is gone: the task with it, the subtitle not.
	e.exec(`DELETE FROM hear_tasks`)
	e.exec(`UPDATE subtitle_added SET user_id=0`)
	refused("left by an account that is gone")
	if c, b := admin.body("POST", "/api/subs/hear", `{"path":"media/a.mp3","lang":"ja"}`); c != 200 {
		t.Fatal(c, b)
	}
	// An account's own may be made again.
	e.exec(`UPDATE hear_tasks SET state='done', user_id=(SELECT id FROM users WHERE username='kid')`)
	e.exec(`UPDATE subtitle_added SET user_id=(SELECT id FROM users WHERE username='kid')`)
	var st hearState
	kid.decode("GET", "/api/subs/hear?path=media/a.mp3", "", &st)
	if c, b := kid.body("POST", "/api/subs/hear", `{"path":"media/a.mp3","lang":"en"}`); c != 200 || st.Locked {
		t.Fatal(c, b, st)
	}
}
