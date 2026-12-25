package hear

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"modernc.org/sqlite"

	"github.com/davidho/media-explorer/internal/db"
	"github.com/davidho/media-explorer/internal/idle"
)

// The test binary stands in for whisper-cli when HEAR_FAKE_LOG is set: it
// notes how it was called and hears what HEAR_FAKE_MODE says.
func TestMain(m *testing.M) {
	log := os.Getenv("HEAR_FAKE_LOG")
	if log == "" {
		os.Exit(m.Run())
	}
	arg := func(name string) string {
		if i := slices.Index(os.Args, name); i >= 0 && i+1 < len(os.Args) {
			return os.Args[i+1]
		}
		return ""
	}
	before, _ := os.ReadFile(log)
	n := strings.Count(string(before), "\n") + 1
	f, _ := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	fmt.Fprintln(f, strings.Join(os.Args[1:], " "))
	f.Close()
	text := fmt.Sprintf("line %d", n)
	switch os.Getenv("HEAR_FAKE_MODE") {
	case "fail":
		fmt.Fprintln(os.Stderr, "boom")
		os.Exit(3)
	case "slow":
		time.Sleep(30 * time.Second)
	case "quiet-with-vad":
		if slices.Contains(os.Args, "--vad") {
			text = ""
		}
	case "nothing":
		text = "ご視聴ありがとうございました。"
	}
	lang := arg("-l")
	if lang == "auto" {
		lang = "ja"
	}
	out := map[string]any{"result": map[string]any{"language": lang}, "transcription": []any{
		map[string]any{"offsets": map[string]int{"from": 500, "to": 900}, "text": " " + text}}}
	b, _ := json.Marshal(out)
	os.WriteFile(arg("-of")+".json", b, 0o644)
	os.Exit(0)
}

func needFFmpeg(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is not here")
	}
}

