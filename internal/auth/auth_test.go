package auth

import (
	"crypto/sha256"
	"crypto/tls"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/davidho/media-explorer/internal/db"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) Add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func newSvc(t *testing.T) (*Service, *clock, *sql.DB) {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "me.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	c := &clock{t: time.Unix(1_700_000_000, 0)}
	return &Service{DB: d, Now: c.Now, Cost: bcrypt.MinCost}, c, d
}

func setup(t *testing.T, s *Service) (string, string) {
	t.Helper()
	tok, csrf, _, err := s.CreateFirstAdmin("admin", "password123")
	if err != nil {
		t.Fatal(err)
	}
	return tok, csrf
}

func TestSetup_OnlyOnce(t *testing.T) {
	s, _, _ := newSvc(t)
	need, _ := s.NeedsSetup()
	if !need {
		t.Fatal("expected needs setup")
	}
	_, _, u, err := s.CreateFirstAdmin("admin", "password123")
	if err != nil || !u.IsAdmin || u.Username != "admin" {
		t.Fatalf("first: %+v %v", u, err)
	}
	if need, _ := s.NeedsSetup(); need {
		t.Fatal("still needs setup")
	}
	if _, _, _, err := s.CreateFirstAdmin("other", "password123"); !errors.Is(err, ErrSetupDone) {
		t.Fatalf("got %v", err)
	}
}

func TestSetup_ShortPassword(t *testing.T) {
	s, _, _ := newSvc(t)
	if _, _, _, err := s.CreateFirstAdmin("admin", "short"); !errors.Is(err, ErrWeakPassword) {
		t.Fatalf("got %v", err)
	}
	long := make([]byte, 73)
	for i := range long {
		long[i] = 'a'
	}
	if _, _, _, err := s.CreateFirstAdmin("admin", string(long)); !errors.Is(err, ErrWeakPassword) {
		t.Fatalf("73 bytes: %v", err)
	}
	if need, _ := s.NeedsSetup(); !need {
		t.Fatal("no user should exist")
	}
}

func TestSetup_ConcurrentOnlyOneSucceeds(t *testing.T) {
	s, _, _ := newSvc(t)
	var ok int32
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, _, _, err := s.CreateFirstAdmin("admin", "password123"); err == nil {
				atomic.AddInt32(&ok, 1)
			}
		}()
	}
	wg.Wait()
	if ok != 1 {
		t.Fatalf("successes = %d", ok)
	}
	var n int
	s.DB.QueryRow("SELECT count(*) FROM users").Scan(&n)
	if n != 1 {
		t.Fatalf("users = %d", n)
	}
}

func TestDefaultCostIs12(t *testing.T) {
	s, _, d := newSvc(t)
	s.Cost = 0
	setup(t, s)
	var h string
	d.QueryRow("SELECT pass_hash FROM users").Scan(&h)
	c, err := bcrypt.Cost([]byte(h))
	if err != nil || c != 12 {
		t.Fatalf("cost = %d err=%v", c, err)
	}
}

func TestLogin_WrongPassword(t *testing.T) {
	s, _, _ := newSvc(t)
	setup(t, s)
	if _, _, _, err := s.Login("admin", "nopenopenope", "1.1.1.1"); !errors.Is(err, ErrBadCredentials) {
		t.Fatalf("got %v", err)
	}
	tok, csrf, u, err := s.Login("admin", "password123", "1.1.1.1")
	if err != nil || tok == "" || csrf == "" || u.Username != "admin" {
		t.Fatalf("login: %v", err)
	}
}

func TestLogin_UnknownUserSameError(t *testing.T) {
	s, _, _ := newSvc(t)
	setup(t, s)
	_, _, _, e1 := s.Login("ghost", "password123", "1.1.1.1")
	_, _, _, e2 := s.Login("admin", "wrongwrong", "1.1.1.1")
	if !errors.Is(e1, ErrBadCredentials) || e1 != e2 {
		t.Fatalf("e1=%v e2=%v", e1, e2)
	}
}

func TestLogin_Throttle(t *testing.T) {
	s, c, _ := newSvc(t)
	setup(t, s)
	for i := 0; i < 5; i++ {
		if _, _, _, err := s.Login("admin", "badbadbad", "9.9.9.9"); !errors.Is(err, ErrBadCredentials) {
			t.Fatalf("attempt %d: %v", i, err)
		}
	}
	if _, _, _, err := s.Login("admin", "password123", "9.9.9.9"); !errors.Is(err, ErrThrottled) {
		t.Fatalf("got %v", err)
	}
	c.Add(61 * time.Second)
	if _, _, _, err := s.Login("admin", "password123", "9.9.9.9"); err != nil {
		t.Fatalf("after window: %v", err)
	}
}

