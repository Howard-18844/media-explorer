package api

import (
	"hash/crc32"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/davidho/media-explorer/internal/fileops"
)

func TestUpload_Routes(t *testing.T) {
	e, c := filesEnv(t, "a/1.mp3")
	var up struct {
		ID     string
		Offset int64
	}
	if code := c.sendJSON("POST", "/api/upload", m{"path": "media/a", "name": "n.mp3", "size": 6, "modified": 1_700_000_000_000}, &up); code != 200 {
		t.Fatal(code)
	}
	at := "/api/upload/" + up.ID
	sum := func(s string) string { return "&crc=" + strconv.FormatUint(uint64(crc32.ChecksumIEEE([]byte(s))), 16) }
	if code, _ := c.body("PUT", at+"?offset=0", "abc"); code != 400 {
		t.Fatal("no checksum:", code)
	}
	if code, _ := c.body("PUT", at+"?offset=0&crc=1", "abc"); code != 503 {
		t.Fatal("a wrong checksum:", code)
	}
	if code, b := c.body("PUT", at+"?offset=0"+sum("abc"), "abc"); code != 200 || !strings.Contains(b, `"offset":3`) {
		t.Fatal(code, b)
	}
	if code, b := c.body("PUT", at+"?offset=0"+sum("abc"), "abc"); code != 409 || !strings.Contains(b, `"offset":3`) {
		t.Fatal(code, b)
	}
	if code, b := c.body("GET", at, ""); code != 200 || !strings.Contains(b, `"offset":3`) {
		t.Fatal(code, b)
	}
	// A piece too large is refused unread, which may also cut the connection.
	big, _ := http.NewRequest("PUT", c.base+at+"?offset=3&crc=0", strings.NewReader(strings.Repeat("x", 16<<20+1)))
	big.Header.Set("X-CSRF-Token", c.csrf)
	if resp, err := c.hc.Do(big); err == nil {
		resp.Body.Close()
		if resp.StatusCode != 413 {
			t.Fatal("a piece too large:", resp.StatusCode)
		}
	}
	if code, b := c.body("PUT", at+"?offset=3"+sum("def"), "def"); code != 200 {
		t.Fatal(code, b)
	}
	// The unfinished file is not in any list.
	if l, _ := c.ls("path=media/a"); len(l.Entries) != 1 {
		t.Fatalf("%+v", l.Entries)
	}
	if code, b := c.body("POST", at+"/finish", ""); code != 200 || !strings.Contains(b, `"path":"media/a/n.mp3"`) {
		t.Fatal(code, b)
	}
	if b, err := os.ReadFile(filepath.Join(e.media, "a", "n.mp3")); string(b) != "abcdef" {
		t.Fatal(string(b), err)
	}
	// Cancel.
	c.sendJSON("POST", "/api/upload", m{"path": "media/a", "name": "o.mp3", "size": 6}, &up)
	if code, _ := c.body("DELETE", "/api/upload/"+up.ID, ""); code != 204 {
		t.Fatal(code)
	}
	if code, _ := c.body("GET", "/api/upload/"+up.ID, ""); code != 404 {
		t.Fatal(code)
	}
	// Not for other accounts.
	if code, _ := c.body("POST", "/api/users", `{"username":"kid","password":"password123","isAdmin":false}`); code != 200 {
		t.Fatal(code)
	}
	kid := e.anon()
	var in struct{ CSRF string }
	kid.json("POST", "/api/login", `{"username":"kid","password":"password123"}`, &in)
	kid.csrf = in.CSRF
	for _, try := range [][2]string{{"POST", "/api/upload"}, {"GET", at}, {"PUT", at + "?offset=0"}, {"POST", at + "/finish"}, {"DELETE", at}} {
		if code, _ := kid.body(try[0], try[1], `{}`); code != http.StatusForbidden {
			t.Error(try, code)
		}
	}
}

// A piece that stops coming is dropped, and none of it counts.
func TestUpload_Stalled(t *testing.T) {
	old := uploadStall
	uploadStall = 200 * time.Millisecond
	t.Cleanup(func() { uploadStall = old })
	e, c := filesEnv(t, "a/1.mp3")
	var up struct{ ID string }
	if code := c.sendJSON("POST", "/api/upload", m{"path": "media/a", "name": "s", "size": 10}, &up); code != 200 {
		t.Fatal(code)
	}
	conn, err := net.Dial("tcp", strings.TrimPrefix(e.srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	cookies := []string{}
	req, _ := http.NewRequest("GET", e.srv.URL, nil)
	for _, k := range c.hc.Jar.Cookies(req.URL) {
		cookies = append(cookies, k.String())
	}
	io.WriteString(conn, "PUT /api/upload/"+up.ID+"?offset=0&crc=0 HTTP/1.1\r\nHost: x\r\nX-CSRF-Token: "+c.csrf+
		"\r\nCookie: "+strings.Join(cookies, "; ")+"\r\nContent-Length: "+strconv.Itoa(10)+"\r\n\r\nabcd")
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	answer := make([]byte, 100)
	n, _ := conn.Read(answer)
	if !strings.Contains(string(answer[:n]), "503") {
		t.Fatalf("%q", answer[:n])
	}
	if code, b := c.body("GET", "/api/upload/"+up.ID, ""); code != 200 || !strings.Contains(b, `"offset":0`) {
		t.Fatal(code, b)
	}
}

func TestUpload_TooBigIsFinal(t *testing.T) {
	w := httptest.NewRecorder()
	uploadErr(w, fileops.ErrTooBig)
	if w.Code != http.StatusRequestEntityTooLarge || !strings.Contains(w.Body.String(), "4 GB") {
		t.Fatal(w.Code, w.Body)
	}
}
