package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/davidho/media-explorer/internal/media"
)

func (c *client) putJSON(p string, v any) int {
	c.t.Helper()
	b, _ := json.Marshal(v)
	code, _ := c.body("PUT", p, string(b))
	return code
}

func (c *client) progress(p string, pos, dur int64) int {
	c.t.Helper()
	return c.putJSON("/api/progress", map[string]any{"path": p, "positionMs": pos, "durationMs": dur})
}

func entryNamed(t *testing.T, es []Entry, name string) Entry {
	t.Helper()
	for _, e := range es {
		if e.Name == name {
			return e
		}
	}
	t.Fatalf("no entry %q in %v", name, names(es))
	return Entry{}
}

func TestProgressCleared(t *testing.T) {
	cases := []struct {
		pos, dur int64
		want     bool
	}{
		{0, 600_000, true},
		{9_999, 600_000, true},    // not started
		{10_000, 600_000, false},  // started
		{560_000, 600_000, false}, // 40 s left of 10 min: kept
		{570_000, 600_000, true},  // 30 s left: finished
		{6_000_000, 7_200_000, false},
		{6_840_000, 7_200_000, true}, // last 5 % of 2 h (6 min)
		{100_000, 0, false},          // unknown duration: kept
	}
	for _, c := range cases {
		if got := progressCleared(c.pos, c.dur); got != c.want {
			t.Errorf("progressCleared(%d, %d) = %v, want %v", c.pos, c.dur, got, c.want)
		}
	}
}

func TestProgress_SaveShowClear(t *testing.T) {
	e := newEnv(t)
	e.add("Show", "dir", 0, 1, false, "")
	v := e.add("Show/ep1.mp4", "video", 10, 1, false, "")
	e.setMeta(v, 1920, 1080, 600_000)
	e.add("Show/notes.txt", "other", 1, 1, false, "")
	c := e.login()

	if code := c.progress("media/Show/ep1.mp4", 61_234, 600_000); code != 204 {
		t.Fatalf("save: %d", code)
	}
	out, _ := c.ls("path=media/Show")
	got := entryNamed(t, out.Entries, "ep1.mp4").Progress
	if got == nil || *got != (Progress{PositionMs: 61_234, DurationMs: 600_000}) {
		t.Fatalf("progress %+v", got)
	}
	// Another user sees none of it.
	other := e.user("bob")
	out, _ = other.ls("path=media/Show")
	if p := entryNamed(t, out.Entries, "ep1.mp4").Progress; p != nil {
		t.Fatalf("other user sees %+v", p)
	}
	// Near the end counts as finished; the row goes.
	if code := c.progress("media/Show/ep1.mp4", 590_000, 600_000); code != 204 {
		t.Fatalf("finish: %d", code)
	}
	out, _ = c.ls("path=media/Show")
	if p := entryNamed(t, out.Entries, "ep1.mp4").Progress; p != nil {
		t.Fatalf("finished still has %+v", p)
	}
	// Duration falls back to the probed one.
	c.progress("media/Show/ep1.mp4", 100_000, 0)
	out, _ = c.ls("path=media/Show")
	if p := entryNamed(t, out.Entries, "ep1.mp4").Progress; p == nil || p.DurationMs != 600_000 {
		t.Fatalf("fallback duration: %+v", p)
	}

	for _, tc := range []struct {
		body any
		want int
	}{
		{map[string]any{"path": "media/Show/notes.txt", "positionMs": 20000}, 400},
		{map[string]any{"path": "media/Show", "positionMs": 20000}, 400},
		{map[string]any{"path": "media/nope.mp4", "positionMs": 20000}, 404},
		{map[string]any{"path": "media/Show/ep1.mp4", "positionMs": -1}, 400},
		{map[string]any{"path": "media/Show/ep1.mp4", "positionMs": 20000, "extra": 1}, 400},
		{map[string]any{"path": "media", "positionMs": 20000}, 400},
	} {
		if code := c.putJSON("/api/progress", tc.body); code != tc.want {
			t.Errorf("%v: %d, want %d", tc.body, code, tc.want)
		}
	}
	noCSRF := *c
	noCSRF.csrf = ""
	if code := noCSRF.progress("media/Show/ep1.mp4", 20_000, 0); code != 403 {
		t.Fatalf("without CSRF: %d", code)
	}
}

