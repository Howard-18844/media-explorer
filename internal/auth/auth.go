// Package auth implements first-run admin setup, login/logout, cookie
// sessions, CSRF protection and login throttling.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

const (
	CookieName      = "me_session"
	SessionLifetime = 30 * 24 * time.Hour
	DefaultCost     = 12

	throttleWindow  = time.Minute
	throttleMax     = 5
	minPasswordLen  = 8
	maxPasswordLen  = 72 // bcrypt limit, in bytes
	maxUsernameLen  = 64
	maxThrottleKeys = 4096
)

var (
	ErrBadCredentials = errors.New("auth: bad credentials")
	ErrThrottled      = errors.New("auth: too many attempts")
	ErrSetupDone      = errors.New("auth: setup already done")
	ErrWeakPassword   = errors.New("auth: password must be 8+ characters, at most 72 bytes")
	ErrBadUsername    = errors.New("auth: username must be 1-64 characters")
	ErrNoSession      = errors.New("auth: no such session")
)

type User struct {
	ID       int64
	Username string
	IsAdmin  bool
	Limited  bool // sees only some folders (limits.go)
}

type Service struct {
	DB   *sql.DB
	Now  func() time.Time
	Cost int // bcrypt cost; 0 means DefaultCost

	setupMu sync.Mutex

	dummyOnce sync.Once
	dummyHash []byte

	thMu     sync.Mutex
	failures map[string][]time.Time
	guesses  map[int64][]time.Time // wrong codes of the app, per account (otp.go)
	used     map[int64][]usedStep  // codes of the app used lately (otp.go)
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) cost() int {
	if s.Cost == 0 {
		return DefaultCost
	}
	return s.Cost
}

func (s *Service) NeedsSetup() (bool, error) {
	var n int
	if err := s.DB.QueryRow(`SELECT count(*) FROM users`).Scan(&n); err != nil {
		return false, err
	}
	return n == 0, nil
}

func normUsername(u string) (string, error) {
	u = strings.TrimSpace(u)
	if n := len([]rune(u)); n < 1 || n > maxUsernameLen {
		return "", ErrBadUsername
	}
	return u, nil
}

func checkPassword(p string) error {
	if utf8.RuneCountInString(p) < minPasswordLen || len(p) > maxPasswordLen {
		return ErrWeakPassword
	}
	return nil
}

func randToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func hashToken(tok string) string {
	sum := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(sum[:])
}

// CreateFirstAdmin creates the initial admin (only if no user exists) and
// logs them in.
func (s *Service) CreateFirstAdmin(username, password string) (token, csrf string, u User, err error) {
	username, err = normUsername(username)
	if err != nil {
		return "", "", User{}, err
	}
	if err = checkPassword(password); err != nil {
		return "", "", User{}, err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), s.cost())
	if err != nil {
		return "", "", User{}, err
	}
	token, csrf, err = newPair()
	if err != nil {
		return "", "", User{}, err
	}

	// The mutex serialises setups in-process; the in-transaction check keeps
	// the invariant even against another process on the same database.
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	tx, err := s.DB.Begin()
	if err != nil {
		return "", "", User{}, err
	}
	defer tx.Rollback()
	var n int
	if err = tx.QueryRow(`SELECT count(*) FROM users`).Scan(&n); err != nil {
		return "", "", User{}, err
	}
	if n > 0 {
		return "", "", User{}, ErrSetupDone
	}
	now := s.now()
	res, err := tx.Exec(`INSERT INTO users(username, pass_hash, is_admin, created_at) VALUES(?,?,1,?)`,
		username, string(hash), now.Unix())
	if err != nil {
		return "", "", User{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return "", "", User{}, err
	}
	if _, err = tx.Exec(`INSERT INTO sessions(token_hash, user_id, csrf, expires_at) VALUES(?,?,?,?)`,
		hashToken(token), id, csrf, now.Add(SessionLifetime).Unix()); err != nil {
		return "", "", User{}, err
	}
	if err = tx.Commit(); err != nil {
		return "", "", User{}, err
	}
	return token, csrf, User{ID: id, Username: username, IsAdmin: true}, nil
}

func newPair() (string, string, error) {
	t, err := randToken()
	if err != nil {
		return "", "", err
	}
	c, err := randToken()
	if err != nil {
		return "", "", err
	}
	return t, c, nil
}