func ffmpeg(t *testing.T, args ...string) {
	t.Helper()
	if out, err := exec.Command("ffmpeg", append([]string{"-nostdin", "-v", "error", "-y"}, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

// tone is a WAV of secs seconds with silence between quiet[0] and quiet[1].
func tone(t *testing.T, path string, secs float64, quiet ...float64) {
	t.Helper()
	pcm := make([]int16, int(secs*rate))
	for i := range pcm {
		at := float64(i) / rate
		if len(quiet) == 2 && at >= quiet[0] && at < quiet[1] {
			continue
		}
		pcm[i] = int16(8000 * (i%32 - 16) / 16)
	}
	if err := os.WriteFile(path, wav(pcm), 0o644); err != nil {
		t.Fatal(err)
	}
}

type fixture struct {
	*Worker
	t        *testing.T
	d        *sql.DB
	log, dir string
	file     string // what every task listens to
	version  string
}

func setup(t *testing.T, secs float64) *fixture {
	needFFmpeg(t)
	dir := t.TempDir()
	d, err := db.Open(filepath.Join(dir, "me.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	f := &fixture{t: t, d: d, dir: dir, log: filepath.Join(dir, "calls"), file: filepath.Join(dir, "in.wav"), version: "1"}
	tone(t, f.file, secs)
	t.Setenv("HEAR_FAKE_LOG", f.log)
	t.Setenv("HEAR_FAKE_MODE", "")
	f.restart()
	f.install("kotoba", vad.ID)
	return f
}

// restart is a new worker on the same database and folders.
func (f *fixture) restart() {
	f.Worker = &Worker{DB: f.d, Binary: os.Args[0], Dir: filepath.Join(f.dir, "models"), Temp: filepath.Join(f.dir, "temp"),
		PartMs: 4000, SlackMs: 1000, WatchEvery: 20 * time.Millisecond, Calm: -1}
	f.Source = func(context.Context, string, string, bool) (Source, error) {
		return Source{Path: f.file, Version: f.version}, nil
	}
}

func (f *fixture) install(ids ...string) {
	os.MkdirAll(f.Dir, 0o755)
	for _, id := range ids {
		m, ok := f.model(id)
		if id == vad.ID {
			m, ok = vad, true
		}
		if !ok {
			f.t.Fatal(id)
		}
		if err := os.WriteFile(f.path(m.File), []byte("x"), 0o644); err != nil {
			f.t.Fatal(err)
		}
	}
}

func (f *fixture) ask(lang string) int64 {
	f.t.Helper()
	var id int64
	if err := f.d.QueryRow(`INSERT INTO hear_tasks(root,rel,lang,state,direct,at,user_id) VALUES('m','a.mp3',?,'waiting',1,1,1)
		ON CONFLICT(root,rel) DO UPDATE SET state='waiting', lang=excluded.lang, gen=gen+1, done_ms=0, version='' RETURNING id`, lang).Scan(&id); err != nil {
		f.t.Fatal(err)
	}
	return id
}

func (f *fixture) step() time.Duration {
	f.t.Helper()
	wait, err := f.Step(context.Background())
	if err != nil {
		f.t.Fatal(err)
	}
	return wait
}

// finish steps until the task is no longer waiting.
func (f *fixture) finish() (state, problem string) {
	f.t.Helper()
	for range 50 {
		var wait time.Duration
		wait = f.step()
		if err := f.d.QueryRow(`SELECT state, problem FROM hear_tasks`).Scan(&state, &problem); err != nil {
			f.t.Fatal(err)
		}
		if state != "waiting" || wait > 0 {
			return
		}
	}
	f.t.Fatal("it never ends")
	return
}

func (f *fixture) subtitle() (name, body string) {
	f.t.Helper()
	var b []byte
	err := f.d.QueryRow(`SELECT name, body FROM subtitle_added WHERE root='m' AND rel='a.mp3' AND heard=1`).Scan(&name, &b)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		f.t.Fatal(err)
	}
	return name, string(b)
}

func (f *fixture) calls() []string {
	b, _ := os.ReadFile(f.log)
	return strings.Split(strings.TrimRight(string(b), "\n"), "\n")
}

func TestParts_ResumeAndReplace(t *testing.T) {
	f := setup(t, 10)
	f.ask("ja")
	f.step()
	var done int64
	f.d.QueryRow(`SELECT done_ms FROM hear_tasks`).Scan(&done)
	if done != 4000 {
		t.Fatal(done)
	}
	if name, _ := f.subtitle(); name != "" {
		t.Fatal("kept before the end")
	}
	f.restart()
	if state, problem := f.finish(); state != "done" {
		t.Fatal(state, problem)
	}
	name, body := f.subtitle()
	// Three parts, at 0, 4 and 8 s, each heard once.
	want := "1\n00:00:00,500 --> 00:00:00,900\nline 1\n\n2\n00:00:04,500 --> 00:00:04,900\nline 2\n\n3\n00:00:08,500 --> 00:00:08,900\nline 3\n\n"
	if name != "From the sound (ja).srt" || body != want {
		t.Fatalf("%q %q", name, body)
	}
	c := f.calls()
	if len(c) != 3 || !strings.Contains(c[0], "--vad") || !strings.Contains(c[0], "-vt 0.3 -vp 200") || !strings.Contains(c[0], "-mc 64 -et 2.8") || !strings.Contains(c[0], "-t 2 ") {
		t.Fatal(c)
	}
	if left, _ := os.ReadDir(f.Temp); len(left) != 0 {
		t.Fatal("temp files left", left)
	}
	var parts, id, id2 int
	f.d.QueryRow(`SELECT COUNT(*) FROM hear_parts`).Scan(&parts)
	f.d.QueryRow(`SELECT id FROM subtitle_added`).Scan(&id)
	if parts != 0 || f.Speed("kotoba") <= 0 {
		t.Fatal(parts, f.Speed("kotoba"))
	}
	f.ask("ja")
	f.finish()
	f.d.QueryRow(`SELECT id FROM subtitle_added`).Scan(&id2)
	var n int
	f.d.QueryRow(`SELECT COUNT(*) FROM subtitle_added`).Scan(&n)
	if _, body := f.subtitle(); n != 1 || id != id2 || !strings.Contains(body, "line 4") {
		t.Fatal(n, id, id2, body)
	}
}

func TestAnotherFileStartsOver(t *testing.T) {
	f := setup(t, 10)
	f.ask("ja")
	f.step()
	f.version = "2"
	f.finish()
	if _, body := f.subtitle(); strings.Contains(body, "line 1\n") {
		t.Fatal(body)
	}
}

func TestCut_AtAPause(t *testing.T) {
	f := setup(t, 1)
	tone(t, f.file, 10, 3.2, 3.6)
	p, err := f.cut(context.Background(), f.file, t.TempDir(), 0)
	if err != nil || p.next < 3200 || p.next > 3600 || p.last || !p.sound {
		t.Fatal(p, err)
	}
	// No pause near: cut at the part's length, the sound running on a little.
	p, err = f.cut(context.Background(), f.file, t.TempDir(), p.next)
	if err != nil || p.next < 7200 || p.next > 7600 || p.last {
		t.Fatal(p, err)
	}
	if info, _ := os.Stat(p.wav); info.Size() != 44+(4000+1000)*perMs*2 {
		t.Fatal(info.Size())
	}
	if p, err = f.cut(context.Background(), f.file, t.TempDir(), 9000); err != nil || !p.last || p.next != 10000 {
		t.Fatal(p, err)
	}
	// Past the end: nothing, and it ends.
	if p, err = f.cut(context.Background(), f.file, t.TempDir(), 20000); err != nil || !p.last || p.next != 20000 || p.sound {
		t.Fatal(p, err)
	}
}

// Times stay those of the file: a VBR MP3 read from the middle, and a video
// whose sound starts late.
func TestCut_Times(t *testing.T) {
	f := setup(t, 1)
	f.PartMs = 9000
	dir := t.TempDir()
	in := filepath.Join(dir, "in.wav")
	tone(t, in, 12, 0, 8) // the sound begins at 8 s
	mp3 := filepath.Join(dir, "a.mp3")
	ffmpeg(t, "-i", in, "-c:a", "libmp3lame", "-q:a", "6", mp3)
	late := filepath.Join(dir, "late.mkv")
	tone(t, in, 4)
	ffmpeg(t, "-f", "lavfi", "-i", "color=s=64x64:r=5:d=12", "-itsoffset", "8", "-i", in, "-map", "0:v", "-map", "1:a", "-c:v", "mpeg4", "-c:a", "aac", late)
	for _, c := range []struct {
		path  string
		start int64
	}{{mp3, 6000}, {late, 0}, {late, 6000}} {
		p, err := f.cut(context.Background(), c.path, t.TempDir(), c.start)
		if err != nil {
			t.Fatal(c, err)
		}
		b, _ := os.ReadFile(p.wav)
		first := -1
		for i := 44; i+1 < len(b); i += 2 {
			if v := int16(uint16(b[i]) | uint16(b[i+1])<<8); v > 1000 || v < -1000 {
				first = (i - 44) / 2 / perMs
				break
			}
		}
		if got := c.start + int64(first); got < 7800 || got > 8200 {
			t.Error(filepath.Base(c.path), "from", c.start, "sound at", got)
		}
	}
}

func TestClean(t *testing.T) {
	l := func(s int64, text string) Line { return Line{s, s + 900, text} }
	got := Clean([]Line{l(0, "ご視聴ありがとうございました。"), l(1000, "ご清聴ありがとうございました"), l(2000, "チャンネル登録よろしくお願いします！"),
		l(3000, "字幕は視聴者の皆様により提供しました"), l(4000, "ご視聴ありがとうございました、また明日ね"), l(5000, "  "), {6000, 6000, "no time"}, {-5, 5, "before"},
		l(7000, "ねえ"), l(8000, "ねえ。"), l(9000, "ねえ"), l(10000, "ねえ"), l(11000, "ねえ"), l(12000, "うん"), l(13000, "うん"), l(12500, "Thank you.")})
	var texts []string
	for _, x := range got {
		texts = append(texts, x.Text)
	}
	if want := []string{"ご視聴ありがとうございました、また明日ね", "ねえ", "うん", "Thank you.", "うん"}; !slices.Equal(texts, want) {
		t.Fatal(texts)
	}
	all := join([]Line{{3000, 5200, "おやすみなさい"}}, []Line{{4000, 5300, "なさい。"}, {6000, 7000, "またね"}})
	if len(all) != 2 || all[0].End != 5300 || all[0].Text != "おやすみなさい" {
		t.Fatal(all)
	}
	if got := string(SRT([]Line{{3723004, 3724000, "a <b> & c"}})); got != "1\n01:02:03,004 --> 01:02:04,000\na <b> & c\n\n" {
		t.Fatalf("%q", got)
	}
}

func TestVADFindsNothing_OnceWithout(t *testing.T) {
	f := setup(t, 3)
	t.Setenv("HEAR_FAKE_MODE", "quiet-with-vad")
	f.ask("ja")
	f.finish()
	c := f.calls()
	if _, body := f.subtitle(); len(c) != 2 || strings.Contains(c[1], "--vad") || !strings.Contains(body, "line 2") {
		t.Fatal(c, body)
	}
}

func TestNoSpeech_KeepsWhatWasThere(t *testing.T) {
	f := setup(t, 3)
	f.ask("ja")
	f.finish()
	_, before := f.subtitle()
	t.Setenv("HEAR_FAKE_MODE", "nothing")
	f.ask("ja")
	state, problem := f.finish()
	if _, after := f.subtitle(); state != "failed" || problem != noSpeech || after != before {
		t.Fatal(state, problem, after)
	}
}

func TestFailedPart_KeepsTheOthers(t *testing.T) {
	f := setup(t, 10)
	f.ask("ja")
	f.step()
	t.Setenv("HEAR_FAKE_MODE", "fail")
	state, problem := f.finish()
	var parts int
	f.d.QueryRow(`SELECT COUNT(*) FROM hear_parts`).Scan(&parts)
	if state != "failed" || !strings.Contains(problem, "could not do this file") || parts != 1 {
		t.Fatal(state, problem, parts)
	}
}

func TestCalledOff_WhileRunning(t *testing.T) {
	f := setup(t, 10)
	id := f.ask("ja")
	t.Setenv("HEAR_FAKE_MODE", "slow")
	done := make(chan error)
	go func() { _, err := f.Step(context.Background()); done <- err }()
	for {
		if _, err := os.Stat(f.log); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	f.d.Exec(`DELETE FROM hear_tasks WHERE id=?`, id)
	f.Stop(id)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("it goes on")
	}
	var n int
	f.d.QueryRow(`SELECT (SELECT COUNT(*) FROM hear_tasks)+(SELECT COUNT(*) FROM hear_parts)`).Scan(&n)
	if n != 0 {
		t.Fatal(n)
	}
}

func TestAutoAndOtherLanguages(t *testing.T) {
	f := setup(t, 6)
	f.ask("auto")
	if state, problem := f.finish(); state != "failed" || !strings.Contains(problem, "only knows Japanese") {
		t.Fatal(state, problem)
	}
	f.install("turbo")
	f.ask("auto")
	f.finish()
	name, _ := f.subtitle()
	c := f.calls()
	if name != "From the sound (ja).srt" || !strings.Contains(c[0], "large-v3-turbo") || !strings.Contains(c[0], "-l auto") || !strings.Contains(c[1], "-l ja") {
		t.Fatal(name, c)
	}
}

func TestWaitsForQuiet(t *testing.T) {
	f := setup(t, 3)
	f.ask("ja")
	f.d.Exec(`UPDATE hear_tasks SET direct=0`)
	f.Idle = idle.New(time.Hour)
	f.Idle.Touch()
	if f.step() <= 0 {
		t.Fatal("worked while the app is used")
	}
	f.d.Exec(`UPDATE hear_tasks SET direct=1`)
	watching := true
	f.Watching = func() bool { return watching }
	if f.step() <= 0 {
		t.Fatal("worked while a video is converted")
	}
	watching = false
	if state, _ := f.finish(); state != "done" {
		t.Fatal(state)
	}
}

func TestRemote(t *testing.T) {
	f := setup(t, 3)
	var fail atomic.Bool
	var lang atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail.Load() {
			http.Error(w, "no", 500)
			return
		}
		file, _, err := r.FormFile("file")
		if r.URL.Path != heardPath || err != nil || r.FormValue("response_format") != "verbose_json" {
			http.Error(w, "bad", 400)
			return
		}
		head := make([]byte, 4)
		io.ReadFull(file, head)
		lang.Store(string(head) + " " + r.FormValue("language"))
		fmt.Fprint(w, `{"language":"japanese","segments":[{"start":1.5,"end":2,"text":" from there"}]}`)
	}))
	defer srv.Close()
	f.Check(&Settings{Model: "kotoba", Threads: 2})
	if err := f.SetSettings(Settings{"kotoba", 2, srv.URL, "", false}); err != nil {
		t.Fatal(err)
	}
	if err := Test(context.Background(), srv.URL, "en"); err != nil {
		t.Fatal(err)
	}
	f.ask("auto")
	f.finish()
	if name, body := f.subtitle(); name != "From the sound (ja).srt" || !strings.Contains(body, "00:00:01,500") || !strings.Contains(body, "from there") ||
		lang.Load() != "RIFF auto" || f.Speed(remoteKey) <= 0 {
		t.Fatal(name, body, lang.Load())
	}
	// It fails: this server does it.
	fail.Store(true)
	f.ask("ja")
	f.finish()
	if _, body := f.subtitle(); !strings.Contains(body, "line 1") {
		t.Fatal(body)
	}
	// It is away and there is nothing here: the task waits.
	srv.Close()
	f.Binary = ""
	f.ask("ja")
	if state, problem := f.finish(); state != "waiting" || !strings.Contains(problem, "could not be reached") {
		t.Fatal(state, problem)
	}
}

// Chinese for ASMR is only written by its own computer. While that is off the
// task waits, whatever this server could do, and stays first in the row.
func TestAsmr(t *testing.T) {
	f := setup(t, 6)
	var parts atomic.Int32
	answer := `{"language":"zh-hant","segments":[{"start":0.5,"end":1,"text":"晚安"}]}`
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("language") != "ja" || r.FormValue("task") != "translate" {
			http.Error(w, "bad", 422)
			return
		}
		parts.Add(1)
		fmt.Fprint(w, answer)
	})
	f.ask(Asmr)
	if state, problem := f.finish(); state != "waiting" || !strings.Contains(problem, "set this up") {
		t.Fatal(state, problem)
	}
	srv := httptest.NewUnstartedServer(h)
	addr := srv.Listener.Addr().String()
	srv.Listener.Close() // off
	if err := f.SetSettings(Settings{"kotoba", 2, "", "http://" + addr, false}); err != nil {
		t.Fatal(err)
	}
	f.ask(Asmr)
	f.d.Exec(`UPDATE hear_tasks SET direct=1`)
	state, problem := f.finish()
	var direct bool
	f.d.QueryRow(`SELECT direct FROM hear_tasks`).Scan(&direct)
	if state != "waiting" || !strings.Contains(problem, "turned on") || !direct || strings.Join(f.calls(), "") != "" {
		t.Fatal(state, problem, direct, f.calls())
	}
	if wait := f.step(); wait <= 0 || wait > awayWait {
		t.Fatal("looked for again after", wait)
	}
	l, err := net.Listen("tcp", addr) // on
	if err != nil {
		t.Skip(err)
	}
	srv.Listener = l
	srv.Start()
	defer srv.Close()
	f.Wake()
	if state, problem := f.finish(); state != "done" {
		t.Fatal(state, problem)
	}
	if name, body := f.subtitle(); name != "From the sound (zh-hant).srt" || !strings.Contains(body, "晚安") || parts.Load() < 2 || strings.Join(f.calls(), "") != "" || f.Speed(AsmrKey) <= 0 {
		t.Fatal(name, body, parts.Load(), f.calls())
	}
	// Another speech program at that address is not taken for it.
	answer = `{"language":"english","segments":[]}`
	if Test(context.Background(), srv.URL, Asmr) == nil {
		t.Fatal("taken for the ASMR program")
	}
}

