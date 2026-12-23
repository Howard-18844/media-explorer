package api

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestOfflineManifest(t *testing.T) {
	e := newEnv(t)
	c := e.login()
	e.add("w", "dir", 0, 1, false, "")
	e.add("w/b", "dir", 0, 1, false, "")
	e.add("w/Delete", "dir", 0, 1, false, "")
	e.add("w/b/02.mp3", "audio", 3, 2, false, "")
	e.add("w/01.mp3", "audio", 3, 2, false, "")
	e.add("w/Delete/x.mp3", "audio", 3, 2, false, "")
	e.writeFile("w/01.mp3", []byte("abc"))
	e.writeFile("w/01.lrc", []byte("[00:01.00]line\n"))
	sub := e.add("w/01.lrc", "subtitle", 15, 3, false, "")

	var m offlineManifest
	if code := c.decode("GET", "/api/offline/manifest?path=media/w", "", &m); code != 200 {
		t.Fatal(code)
	}
	if m.Title != "w" || len(m.Files) != 2 || m.Files[0].Name != "01.mp3" || m.Files[1].Path != "media/w/b/02.mp3" ||
		m.Files[0].Kind != "audio" || len(m.Files[0].Subs) != 1 || m.Version == "" {
		t.Fatalf("%+v", m)
	}
	for _, u := range []string{m.Files[0].URL, m.Files[0].Subs[0].URL} {
		req, _ := http.NewRequest("GET", e.srv.URL+u, nil)
		req.Header.Set("Range", "bytes=1-2")
		resp, err := c.hc.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 206 || len(b) != 2 {
			t.Error(u, resp.StatusCode, string(b))
		}
	}
	e.db.Exec(`UPDATE files SET mtime=9 WHERE id=?`, sub)
	e.db.Exec(`UPDATE files SET size=9 WHERE rel='w/01.mp3'`)
	var again offlineManifest
	c.decode("GET", "/api/offline/manifest?path=media/w", "", &again)
	if again.Version == m.Version {
		t.Error("version did not change")
	}
	var one offlineManifest
	if code := c.decode("GET", "/api/offline/manifest?path=media/w/01.mp3", "", &one); code != 200 || len(one.Files) != 1 {
		t.Error("one file", code, one)
	}
	if code, body := c.body("GET", "/api/offline/manifest?path=media/w/01.lrc", ""); code != 400 || !strings.Contains(body, "audio") {
		t.Error("subtitle", code, body)
	}
	if code, _ := e.anon().body("GET", "/api/offline/manifest?path=media/w", ""); code != 401 {
		t.Error("anonymous", code)
	}
}