func (s *Service) getDummy() []byte {
	s.dummyOnce.Do(func() {
		s.dummyHash, _ = bcrypt.GenerateFromPassword([]byte("dummy-password-for-timing"), s.cost())
	})
	return s.dummyHash
}

// nameKey is what the tries for one name are counted under.
func nameKey(username string) string {
	sum := sha256.Sum256([]byte(username))
	return "u:" + hex.EncodeToString(sum[:])
}

// Login is LoginCode without a code.
func (s *Service) Login(username, password, ip string) (token, csrf string, u User, err error) {
	return s.LoginCode(username, password, "", ip)
}

// LoginCode signs in. An account with two-step login also needs a code of its
// authenticator app or a spare one (otp.go).
func (s *Service) LoginCode(username, password, code, ip string) (token, csrf string, u User, err error) {
	ikey := "i:" + ip
	name, nerr := normUsername(username)
	if nerr != nil {
		// Invalid username: never becomes a map key; counts against the ip only.
		if _, throttled := s.reserve("", ikey); throttled {
			return "", "", User{}, ErrThrottled
		}
		bcrypt.CompareHashAndPassword(s.getDummy(), []byte(password))
		return "", "", User{}, ErrBadCredentials
	}
	username = name
	ukey := nameKey(username)
	// Reserve the attempt atomically BEFORE the slow bcrypt compare so a
	// parallel burst cannot exceed the limit. Only credential failures keep
	// the reservation: a success or a server-side error gives it back.
	at, throttled := s.reserve(ukey, ikey)
	if throttled {
		return "", "", User{}, ErrThrottled
	}
	giveBack := func() {
		s.release(ikey, at)
		s.release(ukey, at)
	}

	var (
		id      int64
		hash    string
		isAdmin int
		secret  string
		otpOn   int
		last    int64
	)
	qerr := s.DB.QueryRow(`SELECT id, pass_hash, is_admin, otp_secret, otp_on, otp_last FROM users WHERE username = ?`, username).
		Scan(&id, &hash, &isAdmin, &secret, &otpOn, &last)
	switch {
	case errors.Is(qerr, sql.ErrNoRows):
		bcrypt.CompareHashAndPassword(s.getDummy(), []byte(password))
		return "", "", User{}, ErrBadCredentials
	case qerr != nil:
		giveBack()
		return "", "", User{}, qerr
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return "", "", User{}, ErrBadCredentials
	}
	if otpOn != 0 {
		// Asking for the code is not a failed try. It clears nothing either:
		// that would give whoever has the password endless guesses at codes.
		if code = cleanCode(code); code == "" {
			giveBack()
			return "", "", User{}, ErrCodeNeeded
		}
		ok, err := s.useCode(id, secret, last, code)
		if err != nil {
			giveBack()
			return "", "", User{}, err
		}
		if !ok {
			return "", "", User{}, ErrWrongCode
		}
	}

	token, csrf, err = newPair()
	if err != nil {
		giveBack()
		return "", "", User{}, err
	}
	now := s.now()
	// Opportunistic cleanup of expired sessions.
	s.DB.Exec(`DELETE FROM sessions WHERE expires_at <= ?`, now.Unix())
	// Not if the password or two-step login changed since they were read: that
	// ended the other sessions, and this one must not come after.
	res, err := s.DB.Exec(`INSERT INTO sessions(token_hash, user_id, csrf, expires_at)
		SELECT ?, id, ?, ? FROM users WHERE id=? AND pass_hash=? AND otp_on=?`,
		hashToken(token), csrf, now.Add(SessionLifetime).Unix(), id, hash, otpOn)
	if err != nil {
		giveBack()
		return "", "", User{}, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		giveBack()
		return "", "", User{}, errors.Join(err, ErrBadCredentials)
	}
	s.clearFailures(ukey)
	s.release(ikey, at)
	return token, csrf, User{ID: id, Username: username, IsAdmin: isAdmin != 0}, nil
}

// pruned returns the failures of key still inside the window. Caller holds thMu.
func (s *Service) pruned(key string, now time.Time) []time.Time {
	list := s.failures[key]
	cut := now.Add(-throttleWindow)
	i := 0
	for i < len(list) && !list[i].After(cut) {
		i++
	}
	list = list[i:]
	if len(list) == 0 {
		delete(s.failures, key)
		return nil
	}
	s.failures[key] = list
	return list
}

