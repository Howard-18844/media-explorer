package api

import (
	"bufio"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/davidho/media-explorer/internal/events"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/jobs"
	"github.com/davidho/media-explorer/internal/thumbs"
)

func (e *env) writeFile(rel string, data []byte) {
	e.t.Helper()
	p := filepath.Join(e.media, rel)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) row(id int64) index.FileRow {
	e.t.Helper()
	r, err := index.Store{DB: e.db}.Get(id)
	if err != nil {
		e.t.Fatal(err)
	}
	return r
}

func (e *env) putThumb(id int64, v thumbs.Variant) {
	e.t.Helper()
	p := e.gen.Path(e.row(id), v)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte("RIFFxxxxWEBP"), 0o644); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) get(c *client, p string, hdr ...string) *http.Response {
	e.t.Helper()
	req, _ := http.NewRequest("GET", e.srv.URL+p, nil)
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	return resp
}

func (e *env) jobPrio(id int64, arg string) (int, bool) {
	var p int
	err := e.db.QueryRow(`SELECT priority FROM jobs WHERE kind='thumb' AND target_id=? AND arg=?`, id, arg).Scan(&p)
	return p, err == nil
}

func TestFile_RangeRequest(t *testing.T) {
	e := newEnv(t)
	e.writeFile("a.mp4", []byte("0123456789abcdefghij"))
	id := e.add("a.mp4", "video", 20, 1, false, "")
	resp := e.get(e.login(), fmt.Sprintf("/api/file/%d", id), "Range", "bytes=0-9")
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 206 || string(b) != "0123456789" {
		t.Fatalf("%d %q", resp.StatusCode, b)
	}
	if resp.Header.Get("Content-Type") != "video/mp4" {
		t.Fatalf("ct %q", resp.Header.Get("Content-Type"))
	}
}

func TestFile_IDOutsideRoots(t *testing.T) {
	e := newEnv(t)
	outside := t.TempDir()
	os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret"), 0o644)
	if err := os.Symlink(outside, filepath.Join(e.media, "link")); err != nil {
		t.Skip("symlink unsupported:", err)
	}
	id := e.add("link/secret.txt", "other", 6, 1, false, "")
	resp := e.get(e.login(), fmt.Sprintf("/api/file/%d", id))
	defer resp.Body.Close()
	if resp.StatusCode != 403 {
		t.Fatalf("got %d", resp.StatusCode)
	}
}

func TestFile_DirAndMissing(t *testing.T) {
	e := newEnv(t)
	d := e.add("sub", "dir", 0, 1, false, "")
	c := e.login()
	for p, want := range map[string]int{fmt.Sprintf("/api/file/%d", d): 400, "/api/file/9999": 404, "/api/file/abc": 400} {
		r := e.get(c, p)
		r.Body.Close()
		if r.StatusCode != want {
			t.Fatalf("%s: %d want %d", p, r.StatusCode, want)
		}
	}
}

func TestFile_SecurityHeaders(t *testing.T) {
	e := newEnv(t)
	c := e.login()
	cases := []struct {
		name, kind  string
		csp, attach bool
	}{
		{"x.html", "other", true, true},
		{"x.HTM", "other", true, true},
		{"x.xhtml", "other", true, true},
		{"x.svg", "image", true, false},
		{"x.xml", "other", true, false},
		{"x.pdf", "other", false, false}, // frame-ancestors only, never a sandbox
		{"x.jpg", "image", false, false},
		{"x.mp4", "video", false, false},
	}
	for _, tc := range cases {
		e.writeFile(tc.name, []byte("<script>alert(1)</script>"))
		id := e.add(tc.name, tc.kind, 25, 1, false, "")
		resp := e.get(c, fmt.Sprintf("/api/file/%d", id))
		resp.Body.Close()
		h := resp.Header
		if resp.StatusCode != 200 || h.Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("%s: %d %v", tc.name, resp.StatusCode, h)
		}
		if got := h.Get("Content-Security-Policy") == "sandbox"; got != tc.csp {
			t.Errorf("%s: CSP %q, want sandbox=%v", tc.name, h.Get("Content-Security-Policy"), tc.csp)
		}
		if got := h.Get("Content-Disposition") == "attachment"; got != tc.attach {
			t.Errorf("%s: Content-Disposition %q, want attachment=%v", tc.name, h.Get("Content-Disposition"), tc.attach)
		}
	}
}

