package api

import (
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/davidho/media-explorer/internal/helpers"
)

func TestPlayHelperCopy(t *testing.T) {
	e := newEnv(t)
	dir := t.TempDir()
	deps := e.deps
	deps.Helpers = &helpers.Maker{Store: deps.Store, Roots: deps.Roots, Q: deps.Q, Dir: dir}
	srv := httptest.NewServer(New(deps))
	t.Cleanup(srv.Close)
	e.srv = srv
	c := e.login()
	id := e.add("a.mkv", "video", 10, 5, false, "")
	if _, err := e.db.Exec(`UPDATE files SET codecs='{"video":"h264","audio":"ac3"}', duration_ms=1000 WHERE id=?`, id); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "x.mp4"), []byte("copy"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec(`INSERT INTO helper_copies VALUES('media','a.mkv',10,5,'x.mp4',4,0,0)`); err != nil {
		t.Fatal(err)
	}
	p := "/api/play/" + strconv.FormatInt(id, 10)
	var out struct{ Mode, URL string }
	if code := c.json("GET", p, "", &out); code != 200 || out.Mode != "direct" || !strings.HasPrefix(out.URL, "/api/helpers/file/") {
		t.Fatal(code, out)
	}
	resp := c.do("GET", out.URL, "")
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || string(body) != "copy" || resp.Header.Get("Content-Type") != "video/mp4" {
		t.Fatal(resp.StatusCode, string(body))
	}
	if code := e.anon().json("GET", out.URL, "", nil); code != 401 {
		t.Fatal("signed out:", code)
	}
	// Tried and not shown: the original is converted.
	if code := c.json("GET", p+"?force=1", "", &out); code != 200 || out.Mode == "direct" {
		t.Fatal(code, out)
	}
	// A file that plays as it is but has no jump points of its own gets the copy too.
	mp4 := e.add("b.mp4", "video", 10, 5, false, "")
	if _, err := e.db.Exec(`UPDATE files SET codecs='{"video":"h264","audio":"aac"}', duration_ms=1000 WHERE id=?`, mp4); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec(`INSERT INTO helper_copies VALUES('media','b.mp4',10,5,'x.mp4',4,0,0)`); err != nil {
		t.Fatal(err)
	}
	if code := c.json("GET", "/api/play/"+strconv.FormatInt(mp4, 10), "", &out); code != 200 || !strings.HasPrefix(out.URL, "/api/helpers/file/") {
		t.Fatal(code, out)
	}
	if _, err := e.db.Exec(`DELETE FROM helper_copies WHERE rel='b.mp4'`); err != nil {
		t.Fatal(err)
	}
	var st struct {
		On             bool
		LimitGB, Count int
	}
	if code := c.json("GET", "/api/helpers", "", &st); code != 200 || !st.On || st.LimitGB != 20 || st.Count != 1 {
		t.Fatal(code, st)
	}
	if code := c.json("PUT", "/api/helpers", `{"on":false,"limitGB":5}`, &st); code != 200 || st.On || st.LimitGB != 5 {
		t.Fatal(code, st)
	}
	if code := c.json("DELETE", "/api/helpers", "", &st); code != 200 || st.Count != 0 {
		t.Fatal(code, st)
	}
}