func TestContinue_NewestFirstWithFolder(t *testing.T) {
	e := newEnv(t)
	e.add("Movies", "dir", 0, 1, false, "")
	e.add("Movies/Alien (1979)", "dir", 0, 1, false, "")
	a := e.add("Movies/Alien (1979)/Alien.mkv", "video", 10, 1, false, "")
	b := e.add("top.mp4", "video", 10, 1, false, "")
	gone := e.add("gone.mp4", "video", 10, 1, false, "")
	for _, id := range []int64{a, b, gone} {
		e.setMeta(id, 1920, 1080, 6_000_000)
	}
	c := e.login()
	c.progress("media/Movies/Alien (1979)/Alien.mkv", 754_000, 6_000_000)
	c.progress("media/top.mp4", 30_000, 6_000_000)
	c.progress("media/gone.mp4", 30_000, 6_000_000)
	e.db.Exec(`DELETE FROM files WHERE id=?`, gone)
	// Watching Alien again makes it the newest.
	e.db.Exec(`UPDATE watch_progress SET updated_at = updated_at + 100000 WHERE rel='Movies/Alien (1979)/Alien.mkv'`)

	var out []continueItem
	if code := c.decode("GET", "/api/continue", "", &out); code != 200 {
		t.Fatalf("continue: %d", code)
	}
	if len(out) != 2 {
		t.Fatalf("got %d items: %+v", len(out), out)
	}
	if out[0].Entry.Name != "Alien.mkv" || out[0].PositionMs != 754_000 || out[0].DurationMs != 6_000_000 ||
		out[0].Folder != "media/Movies/Alien (1979)" || out[0].FolderName != "Alien (1979)" || out[0].UpdatedAt == 0 {
		t.Fatalf("first %+v", out[0])
	}
	if out[0].Entry.Progress == nil || out[0].Entry.Path != "media/Movies/Alien (1979)/Alien.mkv" {
		t.Fatalf("entry %+v", out[0].Entry)
	}
	if out[1].Entry.Name != "top.mp4" || out[1].Folder != "media" || out[1].FolderName != "media" {
		t.Fatalf("second %+v", out[1])
	}
	if code := c.decode("GET", "/api/continue?limit=1", "", &out); code != 200 || len(out) != 1 {
		t.Fatalf("limit: %d %d", code, len(out))
	}
	if code := c.decode("GET", "/api/continue?limit=0", "", nil); code != 400 {
		t.Fatalf("bad limit: %d", code)
	}
	// Empty for a new user, as a JSON array.
	if code, body := e.user("bob").body("GET", "/api/continue", ""); code != 200 || strings.TrimSpace(body) != "[]" {
		t.Fatalf("empty: %d %q", code, body)
	}
}

type tagCount struct {
	Name  string
	Count int
}

