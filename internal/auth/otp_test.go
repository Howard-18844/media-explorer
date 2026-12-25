package auth

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// The SHA-1 vectors of RFC 6238, appendix B (8 digits).
func TestHOTP_RFCVectors(t *testing.T) {
	key := []byte("12345678901234567890")
	for unix, want := range map[int64]string{59: "94287082", 1111111109: "07081804", 1111111111: "14050471",
		1234567890: "89005924", 2000000000: "69279037", 20000000000: "65353130"} {
		if got := hotp(key, unix/otpPeriod, 8); got != want {
			t.Errorf("%d: %s, want %s", unix, got, want)
		}
		if got := hotp(key, unix/otpPeriod, 6); got != want[2:] {
			t.Errorf("%d: %s, want %s", unix, got, want[2:])
		}
	}
}

// codeAt is the code of the app, off steps from now.
func codeAt(t *testing.T, s *Service, secret string, off int64) string {
	t.Helper()
	key, err := b32.DecodeString(secret)
	if err != nil {
		t.Fatal(err)
	}
	return hotp(key, s.now().Unix()/otpPeriod+off, otpDigits)
}

// wrong is a code that no step near now has.
func wrong(t *testing.T, s *Service, secret string) string {
	for _, c := range []string{"000000", "111111", "222222", "333333"} {
		if c != codeAt(t, s, secret, -1) && c != codeAt(t, s, secret, 0) && c != codeAt(t, s, secret, 1) {
			return c
		}
	}
	return ""
}

type otpAccount struct {
	s      *Service
	c      *clock
	u      User
	secret string
	spares []string
	tok    string
}

// withOTP is the admin with two-step login on, two minutes later.
func withOTP(t *testing.T) *otpAccount {
	t.Helper()
	s, c, _ := newSvc(t)
	tok, _, u, err := s.CreateFirstAdmin("admin", "password123")
	if err != nil {
		t.Fatal(err)
	}
	secret, uri, err := s.StartOTP(u, "password123", "me")
	if err != nil || len(secret) != 32 || !strings.HasPrefix(uri, "otpauth://totp/Media%20Explorer:admin?secret="+secret+"&issuer=Media%20Explorer&") {
		t.Fatal(secret, uri, err)
	}
	spares, err := s.ConfirmOTP(u, codeAt(t, s, secret, 0), tok, "me")
	if err != nil || len(spares) != 10 {
		t.Fatal(spares, err)
	}
	c.Add(2 * time.Minute)
	return &otpAccount{s, c, u, secret, spares, tok}
}

func (a *otpAccount) login(code, ip string) error {
	_, _, _, err := a.s.LoginCode("admin", "password123", code, ip)
	return err
}

