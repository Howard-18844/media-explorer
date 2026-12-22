package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/davidho/media-explorer/internal/idle"
)

// What a person does counts as use; a page that only asks for things does not.
func TestUsed(t *testing.T) {
	e := newEnv(t)
	c := e.login()
	gate := idle.New(time.Hour)
	e.deps.Idle = gate
	srv := httptest.NewServer(New(e.deps))
	defer srv.Close()
	out := e.anon()
	c.base, out.base = srv.URL, srv.URL
	if code := c.json("GET", "/api/libraries", "", nil); code != 200 || gate.Busy() {
		t.Fatalf("reading: %d, busy %v", code, gate.Busy())
	}
	for _, p := range []string{"/api/adult", "/api/lengths"} {
		if code := c.json("POST", p, `{"ids":[1]}`, nil); code != 200 || gate.Busy() {
			t.Fatalf("reading with %s: %d, busy %v", p, code, gate.Busy())
		}
	}
	if code := out.json("POST", "/api/active", "", nil); code != 401 || gate.Busy() {
		t.Fatalf("signed out: %d, busy %v", code, gate.Busy())
	}
	if code := c.json("POST", "/api/active", "", nil); code != http.StatusNoContent || !gate.Busy() {
		t.Fatalf("active: %d, busy %v", code, gate.Busy())
	}

	gate = idle.New(time.Hour)
	rec := httptest.NewRecorder()
	if _, err := (&playing{rec, gate}).Write([]byte("film")); err != nil || !gate.Busy() || rec.Body.String() != "film" {
		t.Fatal("a film sent to another player is use too")
	}
}