func TestFile_ContentTypeMkv(t *testing.T) {
	e := newEnv(t)
	e.writeFile("a.mkv", []byte("x"))
	e.writeFile("a.unknownext", []byte("x"))
	c := e.login()
	for name, want := range map[string]string{"a.mkv": "video/x-matroska", "a.unknownext": "application/octet-stream"} {
		id := e.add(name, "other", 1, 1, false, "")
		r := e.get(c, fmt.Sprintf("/api/file/%d", id))
		r.Body.Close()
		if got := r.Header.Get("Content-Type"); got != want {
			t.Fatalf("%s: %q want %q", name, got, want)
		}
	}
}

func TestFile_RequiresAuth(t *testing.T) {
	e := newEnv(t)
	r := e.get(e.anon(), "/api/file/1")
	r.Body.Close()
	if r.StatusCode != 401 {
		t.Fatal(r.StatusCode)
	}
}

func TestThumb_PendingThenReady(t *testing.T) {
	e := newEnv(t)
	id := e.add("a.jpg", "image", 10, 5, false, "")
	c := e.login()
	p := fmt.Sprintf("/api/thumb/%d?v=256", id)
	r := e.get(c, p)
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode != 202 || strings.TrimSpace(string(b)) != `{"pending":true}` {
		t.Fatalf("%d %s", r.StatusCode, b)
	}
	if prio, ok := e.jobPrio(id, "256"); !ok || prio != jobs.PrioVisible {
		t.Fatalf("job %d %v", prio, ok)
	}
	e.putThumb(id, thumbs.V256)
	key := thumbs.Key("media", "a.jpg", 10, 5)
	r = e.get(c, p+"&k="+key[:8])
	r.Body.Close()
	if r.StatusCode != 200 || r.Header.Get("Content-Type") != "image/webp" ||
		r.Header.Get("Cache-Control") != "private, max-age=31536000, immutable" {
		t.Fatalf("%d %v", r.StatusCode, r.Header)
	}
}

func TestThumb_ImmutableOnlyWithMatchingKey(t *testing.T) {
	e := newEnv(t)
	id := e.add("a.jpg", "image", 10, 5, false, "")
	e.putThumb(id, thumbs.V256)
	c := e.login()
	for _, q := range []string{"", "&k=deadbeef"} {
		r := e.get(c, fmt.Sprintf("/api/thumb/%d?v=256%s", id, q))
		r.Body.Close()
		if r.StatusCode != 200 || r.Header.Get("Cache-Control") != "no-cache" {
			t.Fatalf("%q: %d %q", q, r.StatusCode, r.Header.Get("Cache-Control"))
		}
	}
}

func TestThumb_ETag304(t *testing.T) {
	e := newEnv(t)
	id := e.add("a.jpg", "image", 10, 5, false, "")
	e.putThumb(id, thumbs.V256)
	c := e.login()
	p := fmt.Sprintf("/api/thumb/%d?v=256", id)
	r := e.get(c, p)
	r.Body.Close()
	etag := r.Header.Get("ETag")
	want := `"` + thumbs.Key("media", "a.jpg", 10, 5) + `_256"`
	if etag != want {
		t.Fatalf("etag %q want %q", etag, want)
	}
	r = e.get(c, p, "If-None-Match", etag)
	r.Body.Close()
	if r.StatusCode != 304 {
		t.Fatal(r.StatusCode)
	}
}

func TestThumb_FailedIs404(t *testing.T) {
	e := newEnv(t)
	id := e.add("a.jpg", "image", 10, 5, false, "")
	fp := strings.TrimSuffix(e.gen.Path(e.row(id), thumbs.V256), ".webp") + ".fail"
	os.MkdirAll(filepath.Dir(fp), 0o755)
	os.WriteFile(fp, []byte("x"), 0o644)
	r := e.get(e.login(), fmt.Sprintf("/api/thumb/%d?v=256", id))
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode != 404 || !strings.Contains(string(b), "thumbnail unavailable") {
		t.Fatalf("%d %s", r.StatusCode, b)
	}
}

func TestThumb_BadVariant400(t *testing.T) {
	e := newEnv(t)
	id := e.add("a.jpg", "image", 10, 5, false, "")
	au := e.add("a.mp3", "audio", 10, 5, true, "")
	c := e.login()
	for _, p := range []string{
		fmt.Sprintf("/api/thumb/%d", id), fmt.Sprintf("/api/thumb/%d?v=999", id),
		fmt.Sprintf("/api/art/%d?v=2048", au),
	} {
		r := e.get(c, p)
		r.Body.Close()
		if r.StatusCode != 400 {
			t.Fatalf("%s: %d", p, r.StatusCode)
		}
	}
}