func TestLogin_ThrottleByIP(t *testing.T) {
	s, _, _ := newSvc(t)
	setup(t, s)
	for i := 0; i < 5; i++ {
		s.Login("user"+string(rune('a'+i)), "badbadbad", "7.7.7.7")
	}
	if _, _, _, err := s.Login("admin", "password123", "7.7.7.7"); !errors.Is(err, ErrThrottled) {
		t.Fatalf("got %v", err)
	}
	if _, _, _, err := s.Login("admin", "password123", "8.8.8.8"); err != nil {
		t.Fatalf("other ip: %v", err)
	}
}

func TestLogin_SuccessClearsUsernameCounter(t *testing.T) {
	s, _, _ := newSvc(t)
	setup(t, s)
	for i := 0; i < 4; i++ {
		s.Login("admin", "badbadbad", "1.0.0.1")
	}
	if _, _, _, err := s.Login("admin", "password123", "1.0.0.2"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		s.Login("admin", "badbadbad", "1.0.0.3")
	}
	if _, _, _, err := s.Login("admin", "password123", "1.0.0.4"); err != nil {
		t.Fatalf("got %v", err)
	}
}

func okHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := UserFrom(r.Context()); !ok {
			w.WriteHeader(500)
			return
		}
		w.WriteHeader(200)
	})
}

func do(h http.Handler, method, tok, csrf string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "/x", nil)
	if tok != "" {
		r.AddCookie(&http.Cookie{Name: CookieName, Value: tok})
	}
	if csrf != "" {
		r.Header.Set("X-CSRF-Token", csrf)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestMiddleware_RequiresSession(t *testing.T) {
	s, _, _ := newSvc(t)
	setup(t, s)
	h := s.Middleware(okHandler())
	w := do(h, "GET", "", "")
	if w.Code != 401 || w.Body.String() != `{"error":"unauthorized"}` || w.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("%d %q %q", w.Code, w.Body.String(), w.Header().Get("Content-Type"))
	}
	if w := do(h, "GET", "bogus", ""); w.Code != 401 {
		t.Fatalf("bogus: %d", w.Code)
	}
}

func TestMiddleware_CSRF(t *testing.T) {
	s, _, _ := newSvc(t)
	tok, csrf := setup(t, s)
	h := s.Middleware(okHandler())
	if w := do(h, "GET", tok, ""); w.Code != 200 {
		t.Fatalf("GET: %d", w.Code)
	}
	w := do(h, "POST", tok, "")
	if w.Code != 403 || w.Body.String() != `{"error":"csrf"}` {
		t.Fatalf("POST no hdr: %d %q", w.Code, w.Body.String())
	}
	if w := do(h, "POST", tok, "wrong"); w.Code != 403 {
		t.Fatalf("wrong: %d", w.Code)
	}
	if w := do(h, "POST", tok, csrf); w.Code != 200 {
		t.Fatalf("POST ok: %d", w.Code)
	}
	if w := do(h, "DELETE", tok, ""); w.Code != 403 {
		t.Fatalf("DELETE: %d", w.Code)
	}
}

func TestSession_Expired(t *testing.T) {
	s, c, _ := newSvc(t)
	tok, _ := setup(t, s)
	h := s.Middleware(okHandler())
	if w := do(h, "GET", tok, ""); w.Code != 200 {
		t.Fatalf("pre: %d", w.Code)
	}
	c.Add(30*24*time.Hour + time.Second)
	if w := do(h, "GET", tok, ""); w.Code != 401 {
		t.Fatalf("expired: %d", w.Code)
	}
}

func TestTokenNotStoredPlain(t *testing.T) {
	s, _, d := newSvc(t)
	tok, _ := setup(t, s)
	var h string
	if err := d.QueryRow("SELECT token_hash FROM sessions").Scan(&h); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(tok))
	if h == tok || h != hex.EncodeToString(sum[:]) {
		t.Fatalf("stored %q", h)
	}
}

func TestLogout_InvalidatesSession(t *testing.T) {
	s, _, _ := newSvc(t)
	tok, _ := setup(t, s)
	h := s.Middleware(okHandler())
	if err := s.Logout(tok); err != nil {
		t.Fatal(err)
	}
	if w := do(h, "GET", tok, ""); w.Code != 401 {
		t.Fatalf("after logout: %d", w.Code)
	}
	if err := s.Logout("never-existed"); err != nil {
		t.Fatalf("unknown token: %v", err)
	}
}