func TestTags_ReplaceListAndCleanup(t *testing.T) {
	e := newEnv(t)
	e.add("A", "dir", 0, 1, false, "")
	e.add("B", "dir", 0, 1, false, "")
	e.add("c.mp4", "video", 1, 1, false, "")
	c := e.login()

	var res struct {
		Path string
		Tags []string
	}
	put := func(p string, tags ...string) int {
		t.Helper()
		return c.decode("PUT", "/api/tags", mustJSON(map[string]any{"path": p, "tags": tags}), &res)
	}
	if code := put("media/A", " Action ", "drama", "ACTION", "", "Sci  Fi"); code != 200 {
		t.Fatalf("put: %d", code)
	}
	if !reflect.DeepEqual(res.Tags, []string{"Action", "drama", "Sci Fi"}) || res.Path != "media/A" {
		t.Fatalf("stored %+v", res)
	}
	// An existing tag keeps its first spelling.
	put("media/B", "action")
	if !reflect.DeepEqual(res.Tags, []string{"Action"}) {
		t.Fatalf("B %+v", res.Tags)
	}
	var list []tagCount
	c.decode("GET", "/api/tags", "", &list)
	if !reflect.DeepEqual(list, []tagCount{{"Action", 2}, {"drama", 1}, {"Sci Fi", 1}}) {
		t.Fatalf("list %+v", list)
	}
	out, _ := c.ls("path=media")
	if got := entryNamed(t, out.Entries, "A").Tags; !reflect.DeepEqual(got, []string{"Action", "drama", "Sci Fi"}) {
		t.Fatalf("ls tags %v", got)
	}
	if got := entryNamed(t, out.Entries, "c.mp4").Tags; got != nil {
		t.Fatalf("untagged %v", got)
	}
	// Clearing A removes the tags nobody else uses.
	put("media/A")
	c.decode("GET", "/api/tags", "", &list)
	if !reflect.DeepEqual(list, []tagCount{{"Action", 1}}) {
		t.Fatalf("after clear %+v", list)
	}

	long := strings.Repeat("x", 65)
	many := make([]string, 51)
	for i := range many {
		many[i] = fmt.Sprint("t", i)
	}
	for _, tc := range []struct {
		body string
		want int
	}{
		{mustJSON(map[string]any{"path": "media/A", "tags": []string{long}}), 400},
		{mustJSON(map[string]any{"path": "media/A", "tags": many}), 400},
		{mustJSON(map[string]any{"path": "media", "tags": []string{"x"}}), 400},
		{mustJSON(map[string]any{"path": "media/none", "tags": []string{"x"}}), 404},
		{`{"path":"media/A","tags":["x"],"bad":1}`, 400},
	} {
		if code, _ := c.body("PUT", "/api/tags", tc.body); code != tc.want {
			t.Errorf("%s: %d, want %d", tc.body, code, tc.want)
		}
	}
	// Tags are the same for everyone, so only an admin changes them.
	if code, _ := e.user("bob").body("PUT", "/api/tags", mustJSON(map[string]any{"path": "media/c.mp4", "tags": []string{"x"}})); code != 403 {
		t.Fatalf("non-admin: %d", code)
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestLs_SortByCountAndTags(t *testing.T) {
	e := newEnv(t)
	for _, d := range []string{"a", "b", "c", "d"} {
		e.add(d, "dir", 0, 1, false, "")
	}
	for i := 0; i < 3; i++ {
		e.add(fmt.Sprintf("b/%d.jpg", i), "image", 1, 1, false, "")
	}
	e.add("c/1.jpg", "image", 1, 1, false, "")
	e.add("c/.hidden", "other", 1, 1, false, "") // hidden files don't count
	c := e.login()
	c.putJSON("/api/tags", map[string]any{"path": "media/c", "tags": []string{"zebra"}})
	c.putJSON("/api/tags", map[string]any{"path": "media/d", "tags": []string{"Apple", "zoo"}})

	out, _ := c.ls("path=media&sort=count&order=desc")
	if got := names(out.Entries); !reflect.DeepEqual(got, []string{"b", "c", "a", "d"}) {
		t.Fatalf("count desc %v", got)
	}
	if n := entryNamed(t, out.Entries, "c").Count; n == nil || *n != 1 {
		t.Fatalf("count c %v", n)
	}
	if n := entryNamed(t, out.Entries, "a").Count; n == nil || *n != 0 {
		t.Fatalf("empty folder count %v", n)
	}
	out, _ = c.ls("path=media&sort=tags")
	if got := names(out.Entries); !reflect.DeepEqual(got, []string{"d", "c", "a", "b"}) {
		t.Fatalf("tags asc %v", got)
	}
	out, _ = c.ls("path=media&sort=tags&order=desc")
	if got := names(out.Entries); !reflect.DeepEqual(got, []string{"c", "d", "a", "b"}) {
		t.Fatalf("tags desc (untagged still last) %v", got)
	}
}

type searchResp struct {
	Entries   []Entry
	Truncated bool
}

func TestSearch(t *testing.T) {
	e := newDrivesEnv(t, fakeVols{off: map[string]bool{"drives/USB2": true}})
	e.add("電影", "dir", 0, 1, false, "")
	e.add("電影/千與千尋 (2001)", "dir", 0, 1, false, "")
	e.add("電影/千與千尋 (2001)/movie.mkv", "video", 1, 1, false, "")
	e.add("Spirited Away.mp4", "video", 1, 1, false, "")
	e.add("spirit.jpg", "image", 1, 1, false, "")
	e.add("50%_off.txt", "other", 1, 1, false, "")
	e.addIn("drives", "USB1", "dir", 0, 1, false, "")
	e.addIn("drives", "USB1/Spirit Of The Sea.mp4", "video", 1, 1, false, "")
	e.addIn("drives", "USB2", "dir", 0, 1, false, "")
	e.addIn("drives", "USB2/Spirit offline.mp4", "video", 1, 1, false, "")
	c := e.login()
	c.putJSON("/api/tags", map[string]any{"path": "media/spirit.jpg", "tags": []string{"Fav"}})

	search := func(q string) (searchResp, int) {
		t.Helper()
		var out searchResp
		code := c.decode("GET", "/api/search?"+q, "", &out)
		return out, code
	}
	cases := []struct {
		q    string
		want []string
	}{
		{"q=" + url.QueryEscape("與千尋"), []string{"千與千尋 (2001)"}},                           // trigram, Chinese
		{"q=" + url.QueryEscape("千尋"), []string{"千與千尋 (2001)"}},                            // 2 chars: LIKE
		{"q=spirit", []string{"Spirit Of The Sea.mp4", "spirit.jpg", "Spirited Away.mp4"}}, // offline USB2 excluded
		{"q=spirit+away", []string{"Spirited Away.mp4"}},
		{"q=spirit&kind=image", []string{"spirit.jpg"}},
		{"tag=fav", []string{"spirit.jpg"}},
		{"kind=dir&in=media/" + url.QueryEscape("電影"), []string{"千與千尋 (2001)"}},
		{"q=spirit&in=drives", []string{"Spirit Of The Sea.mp4"}},
		{"q=" + url.QueryEscape("%"), []string{"50%_off.txt"}}, // LIKE wildcards are literal
		{"q=" + url.QueryEscape(`"spi`), nil},                  // quotes can't break the FTS query
	}
	for _, tc := range cases {
		out, code := search(tc.q)
		if code != 200 {
			t.Errorf("%s: %d", tc.q, code)
			continue
		}
		got := names(out.Entries)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.q, got, tc.want)
		}
	}
	out, _ := search("q=spirit")
	if loc := entryNamed(t, out.Entries, "Spirit Of The Sea.mp4").Location; loc != "drives/USB1" {
		t.Fatalf("location %q", loc)
	}
	if loc := entryNamed(t, out.Entries, "spirit.jpg").Location; loc != "media" {
		t.Fatalf("location %q", loc)
	}
	out, _ = search("q=spirit&limit=1")
	if len(out.Entries) != 1 || !out.Truncated {
		t.Fatalf("limit: %d %v", len(out.Entries), out.Truncated)
	}
	for _, q := range []string{"", "q=+", "kind=bogus", "q=x&limit=0", "q=x&in=media/nope"} {
		if _, code := search(q); code != 400 && code != 404 {
			t.Errorf("%q: %d", q, code)
		}
	}
}