func TestThumb_WrongKind404(t *testing.T) {
	e := newEnv(t)
	id := e.add("a.mp3", "audio", 10, 5, false, "")
	r := e.get(e.login(), fmt.Sprintf("/api/thumb/%d?v=256", id))
	r.Body.Close()
	if r.StatusCode != 404 {
		t.Fatal(r.StatusCode)
	}
}

func TestArt_OnlyForAudioWithArt(t *testing.T) {
	e := newEnv(t)
	with := e.add("a.mp3", "audio", 10, 5, true, "")
	without := e.add("b.mp3", "audio", 10, 5, false, "")
	img := e.add("c.jpg", "image", 10, 5, false, "")
	c := e.login()
	for id, want := range map[int64]int{with: 202, without: 404, img: 404} {
		r := e.get(c, fmt.Sprintf("/api/art/%d?v=256", id))
		r.Body.Close()
		if r.StatusCode != want {
			t.Fatalf("%d: %d want %d", id, r.StatusCode, want)
		}
	}
	if _, ok := e.jobPrio(with, "art256"); !ok {
		t.Fatal("no art256 job")
	}
}

func TestSprite(t *testing.T) {
	e := newEnv(t)
	v := e.add("a.mp4", "video", 10, 5, false, "")
	img := e.add("a.jpg", "image", 10, 5, false, "")
	c := e.login()
	r := e.get(c, fmt.Sprintf("/api/sprite/%d", v))
	r.Body.Close()
	if r.StatusCode != 202 {
		t.Fatal(r.StatusCode)
	}
	if _, ok := e.jobPrio(v, "sprite"); !ok {
		t.Fatal("no sprite job")
	}
	r = e.get(c, fmt.Sprintf("/api/sprite/%d", img))
	r.Body.Close()
	if r.StatusCode != 404 {
		t.Fatal(r.StatusCode)
	}
}

func TestPreview_RejectsNativeImage(t *testing.T) {
	e := newEnv(t)
	jpg := e.add("a.jpg", "image", 10, 5, false, "")
	heic := e.add("a.heic", "image", 10, 5, false, "")
	c := e.login()
	r := e.get(c, fmt.Sprintf("/api/preview/%d", jpg))
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode != 400 || !strings.Contains(string(b), "use /api/file for browser-native images") {
		t.Fatalf("%d %s", r.StatusCode, b)
	}
	r = e.get(c, fmt.Sprintf("/api/preview/%d", heic))
	r.Body.Close()
	if r.StatusCode != 202 {
		t.Fatal(r.StatusCode)
	}
	if prio, ok := e.jobPrio(heic, "2048"); !ok || prio != jobs.PrioVisible {
		t.Fatal("no 2048 job")
	}
}

func TestEvents_StreamsThumbEvent(t *testing.T) {
	e := newEnv(t)
	c := e.login()
	req, _ := http.NewRequest("GET", e.srv.URL+"/api/events", nil)
	resp, err := c.hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.Header.Get("Content-Type") != "text/event-stream" || resp.Header.Get("X-Accel-Buffering") != "no" ||
		resp.Header.Get("Cache-Control") != "no-cache" {
		t.Fatalf("%v", resp.Header)
	}
	go func() {
		for i := 0; i < 50; i++ {
			e.bus.Publish(events.Event{Type: "thumb", Data: thumbs.Ready{ID: 7, V: "256"}})
			time.Sleep(20 * time.Millisecond)
		}
	}()
	sc := bufio.NewScanner(resp.Body)
	var lines []string
	for len(lines) < 2 && sc.Scan() {
		lines = append(lines, sc.Text())
	}
	if len(lines) < 2 || lines[0] != "event: thumb" || lines[1] != `data: {"id":7,"v":"256"}` {
		t.Fatalf("%q", lines)
	}
}

