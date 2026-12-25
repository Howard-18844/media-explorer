package api

import (
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestTicket_OpensOneFileWithoutSession(t *testing.T) {
	e := newEnv(t)
	e.writeFile("Film é.mp4", []byte("0123456789"))
	id := e.add("Film é.mp4", "video", 10, 1, false, "")
	note := e.add("note.txt", "other", 1, 1, false, "")
	c := e.login()
	var out struct{ URL string }
	if code := c.decode("POST", "/api/ticket/"+itoa(id), "", &out); code != 200 || !strings.HasSuffix(out.URL, ".mp4") {
		t.Fatalf("ticket %d %q", code, out.URL)
	}
	// A player without cookies, asking for a part of the file.
	req, _ := http.NewRequest("GET", e.srv.URL+out.URL, nil)
	req.Header.Set("Range", "bytes=4-6")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 206 || string(b) != "456" {
		t.Fatalf("open: %d %q", res.StatusCode, b)
	}
	anon := e.anon()
	for _, p := range []string{"/api/open/" + strings.Repeat("0", 64) + "/x.mp4", "/api/open//x.mp4"} {
		if code, _ := anon.body("GET", p, ""); code == 200 || code == 206 {
			t.Errorf("%s opened", p)
		}
	}
	if code, _ := anon.body("POST", "/api/ticket/"+itoa(id), ""); code != 401 {
		t.Errorf("ticket without a session: %d", code)
	}
	if code, _ := c.body("POST", "/api/ticket/"+itoa(note), ""); code != 400 {
		t.Errorf("ticket for a text file: %d", code)
	}
	noCSRF := *c
	noCSRF.csrf = ""
	if code, _ := noCSRF.body("POST", "/api/ticket/"+itoa(id), ""); code != 403 {
		t.Errorf("without CSRF: %d", code)
	}
}

func TestTickets_ExpireAndAreLimited(t *testing.T) {
	now := time.Unix(1000, 0)
	ts := &tickets{now: func() time.Time { return now }}
	first, _ := ts.issue(1, 1)
	now = now.Add(time.Minute)
	for range ticketMax {
		if _, err := ts.issue(2, 1); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, ok := ts.file(first); ok || len(ts.m) != ticketMax {
		t.Fatalf("oldest kept, %d live", len(ts.m))
	}
	last, _ := ts.issue(3, 1)
	if id, _, ok := ts.file(last); !ok || id != 3 {
		t.Fatal("new link does not open")
	}
	now = now.Add(ticketLife + time.Second)
	if _, _, ok := ts.file(last); ok {
		t.Fatal("expired link opens")
	}
}

func itoa(id int64) string { return strconv.FormatInt(id, 10) }