func TestPlayMode(t *testing.T) {
	cases := []struct {
		kind      media.Kind
		ext, v, a string
		hevc      bool
		mode      string
		vcopy     bool
	}{
		{media.KindVideo, "mp4", "h264", "aac", false, "direct", false},
		{media.KindVideo, "MP4", "", "", false, "direct", false}, // not probed yet
		{media.KindVideo, "webm", "vp9", "opus", false, "direct", false},
		{media.KindVideo, "webm", "vp9", "ac3", false, "transcode", true},
		{media.KindVideo, "mkv", "h264", "aac", false, "remux", false},
		{media.KindVideo, "ts", "h264", "mp3", false, "remux", false},
		{media.KindVideo, "mkv", "hevc", "aac", true, "remux", false},
		{media.KindVideo, "mp4", "hevc", "aac", false, "transcode", false},
		{media.KindVideo, "mkv", "h264", "dts", false, "transcode", true},
		{media.KindVideo, "mp4", "h264", "ac3", false, "transcode", true},
		{media.KindVideo, "mkv", "h264", "truehd", false, "transcode", true},
		{media.KindVideo, "mkv", "mpeg2video", "mp2", false, "transcode", false},
		{media.KindVideo, "avi", "mpeg4", "mp3", false, "transcode", false},
		{media.KindVideo, "wmv", "", "", false, "transcode", false},
		{media.KindAudio, "mp3", "", "mp3", false, "direct", false},
		{media.KindAudio, "wav", "", "pcm_s16le", false, "direct", false},
		{media.KindAudio, "flac", "", "flac", false, "direct", false},
		{media.KindAudio, "mka", "", "aac", false, "remux", false},
		{media.KindAudio, "wma", "", "wmav2", false, "transcode", true},
		{media.KindAudio, "mka", "", "dts", false, "transcode", true},
	}
	for _, c := range cases {
		mode, vcopy := playMode(c.kind, c.ext, c.v, c.a, c.hevc)
		if mode != c.mode || vcopy != c.vcopy {
			t.Errorf("%s %s/%s/%s hevc=%v: %s vcopy=%v, want %s vcopy=%v", c.kind, c.ext, c.v, c.a, c.hevc, mode, vcopy, c.mode, c.vcopy)
		}
	}
}

func TestQualities(t *testing.T) {
	for _, c := range []struct {
		h    int
		want []string
	}{
		{2160, []string{"original", "1080", "720"}},
		{1080, []string{"original", "720"}},
		{720, []string{"original"}},
		{480, []string{"original"}},
		{0, []string{"original", "1080", "720"}}, // not probed yet
	} {
		if got := qualities(c.h); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%d: %v, want %v", c.h, got, c.want)
		}
	}
}