func TestEvents_Heartbeat(t *testing.T) {
	e := newEnv(t)
	s := &server{shared: &shared{}, Deps: Deps{Bus: e.bus}, hb: 30 * time.Millisecond}
	ts := httptest.NewServer(http.HandlerFunc(s.events))
	defer ts.Close()
	resp, err := http.Get(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	sc := bufio.NewScanner(resp.Body)
	done := make(chan string, 1)
	go func() {
		if sc.Scan() {
			done <- sc.Text()
		}
	}()
	select {
	case l := <-done:
		if l != ": ping" {
			t.Fatalf("%q", l)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no heartbeat")
	}
}

func TestHealth_NoAuth(t *testing.T) {
	e := newEnv(t)
	var out map[string]any
	if code := e.anon().json("GET", "/api/health", "", &out); code != 200 {
		t.Fatal(code)
	}
	if _, ok := out["vaapi"].(bool); !ok || out["ok"] != true {
		t.Fatalf("%v", out)
	}
}

func TestThumb_VanishedFileNoImmutableOnError(t *testing.T) {
	e := newEnv(t)
	id := e.add("a.jpg", "image", 10, 5, false, "")
	// A directory at the cache path passes Exists but cannot be served,
	// like a file vanishing between Exists and Open.
	p := e.gen.Path(e.row(id), thumbs.V256)
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	key := thumbs.Key("media", "a.jpg", 10, 5)
	r := e.get(e.login(), fmt.Sprintf("/api/thumb/%d?v=256&k=%s", id, key[:8]))
	r.Body.Close()
	if r.StatusCode != 202 || strings.Contains(r.Header.Get("Cache-Control"), "immutable") || r.Header.Get("ETag") != "" {
		t.Fatalf("%d %v", r.StatusCode, r.Header)
	}
}

func TestFile_SymlinkInsideRootWorks(t *testing.T) {
	e := newEnv(t)
	e.writeFile("real/a.txt", []byte("hello"))
	if err := os.Symlink(filepath.Join(e.media, "real"), filepath.Join(e.media, "alias")); err != nil {
		t.Skip("symlink unsupported:", err)
	}
	id := e.add("alias/a.txt", "other", 5, 1, false, "")
	r := e.get(e.login(), fmt.Sprintf("/api/file/%d", id))
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode != 200 || string(b) != "hello" {
		t.Fatalf("%d %q", r.StatusCode, b)
	}
}

func (e *env) jobCount(kind string, id int64) int {
	e.t.Helper()
	var n int
	if err := e.db.QueryRow(`SELECT COUNT(*) FROM jobs WHERE kind=? AND target_id=?`, kind, id).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *env) probePrio(id int64) (int, bool) {
	var p int
	err := e.db.QueryRow(`SELECT priority FROM jobs WHERE kind='probe' AND target_id=?`, id).Scan(&p)
	return p, err == nil
}

func TestThumbAndSprite_UnprobedVideoQueuesProbe(t *testing.T) {
	for _, p := range []string{"/api/thumb/%d?v=256", "/api/thumb/%d?v=512", "/api/sprite/%d"} {
		e := newEnv(t)
		id := e.add("a.mp4", "video", 10, 5, false, "")
		e.unprobe(id)
		r := e.get(e.login(), fmt.Sprintf(p, id))
		r.Body.Close()
		if r.StatusCode != 202 {
			t.Fatalf("%s: status %d", p, r.StatusCode)
		}
		if prio, ok := e.probePrio(id); !ok || prio != jobs.PrioVisible {
			t.Fatalf("%s: probe job prio=%d ok=%v", p, prio, ok)
		}
		if n := e.jobCount("thumb", id); n != 0 {
			t.Fatalf("%s: %d thumb jobs queued before the probe", p, n)
		}
	}
}

func TestThumb_UnprobedCoverVideoQueuesThumb(t *testing.T) {
	e := newEnv(t)
	id := e.add("Movie/cover.mp4", "video", 10, 5, false, "")
	e.unprobe(id)
	r := e.get(e.login(), fmt.Sprintf("/api/thumb/%d?v=256", id))
	r.Body.Close()
	if r.StatusCode != 202 {
		t.Fatal(r.StatusCode)
	}
	if prio, ok := e.jobPrio(id, "256"); !ok || prio != jobs.PrioVisible {
		t.Fatalf("thumb job prio=%d ok=%v", prio, ok)
	}
	if n := e.jobCount("probe", id); n != 0 {
		t.Fatalf("cover queued %d probes", n)
	}
}

// The seek sheet is queued as background work, and only for a video of known length.
func TestSeekSheet(t *testing.T) {
	e := newEnv(t)
	v := e.add("a.mp4", "video", 10, 5, false, "")
	img := e.add("a.jpg", "image", 10, 5, false, "")
	c := e.login()
	get := func(id int64, want int) {
		t.Helper()
		r := e.get(c, fmt.Sprintf("/api/seek/%d", id))
		r.Body.Close()
		if r.StatusCode != want {
			t.Fatalf("%d: %d want %d", id, r.StatusCode, want)
		}
	}
	get(v, 404)
	get(img, 404)
	if _, err := e.db.Exec("UPDATE files SET duration_ms=180000 WHERE id=?", v); err != nil {
		t.Fatal(err)
	}
	get(v, 202)
	if p, ok := e.jobPrio(v, "seek"); !ok || p != jobs.PrioBackground {
		t.Fatalf("priority %d", p)
	}
}
