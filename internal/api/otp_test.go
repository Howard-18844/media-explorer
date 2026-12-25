package api

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func appCode(secret string) string {
	key, _ := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
	m := hmac.New(sha1.New, key)
	binary.Write(m, binary.BigEndian, uint64(time.Now().Unix()/30))
	sum := m.Sum(nil)
	return fmt.Sprintf("%06d", binary.BigEndian.Uint32(sum[sum[19]&15:])&0x7fffffff%1000000)
}

func TestOTP_Routes(t *testing.T) {
	e := newEnv(t)
	admin := e.login()
	u := e.user("sam")
	var start struct{ Secret, URI string }
	if code := u.json("POST", "/api/me/otp/start", `{"password":"password123"}`, &start); code != 200 || start.Secret == "" {
		t.Fatal(code)
	}
	// Inside a session a wrong password or code is not 401: that would sign the page out.
	if code, _ := u.body("POST", "/api/me/otp/start", `{"password":"nope nope"}`); code != 400 {
		t.Fatal(code)
	}
	if code, _ := u.body("POST", "/api/me/otp/confirm", `{"code":"abc"}`); code != 400 {
		t.Fatal(code)
	}
	var made struct{ Codes []string }
	if code := u.json("POST", "/api/me/otp/confirm", `{"code":"`+appCode(start.Secret)+`"}`, &made); code != 200 || len(made.Codes) != 10 {
		t.Fatal(code)
	}
	for _, p := range []string{"/api/me", "/api/users"} {
		if _, body := admin.body("GET", p, ""); strings.Contains(body, start.Secret) {
			t.Fatal("the secret is sent again")
		}
	}
	if _, body := u.body("GET", "/api/me", ""); !strings.Contains(body, `"otp":true`) || !strings.Contains(body, `"otpCodes":10`) || strings.Contains(body, start.Secret) {
		t.Fatal(body)
	}

	login := func(extra string) (int, map[string]any) {
		c := e.anon()
		code, body := c.body("POST", "/api/login", `{"username":"sam","password":"password123"`+extra+`}`)
		var m map[string]any
		json.Unmarshal([]byte(body), &m)
		return code, m
	}
	for extra, want := range map[string]string{"": "code needed", `,"code":"000000x"`: "wrong code"} {
		if code, m := login(extra); code != 401 || m["needsCode"] != true || m["error"] != want || m["csrf"] != nil {
			t.Fatal(code, m)
		}
	}
	if code, m := login(`,"code":"` + made.Codes[0] + `"`); code != 200 || m["csrf"] == nil {
		t.Fatal(code, m)
	}

	var list []account
	admin.json("GET", "/api/users", "", &list)
	var id, me int64
	for _, a := range list {
		if a.Username == "sam" {
			id = a.ID
			if !a.OTP {
				t.Fatal("not shown as on")
			}
		} else if a.Me {
			me = a.ID
		}
	}
	del := func(c *client, id int64) int {
		code, _ := c.body("DELETE", fmt.Sprintf("/api/users/%d/otp", id), `{"currentPassword":"password123"}`)
		return code
	}
	if code := del(u, id); code != 403 {
		t.Fatal(code)
	}
	if code := del(admin, me); code != 409 {
		t.Fatal(code)
	}
	if code := del(admin, id); code != 204 {
		t.Fatal(code)
	}
	if code, _ := u.body("GET", "/api/me", ""); code != 401 {
		t.Fatal("still signed in:", code)
	}
	if code, m := login(""); code != 200 {
		t.Fatal(code, m)
	}
}