func TestPlay_Endpoint(t *testing.T) {
	e := newDrivesEnv(t, fakeVols{off: map[string]bool{"drives/USB1": true}})
	mp4 := e.add("a.mp4", "video", 1, 1, false, "")
	mkv := e.add("b.mkv", "video", 1, 1, false, "")
	dts := e.add("c.mkv", "video", 1, 1, false, "")
	mpeg2 := e.add("e.mkv", "video", 1, 1, false, "")
	song := e.add("f.mp3", "audio", 1, 1, false, "")
	img := e.add("d.jpg", "image", 1, 1, false, "")
	e.addIn("drives", "USB1", "dir", 0, 1, false, "")
	off := e.addIn("drives", "USB1/x.mp4", "video", 1, 1, false, "")
	e.setMeta(mkv, 1920, 1080, 123_000)
	e.setMeta(mp4, 3840, 2160, 60_000)
	e.db.Exec(`UPDATE files SET codecs=? WHERE id=?`, `{"video":"h264","audio":"aac"}`, mkv)
	e.db.Exec(`UPDATE files SET codecs=? WHERE id=?`, `{"video":"h264","audio":"dts"}`, dts)
	e.db.Exec(`UPDATE files SET codecs=? WHERE id=?`, `{"video":"mpeg2video","audio":"mp2"}`, mpeg2)
	e.db.Exec(`UPDATE files SET codecs=? WHERE id=?`, `{"audio":"mp3"}`, song)
	e.deps.TranscodeLimit = 1
	_, c := remuxServer(e, nil)

	var out playResponse
	get := func(id int64, q string) int {
		t.Helper()
		out = playResponse{}
		return c.decode("GET", fmt.Sprintf("/api/play/%d%s", id, q), "", &out)
	}
	vc := func() string {
		if out.VideoCopy == nil {
			return "nil"
		}
		return fmt.Sprint(*out.VideoCopy)
	}
	if code := get(mp4, ""); code != 200 || out.Mode != "direct" || out.URL != fmt.Sprintf("/api/file/%d", mp4) ||
		!reflect.DeepEqual(out.Qualities, []string{"original", "1080", "720"}) || out.VideoCopy != nil {
		t.Fatalf("mp4 %d %+v", code, out)
	}
	if code := get(mkv, "?hevc=1"); code != 200 || out.Mode != "remux" || out.URL != fmt.Sprintf("/api/remux/%d", mkv) || out.DurationMs != 123_000 ||
		!reflect.DeepEqual(out.Qualities, []string{"original", "720"}) {
		t.Fatalf("mkv %d %+v", code, out)
	}
	if code := get(dts, ""); code != 200 || out.Mode != "transcode" || out.URL != fmt.Sprintf("/api/transcode/%d?vcopy=1", dts) || vc() != "true" {
		t.Fatalf("dts %d %+v", code, out)
	}
	if code := get(mpeg2, ""); code != 200 || out.Mode != "transcode" || out.URL != fmt.Sprintf("/api/transcode/%d?vcopy=0", mpeg2) || vc() != "false" {
		t.Fatalf("mpeg2 %d %+v", code, out)
	}
	// A lower quality converts even a direct-play file; a quality not offered is ignored.
	if code := get(mp4, "?q=720"); code != 200 || out.Mode != "transcode" || out.URL != fmt.Sprintf("/api/transcode/%d?vcopy=0&q=720", mp4) {
		t.Fatalf("mp4 720 %d %+v", code, out)
	}
	if code := get(mkv, "?hevc=1&q=1080"); code != 200 || out.Mode != "remux" {
		t.Fatalf("mkv q=1080 (not offered for 1080p) %d %+v", code, out)
	}
	if code := get(dts, "?q=720"); code != 200 || out.URL != fmt.Sprintf("/api/transcode/%d?vcopy=0&q=720", dts) {
		t.Fatalf("dts q=720 (1080p unknown height: offered) %d %+v", code, out)
	}
	// force=1: the browser failed on direct/remux, so convert.
	if code := get(mkv, "?force=1"); code != 200 || out.Mode != "transcode" || vc() != "false" {
		t.Fatalf("mkv force %d %+v", code, out)
	}
	// The picture was the problem, so it is not copied next to the converted sound either.
	if code := get(dts, "?hevc=1&force=1"); code != 200 || out.Mode != "transcode" || vc() != "false" || out.Video != "h264" {
		t.Fatalf("dts force %d %+v", code, out)
	}
	e.db.Exec(`UPDATE files SET codecs=? WHERE id=?`, `{"audio":"aac"}`, mkv)
	if code := get(mkv, "?force=1&q=720"); code != 200 || out.Mode != "remux" || out.Video != "" {
		t.Fatalf("video file with only sound %d %+v", code, out)
	}
	if code := get(song, "?force=1"); code != 200 || out.Mode != "transcode" || vc() != "true" || out.Qualities != nil {
		t.Fatalf("song force %d %+v", code, out)
	}
	if code := get(img, ""); code != 400 {
		t.Fatalf("image %d", code)
	}
	if code := get(off, ""); code != 409 {
		t.Fatalf("offline %d", code)
	}
	if code := get(99999, ""); code != 404 {
		t.Fatalf("missing %d", code)
	}
}