// reserve atomically checks the limit and, if not exceeded, records an attempt
// against both keys at the returned timestamp. throttled is true when the
// caller is over the limit (nothing is recorded then). An empty ukey is
// skipped. New username keys are refused once the map is at its hard cap (ip
// keys are always tracked).
func (s *Service) reserve(ukey, ikey string) (at time.Time, throttled bool) {
	s.thMu.Lock()
	defer s.thMu.Unlock()
	if s.failures == nil {
		s.failures = map[string][]time.Time{}
	}
	now := s.now()
	if len(s.failures) > maxThrottleKeys { // sweep entries that left the window
		for k := range s.failures {
			s.pruned(k, now)
		}
	}
	if len(s.pruned(ikey, now)) >= throttleMax {
		return time.Time{}, true
	}
	if ukey != "" && len(s.pruned(ukey, now)) >= throttleMax {
		return time.Time{}, true
	}
	s.failures[ikey] = append(s.failures[ikey], now)
	if ukey != "" {
		_, exists := s.failures[ukey]
		if exists || len(s.failures) < maxThrottleKeys {
			s.failures[ukey] = append(s.failures[ukey], now)
		}
	}
	return now, false
}

// release removes exactly one attempt recorded at `at` under key (the one a
// reserve call returned), leaving every other attempt in place. A missing key
// or entry is a no-op.
func (s *Service) release(key string, at time.Time) {
	if key == "" {
		return
	}
	s.thMu.Lock()
	defer s.thMu.Unlock()
	list := s.failures[key]
	for i := len(list) - 1; i >= 0; i-- {
		if list[i].Equal(at) {
			list = append(list[:i:i], list[i+1:]...)
			if len(list) == 0 {
				delete(s.failures, key)
			} else {
				s.failures[key] = list
			}
			return
		}
	}
}

func (s *Service) clearFailures(key string) {
	s.thMu.Lock()
	defer s.thMu.Unlock()
	delete(s.failures, key)
}

// Logout deletes the session. An unknown token is not an error.
func (s *Service) Logout(token string) error {
	_, err := s.DB.Exec(`DELETE FROM sessions WHERE token_hash = ?`, hashToken(token))
	return err
}

// CSRF returns the CSRF token of a valid, unexpired session.
func (s *Service) CSRF(token string) (string, error) {
	_, csrf, err := s.lookup(token)
	return csrf, err
}

func (s *Service) lookup(token string) (User, string, error) {
	if token == "" {
		return User{}, "", ErrNoSession
	}
	var (
		u       User
		csrf    string
		exp     int64
		isAdmin int
	)
	err := s.DB.QueryRow(`SELECT u.id, u.username, u.is_admin, u.limited, s.csrf, s.expires_at
		FROM sessions s JOIN users u ON u.id = s.user_id WHERE s.token_hash = ?`, hashToken(token)).
		Scan(&u.ID, &u.Username, &isAdmin, &u.Limited, &csrf, &exp)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, "", ErrNoSession
	}
	if err != nil {
		return User{}, "", err
	}
	if exp <= s.now().Unix() {
		return User{}, "", ErrNoSession
	}
	u.IsAdmin = isAdmin != 0
	return u, csrf, nil
}

func isHTTPS(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func SetCookie(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   int(SessionLifetime / time.Second),
		HttpOnly: true,
		Secure:   isHTTPS(r),
		SameSite: http.SameSiteStrictMode,
	})
}

func ClearCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   isHTTPS(r),
		SameSite: http.SameSiteStrictMode,
	})
}

type ctxKey struct{}

func UserFrom(ctx context.Context) (User, bool) {
	u, ok := ctx.Value(ctxKey{}).(User)
	return u, ok
}

func writeJSONErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	w.Write([]byte(`{"error":"` + msg + `"}`))
}

// RequireAdmin rejects non-admin users with 403 {"error":"admin"}. It runs
// inside Middleware, which supplies the user and checks CSRF first.
func (s *Service) RequireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, ok := UserFrom(r.Context()); !ok || !u.IsAdmin {
			writeJSONErr(w, http.StatusForbidden, "admin")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Service) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(CookieName)
		if err != nil {
			writeJSONErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		u, csrf, err := s.lookup(c.Value)
		if err != nil {
			if errors.Is(err, ErrNoSession) {
				writeJSONErr(w, http.StatusUnauthorized, "unauthorized")
			} else {
				writeJSONErr(w, http.StatusInternalServerError, "internal")
			}
			return
		}
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-CSRF-Token")), []byte(csrf)) != 1 {
				writeJSONErr(w, http.StatusForbidden, "csrf")
				return
			}
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, u)))
	})
}