func TestRemote_NeverSendsOn(t *testing.T) {
	var reached atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached.Store(true) }))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	if Test(context.Background(), srv.URL, "en") == nil || reached.Load() {
		t.Fatal("followed")
	}
}

func TestCleanAddress(t *testing.T) {
	for in, want := range map[string]string{"": "", " http://pc:8080/ ": "http://pc:8080", "https://10.0.0.2/v1/audio/transcriptions": "https://10.0.0.2"} {
		if got, err := CleanAddress(in); err != nil || got != want {
			t.Error(in, got, err)
		}
	}
	for _, in := range []string{"pc:8080", "ftp://pc", "http://u:p@pc", "http://", "file:///etc/passwd", "http://pc?a=1"} {
		if _, err := CleanAddress(in); err == nil {
			t.Error("taken", in)
		}
	}
}

func TestDownload(t *testing.T) {
	data := []byte(strings.Repeat("model", 100_000))
	sum := sha256.Sum256(data)
	var ranges []string
	var cut atomic.Bool
	cut.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ranges = append(ranges, r.URL.Path+" "+r.Header.Get("Range"))
		if cut.Swap(false) && r.URL.Path == "/m" {
			w.Header().Set("Content-Length", fmt.Sprint(len(data)))
			w.Write(data[:1000]) // and then it breaks off
			w.(http.Flusher).Flush()
			time.Sleep(200 * time.Millisecond)
			return
		}
		http.ServeContent(w, r, "m", time.Time{}, strings.NewReader(string(data)))
	}))
	defer srv.Close()
	hash := hex.EncodeToString(sum[:])
	w := &Worker{Dir: t.TempDir(), Base: srv.URL, Models: []Model{{ID: "m", File: "m.bin", URL: "m", SHA256: hash, Size: int64(len(data))},
		{ID: "bad", File: "bad.bin", URL: "bad", SHA256: "00", Size: int64(len(data))}}}
	d, err := db.Open(filepath.Join(t.TempDir(), "me.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	w.DB = d
	// The voice detector is real and large for a test: it is taken as there.
	os.WriteFile(w.path(vad.File), []byte("x"), 0o644)
	get := func(id string) Progress {
		t.Helper()
		if err := w.Download(id); err != nil {
			t.Fatal(err)
		}
		<-w.download.over
		return w.Downloading()
	}
	if p := get("m"); p.Problem == "" || p.Active || w.installed(w.Models[0]) {
		t.Fatal(p)
	}
	if p := get("m"); p.Problem != "" || p.Done != int64(len(data)) || !w.installed(w.Models[0]) {
		t.Fatal(p)
	}
	if got := ranges[len(ranges)-1]; got != "/m bytes=1000-" {
		t.Fatal(ranges)
	}
	if b, _ := os.ReadFile(w.path("m.bin")); string(b) != string(data) {
		t.Fatal("not the same")
	}
	if p := get("bad"); !strings.Contains(p.Problem, "not the model") {
		t.Fatal(p)
	}
	if _, err := os.Stat(w.path("bad.bin.part")); err == nil || w.installed(w.Models[1]) {
		t.Fatal("kept what is wrong")
	}
	// A part that is whole already is taken after its sum is checked.
	os.Remove(w.path("m.bin"))
	os.WriteFile(w.path("m.bin.part"), data, 0o644)
	if p := get("m"); p.Problem != "" || !w.installed(w.Models[0]) {
		t.Fatal(p)
	}
	w.Free = func(string) (int64, error) { return 1000, nil }
	os.Remove(w.path("m.bin"))
	if err := w.Download("m"); !errors.Is(err, ErrNoRoom) {
		t.Fatal(err)
	}
}

// again lets a task that was put off have its next go at once.
func (f *fixture) again(id int64) (state, problem string, direct bool) {
	f.t.Helper()
	delete(f.later, id)
	f.Step(context.Background())
	if err := f.d.QueryRow(`SELECT state, problem, direct FROM hear_tasks`).Scan(&state, &problem, &direct); err != nil {
		f.t.Fatal(err)
	}
	return
}

func TestRetries_End(t *testing.T) {
	f := setup(t, 10)
	id := f.ask("ja")
	f.step() // one part is done
	f.Binary = filepath.Join(f.dir, "no-such-program")
	for n := 1; n < 5; n++ {
		if state, _, direct := f.again(id); state != "waiting" || direct {
			t.Fatal(n, state, direct)
		}
		f.Wake() // something else being asked for must not count, nor forget
	}
	state, problem, _ := f.again(id)
	var parts int
	f.d.QueryRow(`SELECT COUNT(*) FROM hear_parts`).Scan(&parts)
	if state != "failed" || !strings.Contains(problem, "5 times") || parts != 1 {
		t.Fatal(state, problem, parts)
	}
}

func TestRetries_AnswersBadly(t *testing.T) {
	f := setup(t, 3)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "no", 500) }))
	defer srv.Close()
	f.SetSettings(Settings{"kotoba", 2, srv.URL, "", false})
	f.Binary = ""
	id := f.ask("ja")
	var state string
	for range 5 {
		state, _, _ = f.again(id)
	}
	if state != "failed" {
		t.Fatal(state)
	}
}