func TestPlay_TranscodeTurnedOff(t *testing.T) {
	e := newEnv(t) // TranscodeLimit 0
	mpeg2 := e.add("e.mkv", "video", 1, 1, false, "")
	dts := e.add("c.mkv", "video", 1, 1, false, "")
	e.db.Exec(`UPDATE files SET codecs=? WHERE id=?`, `{"video":"mpeg2video","audio":"mp2"}`, mpeg2)
	e.db.Exec(`UPDATE files SET codecs=? WHERE id=?`, `{"video":"h264","audio":"dts"}`, dts)
	c := e.login()
	var out playResponse
	if code := c.decode("GET", fmt.Sprintf("/api/play/%d", mpeg2), "", &out); code != 200 || out.Mode != "unsupported" || !strings.Contains(out.Reason, "ME_TRANSCODE_LIMIT") {
		t.Fatalf("mpeg2 %d %+v", code, out)
	}
	out = playResponse{}
	if code := c.decode("GET", fmt.Sprintf("/api/play/%d", dts), "", &out); code != 200 || out.Mode != "transcode" {
		t.Fatalf("audio-only conversion still works: %d %+v", code, out)
	}
	// No quality menu, a requested height is ignored, and a failed browser stays on direct play.
	mp4 := e.add("a.mp4", "video", 1, 1, false, "")
	e.setMeta(mp4, 3840, 2160, 60_000)
	for _, q := range []string{"?q=720", "?force=1"} {
		out = playResponse{}
		if code := c.decode("GET", fmt.Sprintf("/api/play/%d%s", mp4, q), "", &out); code != 200 || out.Mode != "direct" || out.Qualities != nil {
			t.Fatalf("mp4%s with transcoding off: %d %+v", q, code, out)
		}
	}
	if code, _ := c.body("GET", fmt.Sprintf("/api/transcode/%d", mpeg2), ""); code != 409 {
		t.Fatalf("transcode endpoint when off: %d", code)
	}
}

type folderResp struct {
	Entry         Entry
	Title         string
	Backdrop      string
	BackdropVideo string
	CoverVideo    string
	Poster        string
	Tracks        []Entry
	Folders       []Entry
}

func TestFolder_ItemWithBackdrop(t *testing.T) {
	e := newEnv(t)
	d := e.add("Album", "dir", 0, 1, false, "")
	folderImg := e.add("Album/folder.jpg", "image", 1, 1, false, "")
	e.add("Album/fanart.png", "image", 1, 1, false, "")
	bd := e.add("Album/Backdrop.jpg", "image", 1, 1, false, "")
	t10 := e.add("Album/10 Ten.mp3", "audio", 1, 1, false, "")
	t2 := e.add("Album/2 Two.mp3", "audio", 1, 1, false, "")
	e.add("Album/bonus.mp3", "audio", 1, 1, false, "") // not a main file of the item
	e.item(d, folderImg, 0, 0, t2, t10)
	c := e.login()
	c.progress("media/Album/2 Two.mp3", 20_000, 200_000)

	var out folderResp
	if code := c.decode("GET", "/api/folder?path=media/Album", "", &out); code != 200 {
		t.Fatalf("folder %d", code)
	}
	if out.Title != "Album" || out.Entry.Path != "media/Album" || out.Entry.Item == nil {
		t.Fatalf("entry %+v", out)
	}
	if out.Backdrop != fmt.Sprintf("/api/file/%d", bd) {
		t.Fatalf("backdrop %q (want Backdrop.jpg before fanart.png)", out.Backdrop)
	}
	if out.Poster == "" || out.Poster != out.Entry.Item.Tile {
		t.Fatalf("poster %q", out.Poster)
	}
	if got := names(out.Tracks); !reflect.DeepEqual(got, []string{"2 Two.mp3", "10 Ten.mp3"}) {
		t.Fatalf("tracks %v", got)
	}
	if out.Tracks[0].Progress == nil {
		t.Fatal("track progress missing")
	}
}

func TestFolder_CoverVideoBackdrop(t *testing.T) {
	e := newEnv(t)
	d := e.add("Film", "dir", 0, 1, false, "")
	fi := e.add("Film/folder.jpg", "image", 1, 1, false, "")
	cv := e.add("Film/cover.mp4", "video", 1, 1, false, "")
	m := e.add("Film/movie.mkv", "video", 1, 1, false, "")
	e.item(d, fi, cv, 0, m)
	c := e.login()
	var out folderResp
	if code := c.decode("GET", "/api/folder?path=media/Film", "", &out); code != 200 {
		t.Fatalf("folder %d", code)
	}
	if out.Backdrop != "" || out.BackdropVideo != fmt.Sprintf("/api/file/%d", cv) {
		t.Fatalf("no backdrop image: want cover.mp4 as backdropVideo, got %q / %q", out.Backdrop, out.BackdropVideo)
	}
	// A backdrop image wins over cover.mp4.
	e.add("Film/fanart.jpg", "image", 1, 1, false, "")
	out = folderResp{}
	c.decode("GET", "/api/folder?path=media/Film", "", &out)
	if out.Backdrop == "" || out.BackdropVideo != "" {
		t.Fatalf("with fanart: got %q / %q", out.Backdrop, out.BackdropVideo)
	}
}

