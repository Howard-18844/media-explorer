package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/davidho/media-explorer/internal/helpers"
	"github.com/davidho/media-explorer/internal/pieces"
)

func TestHelperStreams(t *testing.T) {
	if j := os.Getenv("ME_HELPER_STREAMS"); j != "" {
		fmt.Print(j)
		os.Exit(0)
	}
}

func fakeStreams(j string) func(ctx context.Context, args ...string) *exec.Cmd {
	return func(ctx context.Context, args ...string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestHelperStreams$")
		cmd.Env = append(os.Environ(), "ME_HELPER_STREAMS="+j)
		return cmd
	}
}

const threeTracks = `{"streams":[
	{"codec_type":"video","codec_name":"h264"},
	{"codec_type":"audio","codec_name":"aac","channels":2,"tags":{"language":"jpn"},"disposition":{"default":1}},
	{"codec_type":"audio","codec_name":"ac3","channels":6,"tags":{"language":"eng","title":"Surround"}},
	{"codec_type":"audio","codec_name":"aac","channels":2,"tags":{"language":"eng"},"disposition":{"comment":1}},
	{"codec_type":"subtitle","codec_name":"subrip","tags":{"language":"eng"}}]}`

func TestAudioTracks(t *testing.T) {
	got := audioTracks([]byte(threeTracks))
	want := []audioTrack{
		{N: 0, Lang: "ja", Codec: "aac", Channels: 2, Default: true},
		{N: 1, Lang: "en", Title: "Surround", Codec: "ac3", Channels: 6},
		{N: 2, Lang: "en", Title: "Commentary", Codec: "aac", Channels: 2},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("%+v", got)
	}
	for lang, n := range map[string]int{"": 0, "ja": 0, "en": 1, "fr": 0} {
		if g := trackFor(got, lang); g != n {
			t.Errorf("trackFor %q = %d, want %d", lang, g, n)
		}
	}
	if g := trackFor([]audioTrack{{Lang: "ja"}, {Lang: "en", Title: "Commentary"}}, "en"); g != 1 {
		t.Errorf("only a commentary in that language: %d", g)
	}
	if subs := embeddedSubs(1, []byte(threeTracks)); len(subs) != 1 || subs[0].ID != "s0" {
		t.Errorf("subtitle numbers count subtitle streams only: %+v", subs)
	}
}

// A browser plays the track an MP4 marks as default, so that one is reported,
// and the first needs a remux.
func TestAudio_DefaultIsNotTheFirst(t *testing.T) {
	e := newEnv(t)
	m := e.diskFile("def.mp4", "video")
	s, c := remuxServer(e, fakeRemux("ok"))
	s.probeCmd = fakeStreams(`{"streams":[{"codec_type":"audio","codec_name":"aac","tags":{"language":"jpn"}},
		{"codec_type":"audio","codec_name":"aac","tags":{"language":"eng"},"disposition":{"default":1}}]}`)
	for _, x := range []struct {
		pref, q, mode string
		audio         int
	}{
		{"", "", "direct", 1}, {"", "?audio=0", "remux", 0}, {"", "?audio=1", "direct", 1},
		{"ja", "", "remux", 0}, {"en", "", "direct", 1}, {"fr", "", "direct", 1},
	} {
		if code := c.json("PUT", "/api/settings", `{"audioLang":"`+x.pref+`"}`, nil); code != 200 {
			t.Fatal(code)
		}
		var p playResponse
		c.json("GET", fmt.Sprintf("/api/play/%d%s", m, x.q), "", &p)
		if p.Mode != x.mode || p.Audio != x.audio {
			t.Errorf("%q %q: %s track %d", x.pref, x.q, p.Mode, p.Audio)
		}
	}
}

// VP8 can't be copied into MP4, so leaving direct play for the first track converts it.
func TestAudio_VP8FirstTrack(t *testing.T) {
	e := newEnv(t)
	e.deps.TranscodeLimit = 1
	m := e.diskFile("v.webm", "video")
	if _, err := e.db.Exec(`UPDATE files SET codecs='{"video":"vp8","audio":"opus"}' WHERE id=?`, m); err != nil {
		t.Fatal(err)
	}
	s, c := remuxServer(e, fakeRemux("ok"))
	s.probeCmd = fakeStreams(`{"streams":[{"codec_type":"audio","codec_name":"opus"},
		{"codec_type":"audio","codec_name":"opus","disposition":{"default":1}}]}`)
	var p playResponse
	c.json("GET", fmt.Sprintf("/api/play/%d?audio=0", m), "", &p)
	if p.Mode != "transcode" || p.VideoCopy == nil || *p.VideoCopy {
		t.Fatalf("%+v", p)
	}
}