// A second computer that is off is waited for: no attempt is counted and the
// drive is left alone.
func TestRetries_OtherComputerOff(t *testing.T) {
	f := setup(t, 3)
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	f.SetSettings(Settings{"kotoba", 2, srv.URL, "", false})
	f.Binary = ""
	read := 0
	source := f.Source
	f.Source = func(ctx context.Context, root, rel string, direct bool) (Source, error) {
		read++
		return source(ctx, root, rel, direct)
	}
	id := f.ask("ja")
	for range 8 {
		if state, _, direct := f.again(id); state != "waiting" || direct {
			t.Fatal(state, direct)
		}
	}
	if read != 0 {
		t.Fatal("the drive was read", read)
	}
}

func TestPausedWhileWatching(t *testing.T) {
	f := setup(t, 10)
	id := f.ask("ja")
	f.step()
	var watching atomic.Bool
	f.Watching = watching.Load
	f.Calm = time.Hour
	t.Setenv("HEAR_FAKE_MODE", "slow")
	done := make(chan error)
	go func() { _, err := f.Step(context.Background()); done <- err }()
	for len(f.calls()) < 2 {
		time.Sleep(20 * time.Millisecond)
	}
	watching.Store(true)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("the part goes on")
	}
	var state, problem string
	var parts int
	var direct bool
	f.d.QueryRow(`SELECT state, problem, direct, (SELECT COUNT(*) FROM hear_parts) FROM hear_tasks WHERE id=?`, id).Scan(&state, &problem, &direct, &parts)
	if state != "waiting" || problem != "" || !direct || parts != 1 {
		t.Fatal(state, problem, direct, parts)
	}
	// Watching stops for a moment: it does not start again at once.
	watching.Store(false)
	if f.step() <= 0 || len(f.calls()) != 2 {
		t.Fatal("started again at once")
	}
}