func TestFolder_PlainAndErrors(t *testing.T) {
	e := newEnv(t)
	e.add("Clips", "dir", 0, 1, false, "")
	e.add("Clips/b.mp4", "video", 1, 1, false, "")
	e.add("Clips/a.mkv", "video", 1, 1, false, "")
	e.add("Clips/pic.jpg", "image", 1, 1, false, "")
	e.add("Clips/sub", "dir", 0, 1, false, "")
	c := e.login()
	var out folderResp
	if code := c.decode("GET", "/api/folder?path=media/Clips", "", &out); code != 200 {
		t.Fatalf("plain %d", code)
	}
	if got := names(out.Tracks); !reflect.DeepEqual(got, []string{"a.mkv", "b.mp4"}) || out.Backdrop != "" || out.Poster != out.Tracks[0].Thumb {
		t.Fatalf("plain %+v", out)
	}
	_, body := c.body("GET", "/api/folder?path=media/Clips", "")
	if got := names(out.Folders); !reflect.DeepEqual(got, []string{"sub"}) {
		t.Fatalf("folders %v", got)
	}
	if strings.Contains(body, `"backdrop"`) {
		t.Fatalf("absent fields should be omitted: %s", body)
	}
	for p, want := range map[string]int{"media/Clips/a.mkv": 400, "media": 400, "media/none": 404, "": 400} {
		if code := c.decode("GET", "/api/folder?path="+url.QueryEscape(p), "", nil); code != want {
			t.Errorf("%q: %d, want %d", p, code, want)
		}
	}
}

func TestFolder_Offline409(t *testing.T) {
	e := newDrivesEnv(t, fakeVols{off: map[string]bool{"drives/USB1": true}})
	e.addIn("drives", "USB1", "dir", 0, 1, false, "")
	e.addIn("drives", "USB1/Movie", "dir", 0, 1, false, "")
	c := e.login()
	if code := c.decode("GET", "/api/folder?path=drives/USB1/Movie", "", nil); code != 409 {
		t.Fatalf("offline %d", code)
	}
}

// ---- remux ----

// TestHelperRemux stands in for ffmpeg when run as a child process.
func TestHelperRemux(t *testing.T) {
	if os.Getenv("ME_HELPER_REMUX") != "1" {
		return
	}
	if m := os.Getenv("ME_HELPER_MODE"); m == "fail" || (m == "failvaapi" && slices.Contains(os.Args, "h264_vaapi")) {
		fmt.Fprint(os.Stderr, "Invalid data found when processing input")
		os.Exit(1)
	}
	args := os.Args
	for i, a := range args {
		if a == "--" {
			args = args[i+1:]
			break
		}
	}
	fmt.Fprint(os.Stdout, "FAKE-MP4 "+strings.Join(args, " "))
	os.Exit(0)
}

func fakeRemux(mode string) func(ctx context.Context, args ...string) *exec.Cmd {
	return func(ctx context.Context, args ...string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, os.Args[0], append([]string{"-test.run=^TestHelperRemux$", "--"}, args...)...)
		cmd.Env = append(os.Environ(), "ME_HELPER_REMUX=1", "ME_HELPER_MODE="+mode)
		return cmd
	}
}

// remuxServer runs a second server on e's database with its own remux
// command, and returns a client signed in to it.
func remuxServer(e *env, cmd func(ctx context.Context, args ...string) *exec.Cmd) (*server, *client) {
	e.t.Helper()
	e.login() // creates the admin
	s := newServer(e.deps)
	if cmd != nil {
		s.remuxCmd = cmd
	}
	srv := httptest.NewServer(s.handler())
	e.t.Cleanup(srv.Close)
	jar, _ := cookiejar.New(nil)
	c := &client{t: e.t, base: srv.URL, hc: &http.Client{Jar: jar}}
	var out struct{ CSRF string }
	if code := c.json("POST", "/api/login", `{"username":"admin","password":"password123"}`, &out); code != 200 {
		e.t.Fatalf("login %d", code)
	}
	c.csrf = out.CSRF
	return s, c
}

func (e *env) diskFile(rel, kind string) int64 {
	e.t.Helper()
	p := filepath.Join(e.media, filepath.FromSlash(rel))
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		e.t.Fatal(err)
	}
	return e.add(rel, kind, 1, 1, false, "")
}

func TestRemux_StreamsFFmpegOutput(t *testing.T) {
	e := newEnv(t)
	v := e.diskFile("movie.mkv", "video")
	a := e.diskFile("song.mka", "audio")
	_, c := remuxServer(e, fakeRemux("ok"))

	resp := c.do("GET", fmt.Sprintf("/api/remux/%d?t=12.5", v), "")
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "video/mp4" {
		t.Fatalf("%d %s %s", resp.StatusCode, resp.Header.Get("Content-Type"), body)
	}
	got := string(body)
	for _, want := range []string{"FAKE-MP4 ", "-ss 12.500 -i ", "movie.mkv", "-map 0:v:0? -map 0:a:0? -c copy", "-movflags empty_moov+default_base_moof -frag_duration 500000", "pipe:1"} {
		if !strings.Contains(got, want) {
			t.Errorf("args %q lack %q", got, want)
		}
	}
	resp = c.do("GET", fmt.Sprintf("/api/remux/%d", a), "")
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "audio/mp4" ||
		!strings.Contains(string(body), "-map 0:a:0 -vn") || strings.Contains(string(body), "-ss") {
		t.Fatalf("audio %d %s %s", resp.StatusCode, resp.Header.Get("Content-Type"), body)
	}
	for q, want := range map[string]int{"?t=-1": 400, "?t=abc": 400, "?t=NaN": 400} {
		if code, _ := c.body("GET", fmt.Sprintf("/api/remux/%d%s", v, q), ""); code != want {
			t.Errorf("%s: %d", q, code)
		}
	}
}