// A track that can't be checked now is asked for again, not refused for good.
func TestAudio_Unreadable(t *testing.T) {
	e := newEnv(t)
	v := e.diskFile("u.mkv", "video")
	s, c := remuxServer(e, fakeRemux("ok"))
	s.probeCmd = fakeRemux("fail")
	for u, want := range map[string]int{
		fmt.Sprintf("/api/play/%d?audio=1", v): 503, fmt.Sprintf("/api/remux/%d?audio=1", v): 503,
		fmt.Sprintf("/api/transcode/%d?vcopy=1&audio=1", v): 503,
		fmt.Sprintf("/api/play/%d?audio=0", v):              200, fmt.Sprintf("/api/remux/%d?audio=0", v): 200,
		fmt.Sprintf("/api/play/%d", v): 200,
	} {
		if code, b := c.body("GET", u, ""); code != want {
			t.Errorf("%s: %d %s", u, code, b)
		}
	}
	// Every ffprobe slot taken: busy.
	s.probeSem = make(chan struct{})
	defer func(d time.Duration) { slotWait = d }(slotWait)
	slotWait = 10 * time.Millisecond
	if code, b := c.body("GET", fmt.Sprintf("/api/remux/%d?audio=1", v), ""); code != 429 {
		t.Errorf("busy: %d %s", code, b)
	}
}