// fail_once(x) is x, after failing the next time it is asked when failRead is set.
var failRead atomic.Bool

func init() {
	sqlite.MustRegisterScalarFunction("fail_once", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		if failRead.Swap(false) {
			return nil, errors.New("the disk failed")
		}
		return args[0], nil
	})
}

// A part that can't be read back must not end as a shorter subtitle.
func TestFinish_ReadFails(t *testing.T) {
	f := setup(t, 3)
	id := f.ask("ja")
	failRead.Store(true)
	for _, q := range []string{
		`DROP TABLE hear_parts`,
		`CREATE TABLE kept(task INTEGER, start_ms INTEGER, end_ms INTEGER, lines TEXT, PRIMARY KEY(task,start_ms)) WITHOUT ROWID`,
		`CREATE VIEW hear_parts AS SELECT task, start_ms, end_ms, CASE WHEN start_ms>0 THEN fail_once(lines) ELSE lines END AS lines FROM kept`,
		`CREATE TRIGGER hear_gone INSTEAD OF DELETE ON hear_parts BEGIN DELETE FROM kept WHERE task=old.task; END`,
		`INSERT INTO kept VALUES(1,0,4000,'[{"s":1,"e":2,"t":"first"}]'),(1,4000,-1,'[{"s":4001,"e":4002,"t":"second"}]')`,
	} {
		if _, err := f.d.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	err := f.Worker.finish(&task{id: id}, "kotoba")
	var state string
	var parts int
	f.d.QueryRow(`SELECT state, (SELECT COUNT(*) FROM kept) FROM hear_tasks`).Scan(&state, &parts)
	if name, _ := f.subtitle(); err == nil || name != "" || state != "waiting" || parts != 2 {
		t.Fatal(err, name, state, parts)
	}
}

type fakeColab struct {
	asked int
	away  bool
	heard int
}

func (c *fakeColab) Start() error {
	if c.away {
		return ErrUnreachable
	}
	if c.asked++; c.asked == 1 {
		return ErrStarting
	}
	return nil
}
func (c *fakeColab) Hear(context.Context, string) ([]Line, error) {
	c.heard++
	if c.heard == 2 { // Google takes the card away in the middle
		c.away = true
		return nil, ErrUnreachable
	}
	return []Line{{500, 1000, "晚安"}}, nil
}

func TestColab(t *testing.T) {
	f := setup(t, 6)
	c := &fakeColab{}
	f.Colab = c
	// The computer at home is named, but off.
	if err := f.SetSettings(Settings{"kotoba", 2, "", "http://127.0.0.1:1", true}); err != nil {
		t.Fatal(err)
	}
	if s, err := f.Settings(); err != nil || !s.Colab || !s.ForAsmr() {
		t.Fatal(s, err)
	}
	f.ask(Asmr)
	f.d.Exec(`UPDATE hear_tasks SET direct=1`)
	if state, problem := f.finish(); state != "waiting" || problem != colabStart || c.heard != 0 {
		t.Fatal(state, problem)
	}
	f.Wake() // it is there
	if state, problem := f.finish(); state != "waiting" || problem != colabOff || c.heard != 2 {
		t.Fatal(state, problem, c.heard)
	}
	c.away = false
	f.Wake()
	if state, problem := f.finish(); state != "done" || problem != "" {
		t.Fatal(state, problem)
	}
	// What was heard before is not sent again.
	if _, body := f.subtitle(); !strings.Contains(body, "晚安") || strings.Join(f.calls(), "") != "" || f.Speed(ColabKey) <= 0 {
		t.Fatal(body, f.calls())
	}
}