func TestRemux_FailureAndBusy(t *testing.T) {
	e := newEnv(t)
	v := e.diskFile("movie.mkv", "video")
	img := e.diskFile("pic.jpg", "image")
	s, c := remuxServer(e, fakeRemux("fail"))
	if code, body := c.body("GET", fmt.Sprintf("/api/remux/%d", v), ""); code != 422 || !strings.Contains(body, "could not be repackaged") {
		t.Fatalf("failure %d %s", code, body)
	}
	if code, _ := c.body("GET", fmt.Sprintf("/api/remux/%d", img), ""); code != 400 {
		t.Fatalf("image %d", code)
	}
	defer func(old time.Duration) { slotWait = old }(slotWait)
	slotWait = 50 * time.Millisecond
	for range maxRemux {
		s.remuxSem <- struct{}{}
	}
	if code, _ := c.body("GET", fmt.Sprintf("/api/remux/%d", v), ""); code != 429 {
		t.Fatalf("busy %d", code)
	}
}

// With a real ffmpeg, a small MKV comes back as fragmented MP4.
func TestRemux_RealFFmpeg(t *testing.T) {
	if testing.Short() {
		t.Skip("short")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not on PATH")
	}
	e := newEnv(t)
	src := filepath.Join(e.media, "clip.mkv")
	gen := exec.Command("ffmpeg", "-nostdin", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc=duration=2:size=64x64:rate=10",
		"-f", "lavfi", "-i", "sine=duration=2", "-c:v", "mpeg4", "-c:a", "aac", "-shortest", src)
	if out, err := gen.CombinedOutput(); err != nil {
		t.Skipf("cannot make a test clip: %v %s", err, out)
	}
	id := e.add("clip.mkv", "video", 1, 1, false, "")
	_, c := remuxServer(e, nil)
	resp := c.do("GET", fmt.Sprintf("/api/remux/%d?t=1", id), "")
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || len(body) < 8 || string(body[4:8]) != "ftyp" {
		t.Fatalf("%d, %d bytes, head %q", resp.StatusCode, len(body), body[:min(len(body), 16)])
	}
}

func TestKeyframeBefore(t *testing.T) {
	out := []byte(`{"frames":[{"pts_time":"11.400000"},{"pts_time":"21.400000"},{"pts_time":"31.400000"}],"format":{"start_time":"1.400000"}}`)
	for _, c := range []struct{ t, want float64 }{
		{25, 20}, {20, 20}, {35, 30}, {5, 5}, // 5: no keyframe in range → t
	} {
		if got := keyframeBefore(out, c.t); got < c.want-1e-6 || got > c.want+1e-6 {
			t.Errorf("t=%v: got %v, want %v", c.t, got, c.want)
		}
	}
	if got := keyframeBefore([]byte("garbage"), 7); got != 7 {
		t.Errorf("bad JSON: got %v", got)
	}
}

type fakeProbe struct{ calls int }

func (f *fakeProbe) Run(_ context.Context, name string, _ ...string) ([]byte, error) {
	f.calls++
	return []byte(`{"streams":[{"codec_type":"video","codec_name":"h264","width":1920,"height":1080},
		{"codec_type":"audio","codec_name":"ac3"}],"format":{"duration":"5400.5"}}`), nil
}

// A file the background indexer hasn't probed yet is probed when played, so
// the player knows its length (a piped stream can't tell the browser).
func TestPlay_ProbesUnprobedFile(t *testing.T) {
	e := newEnv(t)
	v := e.diskFile("film.mkv", "video")
	e.db.Exec(`UPDATE files SET probed_mtime=NULL, duration_ms=NULL, codecs=NULL WHERE id=?`, v)
	fp := &fakeProbe{}
	e.deps.Gen.R = fp
	_, c := remuxServer(e, nil)

	var out playResponse
	if code := c.decode("GET", fmt.Sprintf("/api/play/%d", v), "", &out); code != 200 {
		t.Fatalf("play %d", code)
	}
	if out.DurationMs != 5_400_500 || out.Mode != "transcode" || out.VideoCopy == nil || !*out.VideoCopy {
		t.Fatalf("want probed length and AC-3 audio conversion, got %+v", out)
	}
	// Stored: a second play doesn't probe again.
	c.decode("GET", fmt.Sprintf("/api/play/%d", v), "", &out)
	if fp.calls != 1 || out.DurationMs != 5_400_500 {
		t.Fatalf("calls %d, duration %d", fp.calls, out.DurationMs)
	}
}