func (a *otpAccount) sessions(t *testing.T) (n int) {
	if err := a.s.DB.QueryRow(`SELECT count(*) FROM sessions`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestOTP_Login(t *testing.T) {
	a := withOTP(t)
	before := a.sessions(t)
	if err := a.login("", "a"); !errors.Is(err, ErrCodeNeeded) {
		t.Fatal(err)
	}
	if err := a.login(wrong(t, a.s, a.secret), "a"); !errors.Is(err, ErrWrongCode) {
		t.Fatal(err)
	}
	if _, _, _, err := a.s.LoginCode("admin", "wrong password", codeAt(t, a.s, a.secret, 0), "a"); !errors.Is(err, ErrBadCredentials) {
		t.Fatal(err)
	}
	for _, off := range []int64{-2, 2} {
		if err := a.login(codeAt(t, a.s, a.secret, off), "b"); !errors.Is(err, ErrWrongCode) {
			t.Fatal(off, err)
		}
	}
	if a.sessions(t) != before {
		t.Fatal("a session without a code")
	}
	// One step either side, each once, and none at or before the last one used.
	early, now, late := codeAt(t, a.s, a.secret, -1), codeAt(t, a.s, a.secret, 0), codeAt(t, a.s, a.secret, 1)
	for _, c := range []string{early, now, late} {
		if err := a.login(c[:3]+" "+c[3:], "c"); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []string{early, now, late} {
		if err := a.login(c, "d"); !errors.Is(err, ErrWrongCode) {
			t.Fatal("used again:", err)
		}
	}
}

func TestOTP_ConfirmCodeIsUsedUp(t *testing.T) {
	s, _, _ := newSvc(t)
	tok, _, u, _ := s.CreateFirstAdmin("admin", "password123")
	if _, err := s.ConfirmOTP(u, "000000", tok, "a"); !errors.Is(err, ErrOTPOff) {
		t.Fatal("confirm without start:", err)
	}
	if _, _, err := s.StartOTP(u, "nope nope", "a"); !errors.Is(err, ErrOldPassword) {
		t.Fatal(err)
	}
	secret, _, err := s.StartOTP(u, "password123", "a")
	if err != nil {
		t.Fatal(err)
	}
	// Not on yet: signing in asks nothing.
	other, _, _, err := s.Login("admin", "password123", "a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ConfirmOTP(u, wrong(t, s, secret), tok, "a"); !errors.Is(err, ErrWrongCode) {
		t.Fatal(err)
	}
	code := codeAt(t, s, secret, 0)
	if _, err := s.ConfirmOTP(u, code, tok, "a"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CSRF(tok); err != nil {
		t.Fatal("own session ended")
	}
	if _, err := s.CSRF(other); err == nil {
		t.Fatal("another session stayed")
	}
	if _, _, _, err := s.LoginCode("admin", "password123", code, "a"); !errors.Is(err, ErrWrongCode) {
		t.Fatal(err)
	}
	if _, _, err := s.StartOTP(u, "password123", "a"); !errors.Is(err, ErrOTPOn) {
		t.Fatal("a secret written over:", err)
	}
	var kept string
	s.DB.QueryRow(`SELECT otp_secret FROM users`).Scan(&kept)
	if kept != secret {
		t.Fatal("secret changed")
	}
}

func TestOTP_Throttle(t *testing.T) {
	a := withOTP(t)
	bad := wrong(t, a.s, a.secret)
	// A missing code locks nobody out.
	for range 4 * throttleMax {
		if err := a.login("", "a"); !errors.Is(err, ErrCodeNeeded) {
			t.Fatal(err)
		}
	}
	for range throttleMax - 1 {
		if err := a.login(bad, "a"); !errors.Is(err, ErrWrongCode) {
			t.Fatal(err)
		}
	}
	// Nor does it clear what was counted.
	if err := a.login("", "a"); !errors.Is(err, ErrCodeNeeded) {
		t.Fatal(err)
	}
	if err := a.login(bad, "a"); !errors.Is(err, ErrWrongCode) {
		t.Fatal(err)
	}
	// Over the limit nothing is said about password or code, from any address.
	for _, code := range []string{"", bad, codeAt(t, a.s, a.secret, 0), a.spares[0]} {
		for _, ip := range []string{"a", "z"} {
			if err := a.login(code, ip); !errors.Is(err, ErrThrottled) {
				t.Fatal(code, err)
			}
		}
	}
	if _, err := a.s.NewSpareCodes(a.u, "password123", a.spares[0], "z"); !errors.Is(err, ErrThrottled) {
		t.Fatal("codes guessed through the settings:", err)
	}
	a.c.Add(2 * time.Minute)
	if err := a.login(a.spares[0], "a"); err != nil {
		t.Fatal(err)
	}
}

func TestOTP_SpareCodes(t *testing.T) {
	a := withOTP(t)
	seen := map[string]bool{}
	for _, c := range a.spares {
		if len(c) != 10 || seen[c] {
			t.Fatal(a.spares)
		}
		seen[c] = true
		var n int
		a.s.DB.QueryRow(`SELECT count(*) FROM otp_codes WHERE hash=?`, c).Scan(&n)
		if n != 0 {
			t.Fatal("kept as it is")
		}
	}
	first := a.spares[0]
	if err := a.login(strings.ToUpper(first[:5])+"-"+first[5:], "a"); err != nil {
		t.Fatal(err)
	}
	if err := a.login(first, "a"); !errors.Is(err, ErrWrongCode) {
		t.Fatal("used twice:", err)
	}
	if _, left, _ := a.s.OTPState(a.u.ID); left != 9 {
		t.Fatal(left)
	}
	if _, err := a.s.NewSpareCodes(a.u, "password123", "", "b"); !errors.Is(err, ErrCodeNeeded) {
		t.Fatal(err)
	}
	if _, err := a.s.NewSpareCodes(a.u, "nope nope", a.spares[1], "b"); !errors.Is(err, ErrOldPassword) {
		t.Fatal(err)
	}
	fresh, err := a.s.NewSpareCodes(a.u, "password123", a.spares[1], "b")
	if err != nil || len(fresh) != 10 {
		t.Fatal(err)
	}
	if err := a.login(a.spares[2], "c"); !errors.Is(err, ErrWrongCode) {
		t.Fatal("an old one works:", err)
	}
	if err := a.login(fresh[0], "c"); err != nil {
		t.Fatal(err)
	}
}

func TestOTP_OnceAtTheSameTime(t *testing.T) {
	a := withOTP(t)
	for _, code := range []string{codeAt(t, a.s, a.secret, 0), a.spares[0]} {
		before := a.sessions(t)
		var wg sync.WaitGroup
		var mu sync.Mutex
		in := 0
		for i := range 4 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				err := a.login(code, string(rune('a'+i)))
				mu.Lock()
				defer mu.Unlock()
				if err == nil {
					in++
				} else if !errors.Is(err, ErrWrongCode) {
					t.Error(err)
				}
			}()
		}
		wg.Wait()
		if in != 1 || a.sessions(t) != before+1 {
			t.Fatal(code, "got in", in)
		}
		a.c.Add(2 * time.Minute) // the refused tries leave the window
	}
}

func TestOTP_OffAndOn(t *testing.T) {
	a := withOTP(t)
	if err := a.s.TurnOffOTP(a.u, "password123", wrong(t, a.s, a.secret), "a"); !errors.Is(err, ErrWrongCode) {
		t.Fatal(err)
	}
	if err := a.s.TurnOffOTP(a.u, "password123", a.spares[0], "a"); err != nil {
		t.Fatal(err)
	}
	if on, left, _ := a.s.OTPState(a.u.ID); on || left != 0 {
		t.Fatal(on, left)
	}
	if err := a.login("", "a"); err != nil {
		t.Fatal(err)
	}
	if err := a.s.TurnOffOTP(a.u, "password123", "123456", "a"); !errors.Is(err, ErrOTPOff) {
		t.Fatal(err)
	}
	secret, _, err := a.s.StartOTP(a.u, "password123", "a")
	if err != nil || secret == a.secret {
		t.Fatal(err)
	}
	// The same step as a code used before works for a new secret.
	if _, err := a.s.ConfirmOTP(a.u, codeAt(t, a.s, secret, 0), a.tok, "a"); err != nil {
		t.Fatal(err)
	}
}

func TestOTP_AdminRemovesAndResets(t *testing.T) {
	a := withOTP(t)
	other, err := a.s.CreateUser("other", "password123", true)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.s.RemoveOTP(a.u.ID, a.u.ID); !errors.Is(err, ErrSelf) {
		t.Fatal(err)
	}
	if err := a.s.RemoveOTP(999, other.ID); !errors.Is(err, ErrNoUser) {
		t.Fatal(err)
	}
	if err := a.s.ResetPassword(a.u.ID, "password456"); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := a.s.Login("admin", "password456", "a"); !errors.Is(err, ErrCodeNeeded) {
		t.Fatal("a reset turned it off:", err)
	}
	tok, _, _, err := a.s.LoginCode("admin", "password456", a.spares[0], "a")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.s.RemoveOTP(a.u.ID, other.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.s.CSRF(tok); err == nil {
		t.Fatal("still signed in")
	}
	if on, left, _ := a.s.OTPState(a.u.ID); on || left != 0 {
		t.Fatal(on, left)
	}
	if _, _, _, err := a.s.Login("admin", "password456", "a"); err != nil {
		t.Fatal(err)
	}
}

func TestOTP_CodesAnHour(t *testing.T) {
	a := withOTP(t)
	bad := wrong(t, a.s, a.secret)
	for i := range codeMax {
		if i%throttleMax == 0 {
			a.c.Add(throttleWindow + time.Second)
			bad = wrong(t, a.s, a.secret)
		}
		if err := a.login(bad, "a"); !errors.Is(err, ErrWrongCode) {
			t.Fatal(i, err)
		}
	}
	a.c.Add(2 * time.Minute)
	if err := a.login(codeAt(t, a.s, a.secret, 0), "b"); !errors.Is(err, ErrManyCodes) {
		t.Fatal(err)
	}
	if err := a.login(a.spares[0], "b"); err != nil {
		t.Fatal("a spare code:", err)
	}
	a.c.Add(codeWindow)
	if err := a.login(codeAt(t, a.s, a.secret, 0), "b"); err != nil {
		t.Fatal(err)
	}
}

func TestOTP_ClockSetBack(t *testing.T) {
	a := withOTP(t)
	early := codeAt(t, a.s, a.secret, 0)
	if err := a.login(early, "a"); err != nil {
		t.Fatal(err)
	}
	// Used an hour ahead, then the clock is put right again.
	a.c.Add(time.Hour)
	if err := a.login(codeAt(t, a.s, a.secret, 0), "a"); err != nil {
		t.Fatal(err)
	}
	a.c.Add(-time.Hour)
	if err := a.login(early, "b"); !errors.Is(err, ErrWrongCode) {
		t.Fatal("used twice:", err)
	}
	next := codeAt(t, a.s, a.secret, 1)
	if err := a.login(next, "c"); err != nil {
		t.Fatal(err)
	}
	if err := a.login(next, "c"); !errors.Is(err, ErrWrongCode) {
		t.Fatal("used twice:", err)
	}
	// Also after a restart, which forgets what was kept in memory.
	a.s.DB.Exec(`UPDATE users SET otp_last=otp_last+1000`)
	a.c.Add(5 * time.Minute)
	now := codeAt(t, a.s, a.secret, 0)
	if err := a.login(now, "d"); err != nil {
		t.Fatal(err)
	}
	if err := a.login(now, "d"); !errors.Is(err, ErrWrongCode) {
		t.Fatal("used twice:", err)
	}
}

func TestReauth(t *testing.T) {
	a := withOTP(t)
	if err := a.s.Reauth(a.u, "password123", "", "a"); !errors.Is(err, ErrCodeNeeded) {
		t.Fatal(err)
	}
	if err := a.s.Reauth(a.u, "password123", a.spares[0], "a"); err != nil {
		t.Fatal(err)
	}
	if err := a.s.Reauth(a.u, "nope nope", a.spares[1], "a"); !errors.Is(err, ErrOldPassword) {
		t.Fatal(err)
	}
}