// A helper copy holds the first track only: it must not stand in for another.
func TestAudio_HelperHoldsTheFirstOnly(t *testing.T) {
	e := newEnv(t)
	dir := t.TempDir()
	e.deps.Helpers = &helpers.Maker{Store: e.deps.Store, Roots: e.deps.Roots, Q: e.deps.Q, Dir: dir}
	m := e.diskFile("h.mp4", "video")
	if _, err := e.db.Exec(`UPDATE files SET codecs='{"video":"h264","audio":"aac"}' WHERE id=?`, m); err != nil {
		t.Fatal(err)
	}
	s, c := remuxServer(e, fakeRemux("ok"))
	s.probeCmd = fakeStreams(`{"streams":[{"codec_type":"audio","codec_name":"aac","tags":{"language":"jpn"}},
		{"codec_type":"audio","codec_name":"aac","disposition":{"default":1}}]}`)
	if err := os.WriteFile(filepath.Join(dir, "x.mp4"), []byte("copy"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec(`INSERT INTO helper_copies VALUES('media','h.mp4',1,1,'x.mp4',4,0,0)`); err != nil {
		t.Fatal(err)
	}
	var p playResponse
	c.json("GET", fmt.Sprintf("/api/play/%d", m), "", &p)
	if p.Audio != 1 || p.URL != fmt.Sprintf("/api/file/%d", m) {
		t.Fatalf("the default track is the second: %+v", p)
	}
	p = playResponse{} // the answer for the first track leaves "audio" out
	c.json("GET", fmt.Sprintf("/api/play/%d?audio=0", m), "", &p)
	if p.Audio != 0 || !strings.HasPrefix(p.URL, "/api/helpers/file/") {
		t.Fatalf("the first track may come from the copy: %+v", p)
	}
}

func TestAudio_Args(t *testing.T) {
	mapOf := func(a []string) string {
		var m []string
		for i, v := range a {
			if v == "-map" {
				m = append(m, a[i+1])
			}
		}
		return strings.Join(m, " ")
	}
	for _, c := range []struct {
		args []string
		want string
	}{
		{remuxArgs("x", 0, false, false), "0:v:0? 0:a:0?"},
		{remuxTrackArgs("x", 0, false, false, 2), "0:v:0? 0:a:2?"},
		{remuxTrackArgs("x", 0, true, false, 1), "0:a:1"},
		{transcodeArgs("x", 0, transcodeOpts{VCopy: true}), "0:v:0 0:a:0?"},
		{transcodeArgs("x", 0, transcodeOpts{VCopy: true, Audio: 1}), "0:v:0 0:a:1?"},
		{transcodeArgs("x", 0, transcodeOpts{Audio: 2}), "0:v:0 0:a:2?"},
		{transcodeArgs("x", 0, transcodeOpts{Pieces: true, ACopy: true, VCopy: true, Audio: 1}), "0:v:0? 0:a:1?"},
		{transcodeArgs("x", 0, transcodeOpts{AudioOnly: true, Audio: 1}), "0:a:1"},
	} {
		if got := mapOf(c.args); got != c.want {
			t.Errorf("maps %q, want %q", got, c.want)
		}
	}
}

func TestAudio_PlayAndStreams(t *testing.T) {
	e := newEnv(t)
	e.deps.TranscodeLimit = 1
	v := e.diskFile("two.mkv", "video")
	m := e.diskFile("two.mp4", "video")
	s, c := remuxServer(e, fakeRemux("ok"))
	s.probeCmd = fakeStreams(threeTracks)

	play := func(id int64, q string) playResponse {
		var out playResponse
		if code := c.json("GET", fmt.Sprintf("/api/play/%d%s", id, q), "", &out); code != 200 {
			t.Fatalf("play %s: %d", q, code)
		}
		return out
	}
	base := fmt.Sprintf("/api/remux/%d", v)
	if p := play(v, ""); p.URL != base || p.Audio != 0 || len(p.AudioTracks) != 3 {
		t.Fatalf("%+v", p)
	}
	// AC3 does not go into MP4: the sound is converted, the picture copied.
	if p := play(v, "?audio=1"); p.URL != fmt.Sprintf("/api/transcode/%d?vcopy=1&audio=1", v) || p.Audio != 1 {
		t.Fatalf("%+v", p)
	}
	if p := play(v, "?audio=2"); p.URL != base+"?audio=2" || p.Mode != "remux" {
		t.Fatalf("%+v", p)
	}
	if p := play(m, ""); p.Mode != "direct" {
		t.Fatalf("%+v", p)
	}
	if p := play(m, "?audio=2"); p.Mode != "remux" || p.URL != fmt.Sprintf("/api/remux/%d?audio=2", m) {
		t.Fatalf("%+v", p)
	}
	// The remembered language.
	var st UserSettings
	if code := c.json("PUT", "/api/settings", `{"audioLang":"eng"}`, &st); code != 200 || st.AudioLang != "en" {
		t.Fatalf("%d %+v", code, st)
	}
	if p := play(v, ""); p.Audio != 1 {
		t.Fatalf("%+v", p)
	}
	if p := play(v, "?audio=0"); p.Audio != 0 || p.URL != base {
		t.Fatalf("a named track wins: %+v", p)
	}
	if code := c.json("PUT", "/api/settings", `{"audioLang":"../x"}`, nil); code != 400 {
		t.Fatal(code)
	}

	for _, u := range []string{
		fmt.Sprintf("/api/play/%d?audio=3", v), fmt.Sprintf("/api/play/%d?audio=x", v),
		base + "?audio=3", base + "?audio=-1", base + "?audio=",
		fmt.Sprintf("/api/transcode/%d?vcopy=1&audio=9", v),
	} {
		if code, b := c.body("GET", u, ""); code != 400 {
			t.Errorf("%s: %d %s", u, code, b)
		}
	}
	for u, want := range map[string]string{
		base: "0:a:0?", base + "?audio=2": "0:a:2?", fmt.Sprintf("/api/transcode/%d?vcopy=1&audio=1", v): "0:a:1?",
	} {
		resp := c.do("GET", u, "")
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || !strings.Contains(string(b), want) {
			t.Errorf("%s: %d %s", u, resp.StatusCode, b)
		}
	}
}

func TestAudio_Pieces(t *testing.T) {
	e := newEnv(t)
	v := e.diskFile("two.mkv", "video")
	e.deps.Pieces = &pieces.Streamer{}
	s := newServer(e.deps)
	s.probeCmd = fakeStreams(threeTracks)

	spec := func(q string) (pieces.Spec, int) {
		r := httptest.NewRequest("GET", "/api/pieces/1?mode=remux"+q, nil)
		r.SetPathValue("id", fmt.Sprint(v))
		w := httptest.NewRecorder()
		sp, _, _, ok := s.pieceSpec(w, r)
		if !ok {
			return sp, w.Code
		}
		return sp, http.StatusOK
	}
	first, _ := spec("")
	zero, _ := spec("&audio=0")
	one, code := spec("&audio=1")
	if code != 200 || first.Key != zero.Key || first.Key == one.Key || !strings.HasSuffix(one.Key, "|a1") {
		t.Fatalf("%d keys %q %q %q", code, first.Key, zero.Key, one.Key)
	}
	if a := one.Args(0)[0]; !slices.Contains(a, "0:a:1?") {
		t.Fatal(a)
	}
	for _, q := range []string{"&audio=3", "&audio=a"} {
		if _, code := spec(q); code != 400 {
			t.Errorf("%s: %d", q, code)
		}
	}
	row, err := s.Store.Get(v)
	if err != nil {
		t.Fatal(err)
	}
	row.DurationMs = 8000
	one.Copy = false // cut by time, as no jump points are known here
	list, ok := hlsPlaylist(one, row, map[string][]string{"mode": {"remux"}, "audio": {"1"}}, "k1")
	if !ok || (!strings.Contains(list, "head.mp4?audio=1") || !strings.Contains(list, "piece.m4s?at=0&audio=1")) {
		t.Fatal(list)
	}
	j, _ := json.Marshal(audioTracks([]byte(threeTracks))[0])
	if string(j) != `{"n":0,"lang":"ja","codec":"aac","channels":2,"default":true}` {
		t.Fatal(string(j))
	}
}