func TestAdminAsksAgain(t *testing.T) {
	e := newEnv(t)
	admin := e.login()
	code := func(method, p, body string) int {
		c, _ := admin.body(method, p, body)
		return c
	}
	var boss, kid account
	for _, body := range []string{`{"username":"boss","password":"password123","isAdmin":true}`,
		`{"username":"boss","password":"password123","isAdmin":true,"currentPassword":"nope nope"}`} {
		if c := code("POST", "/api/users", body); c != 400 {
			t.Fatal(body, c)
		}
	}
	if c := admin.json("POST", "/api/users", `{"username":"boss","password":"password123","isAdmin":true,"currentPassword":"password123"}`, &boss); c != 200 {
		t.Fatal(c)
	}
	// Ordinary accounts ask nothing.
	if c := admin.json("POST", "/api/users", `{"username":"kid","password":"password123","isAdmin":false}`, &kid); c != 200 {
		t.Fatal(c)
	}
	if c := code("PUT", fmt.Sprintf("/api/users/%d/password", kid.ID), `{"password":"password456"}`); c != 204 {
		t.Fatal(c)
	}
	reset := fmt.Sprintf("/api/users/%d/password", boss.ID)
	off := fmt.Sprintf("/api/users/%d/otp", kid.ID)
	if c := code("PUT", reset, `{"password":"password456"}`); c != 400 {
		t.Fatal(c)
	}
	for _, body := range []string{"", `{"currentPassword":"nope nope"}`} {
		if c := code("DELETE", off, body); c != 400 {
			t.Fatal(body, c)
		}
	}
	if c := code("PUT", reset, `{"password":"password456","currentPassword":"password123"}`); c != 204 {
		t.Fatal(c)
	}

	// Deleting an admin asks too; an ordinary account does not.
	del := fmt.Sprintf("/api/users/%d", boss.ID)
	for _, body := range []string{"", `{"currentPassword":"nope nope"}`} {
		if c := code("DELETE", del, body); c != 400 {
			t.Fatal(body, c)
		}
	}
	if c := code("DELETE", del, `{"currentPassword":"password123"}`); c != 204 {
		t.Fatal(c)
	}
	if c := code("DELETE", fmt.Sprintf("/api/users/%d", kid.ID), ""); c != 204 {
		t.Fatal(c)
	}
	admin.json("POST", "/api/users", `{"username":"kid","password":"password123","isAdmin":false}`, &kid)
	off = fmt.Sprintf("/api/users/%d/otp", kid.ID)

	// With two-step login on, a code too; a spare one counts.
	var start struct{ Secret string }
	var made struct{ Codes []string }
	admin.json("POST", "/api/me/otp/start", `{"password":"password123"}`, &start)
	if c := admin.json("POST", "/api/me/otp/confirm", `{"code":"`+appCode(start.Secret)+`"}`, &made); c != 200 {
		t.Fatal(c)
	}
	if c := code("DELETE", off, `{"currentPassword":"password123"}`); c != 400 {
		t.Fatal(c)
	}
	if c := code("DELETE", off, `{"currentPassword":"password123","currentCode":"`+made.Codes[0]+`"}`); c != 204 {
		t.Fatal(c)
	}
	// Guessing is throttled as signing in is, and nobody is signed out by it.
	last := 0
	for range 7 {
		last = code("DELETE", off, `{"currentPassword":"nope nope"}`)
	}
	if last != 429 || code("GET", "/api/me", "") != 200 {
		t.Fatal(last)
	}
}

// stream opens the events of c and tells when the server ends them.
func stream(t *testing.T, c *client, base string) <-chan struct{} {
	t.Helper()
	resp, err := c.hc.Get(base + "/api/events")
	if err != nil || resp.StatusCode != 200 {
		t.Fatal(resp, err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	done := make(chan struct{})
	go func() {
		io.Copy(io.Discard, resp.Body)
		close(done)
	}()
	return done
}

func TestEvents_EndWithTheSession(t *testing.T) {
	e := newEnv(t)
	admin := e.login()
	kid := e.user("kid")
	second := e.anon()
	signIn := func() {
		var out struct{ CSRF string }
		if code := second.json("POST", "/api/login", `{"username":"kid","password":"password123"}`, &out); code != 200 {
			t.Fatal(code)
		}
		second.csrf = out.CSRF
	}
	signIn()
	ended := func(name string, ch <-chan struct{}) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(3 * time.Second):
			t.Fatal(name, "still open")
		}
	}
	open := func(ch <-chan struct{}) {
		t.Helper()
		select {
		case <-ch:
			t.Fatal("ended though the session is there")
		case <-time.After(200 * time.Millisecond):
		}
	}
	mine, other, adm := stream(t, kid, e.srv.URL), stream(t, second, e.srv.URL), stream(t, admin, e.srv.URL)
	// Their own new password keeps this session and ends the other.
	if code, _ := kid.body("PUT", "/api/me/password", `{"old":"password123","password":"password123"}`); code != 204 {
		t.Fatal(code)
	}
	ended("password change", other)
	open(mine)
	signIn()
	other = stream(t, second, e.srv.URL)
	if code, _ := second.body("POST", "/api/logout", `{}`); code != 200 {
		t.Fatal(code)
	}
	ended("logout", other)
	open(mine)
	var list []account
	admin.json("GET", "/api/users", "", &list)
	for _, a := range list {
		if a.Username == "kid" {
			if code, _ := admin.body("DELETE", fmt.Sprintf("/api/users/%d", a.ID), ""); code != 204 {
				t.Fatal(code)
			}
		}
	}
	ended("account deleted", mine)
	open(adm)

	// A session that goes without anybody saying is seen at the heartbeat.
	s := newServer(e.deps)
	s.hb = 50 * time.Millisecond
	srv := httptest.NewServer(s.handler())
	t.Cleanup(srv.Close)
	beat := stream(t, admin, srv.URL)
	if _, err := e.db.Exec(`DELETE FROM sessions`); err != nil {
		t.Fatal(err)
	}
	ended("heartbeat", beat)
}