func TestCSRFLookup(t *testing.T) {
	s, _, _ := newSvc(t)
	tok, csrf := setup(t, s)
	got, err := s.CSRF(tok)
	if err != nil || got != csrf {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := s.CSRF("nope"); err == nil {
		t.Fatal("expected error")
	}
}

func TestCookieAttributes(t *testing.T) {
	get := func(r *http.Request) *http.Cookie {
		w := httptest.NewRecorder()
		SetCookie(w, r, "tok")
		cs := w.Result().Cookies()
		if len(cs) != 1 {
			t.Fatalf("cookies: %d", len(cs))
		}
		return cs[0]
	}
	c := get(httptest.NewRequest("GET", "/", nil))
	if c.Name != "me_session" || c.Value != "tok" || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode ||
		c.Path != "/" || c.Secure || c.MaxAge != 30*24*3600 {
		t.Fatalf("plain: %+v", c)
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("X-Forwarded-Proto", "https")
	if c := get(r); !c.Secure {
		t.Fatal("xfp https should be Secure")
	}
	r = httptest.NewRequest("GET", "/", nil)
	r.TLS = &tls.ConnectionState{}
	if c := get(r); !c.Secure {
		t.Fatal("TLS should be Secure")
	}
	w := httptest.NewRecorder()
	ClearCookie(w, httptest.NewRequest("GET", "/", nil))
	cc := w.Result().Cookies()[0]
	if cc.Name != "me_session" || cc.MaxAge >= 0 || !cc.HttpOnly {
		t.Fatalf("clear: %+v", cc)
	}
}

func TestLogin_ParallelBurstCappedAt5(t *testing.T) {
	s, _, _ := newSvc(t)
	setup(t, s)
	var bad, thr, other int32
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, _, err := s.Login("admin", "wrongwrong", "5.5.5.5")
			switch {
			case errors.Is(err, ErrBadCredentials):
				atomic.AddInt32(&bad, 1)
			case errors.Is(err, ErrThrottled):
				atomic.AddInt32(&thr, 1)
			default:
				atomic.AddInt32(&other, 1)
			}
		}()
	}
	wg.Wait()
	if bad > 5 || bad+thr != 20 || other != 0 {
		t.Fatalf("bad=%d throttled=%d other=%d", bad, thr, other)
	}
}

func TestLogin_HugeUsernameNoKey(t *testing.T) {
	s, _, _ := newSvc(t)
	setup(t, s)
	_, _, _, err := s.Login(strings.Repeat("x", 10*1024), "password123", "6.6.6.6")
	if !errors.Is(err, ErrBadCredentials) {
		t.Fatalf("got %v", err)
	}
	s.thMu.Lock()
	defer s.thMu.Unlock()
	for k := range s.failures {
		if strings.HasPrefix(k, "u:") {
			t.Fatalf("username key created: %q", k)
		}
	}
	if len(s.failures["i:6.6.6.6"]) != 1 {
		t.Fatal("ip not tracked")
	}
}

func TestPassword_RunesAndBytes(t *testing.T) {
	s, _, _ := newSvc(t)
	if _, _, _, err := s.CreateFirstAdmin("a", string([]rune{0x65e5, 0x672c, 0x8a9e, 0x30d1})); !errors.Is(err, ErrWeakPassword) {
		t.Fatalf("4 runes: %v", err)
	}
	if _, _, _, err := s.CreateFirstAdmin("a", strings.Repeat("a", 73)); !errors.Is(err, ErrWeakPassword) {
		t.Fatalf("73 bytes: %v", err)
	}
	if _, _, _, err := s.CreateFirstAdmin("a", strings.Repeat("a", 72)); err != nil {
		t.Fatalf("72 bytes: %v", err)
	}
}

func TestLogin_SuccessesDoNotBurnIPSlots(t *testing.T) {
	s, _, _ := newSvc(t)
	setup(t, s)
	for i := 0; i < 10; i++ {
		if _, _, _, err := s.Login("admin", "password123", "5.5.5.5"); err != nil {
			t.Fatalf("login %d: %v", i, err)
		}
	}
}

func TestLogin_SuccessReleasesOnlyItsOwnIPSlot(t *testing.T) {
	s, _, _ := newSvc(t)
	setup(t, s)
	const ip = "4.4.4.4"
	for i := 0; i < 4; i++ {
		if _, _, _, err := s.Login("admin", "badbadbad", ip); !errors.Is(err, ErrBadCredentials) {
			t.Fatalf("failure %d: %v", i, err)
		}
	}
	if _, _, _, err := s.Login("admin", "password123", ip); err != nil {
		t.Fatalf("success: %v", err)
	}
	if _, _, _, err := s.Login("admin", "badbadbad", ip); !errors.Is(err, ErrBadCredentials) {
		t.Fatalf("5th failure: %v", err)
	}
	if _, _, _, err := s.Login("admin", "password123", ip); !errors.Is(err, ErrThrottled) {
		t.Fatalf("want throttled, got %v", err)
	}
}

func TestLogin_DBErrorDoesNotBurnSlot(t *testing.T) {
	s, _, d := newSvc(t)
	setup(t, s)
	d.Close()
	if _, _, _, err := s.Login("admin", "password123", "3.3.3.3"); err == nil || errors.Is(err, ErrBadCredentials) {
		t.Fatalf("want db error, got %v", err)
	}
	s.thMu.Lock()
	defer s.thMu.Unlock()
	if n := len(s.failures); n != 0 {
		t.Fatalf("db error left %d throttle keys: %v", n, s.failures)
	}
}
