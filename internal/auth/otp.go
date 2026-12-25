package auth

// Two-step login: codes from an authenticator app (TOTP, RFC 6238 with SHA-1,
// 6 digits, 30 seconds) and spare codes for a lost phone.

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net/url"
	"slices"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

var (
	ErrCodeNeeded = errors.New("auth: code needed")
	ErrWrongCode  = errors.New("auth: wrong code")
	ErrOTPOn      = errors.New("auth: two-step login is already on")
	ErrOTPOff     = errors.New("auth: two-step login is off")
	ErrManyCodes  = errors.New("auth: too many wrong codes, use a spare code or try again in an hour")
)

const (
	otpPeriod  = 30
	otpDigits  = 6
	otpIssuer  = "Media Explorer"
	spareCount = 10
	spareLen   = 10
	// no 0, 1, i, l, o: they are read as one another
	spareChars = "abcdefghjkmnpqrstuvwxyz23456789"
	// a longer name would make the QR code too fine to scan
	maxLabelRunes = 32
	// The limit a minute alone would still let someone with the password try
	// thousands of codes a day, so wrong ones of the app are counted by the
	// hour too.
	codeWindow = time.Hour
	codeMax    = 20
)

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// hotp is RFC 4226; RFC 6238 counts the steps of time.
func hotp(key []byte, step int64, digits int) string {
	m := hmac.New(sha1.New, key)
	binary.Write(m, binary.BigEndian, uint64(step))
	sum := m.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	n := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	mod := uint32(1)
	for range digits {
		mod *= 10
	}
	return fmt.Sprintf("%0*d", digits, n%mod)
}

// matchStep finds the step, one either side of now and after last, whose code
// this is. A last one beyond those means the clock was set back since: it
// would refuse every code until the clock caught up, so it is left out.
func matchStep(secret, code string, unix, last int64) (int64, bool) {
	key, err := b32.DecodeString(secret)
	if err != nil || len(key) == 0 {
		return 0, false
	}
	now := unix / otpPeriod
	if last > now+1 {
		last = 0
	}
	for step := now - 1; step <= now+1; step++ {
		if step > last && subtle.ConstantTimeCompare([]byte(hotp(key, step, otpDigits)), []byte(code)) == 1 {
			return step, true
		}
	}
	return 0, false
}

// cleanCode drops what people type between the characters.
func cleanCode(c string) string {
	return strings.ToLower(strings.NewReplacer(" ", "", "-", "").Replace(c))
}

func spareHash(c string) string {
	sum := sha256.Sum256([]byte(c))
	return hex.EncodeToString(sum[:])
}

// guess counts one try at a code of the app, before it is checked so that
// tries at the same time can't pass the limit. A right one is taken back.
func (s *Service) guess(id int64) (right func(), ok bool) {
	s.thMu.Lock()
	defer s.thMu.Unlock()
	now := s.now()
	list := s.guesses[id]
	for len(list) > 0 && !list[0].After(now.Add(-codeWindow)) {
		list = list[1:]
	}
	if len(list) >= codeMax {
		return nil, false
	}
	if s.guesses == nil {
		s.guesses = map[int64][]time.Time{}
	}
	s.guesses[id] = append(list, now)
	return func() {
		s.thMu.Lock()
		defer s.thMu.Unlock()
		if l := s.guesses[id]; len(l) > 0 {
			s.guesses[id] = l[:len(l)-1]
		}
	}, true
}

// The steps used lately are kept in memory too: once last is left out, it no
// longer says that an earlier code of these steps was used.
const keptSteps = 8

type usedStep struct {
	secret string
	step   int64
}

func (s *Service) wasUsed(id int64, u usedStep) bool {
	s.thMu.Lock()
	defer s.thMu.Unlock()
	return slices.Contains(s.used[id], u)
}

func (s *Service) markUsed(id int64, u usedStep) {
	s.thMu.Lock()
	defer s.thMu.Unlock()
	if s.used == nil {
		s.used = map[int64][]usedStep{}
	}
	l := append(s.used[id], u)
	s.used[id] = l[max(0, len(l)-keptSteps):]
}

// useCode takes a code of the app or a spare one, and uses it up. Each is one
// statement that changes a row or not, so of two requests with the same code
// only one gets in.
func (s *Service) useCode(id int64, secret string, last int64, code string) (bool, error) {
	var (
		res sql.Result
		err error
	)
	if len(code) == spareLen {
		res, err = s.DB.Exec(`DELETE FROM otp_codes WHERE user_id=? AND hash=?`, id, spareHash(code))
	} else {
		right, ok := s.guess(id)
		if !ok {
			return false, ErrManyCodes
		}
		step, ok := matchStep(secret, code, s.now().Unix(), last)
		if !ok {
			return false, nil
		}
		right()
		if s.wasUsed(id, usedStep{secret, step}) {
			return false, nil
		}
		res, err = s.DB.Exec(`UPDATE users SET otp_last=?1 WHERE id=?2 AND otp_on=1 AND otp_secret=?3 AND (otp_last<?1 OR otp_last>?4)`,
			step, id, secret, s.now().Unix()/otpPeriod+1)
		if err == nil {
			defer s.markUsed(id, usedStep{secret, step})
		}
	}
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// OTPState says whether an account asks for a code, and how many spare codes
// it has left.
func (s *Service) OTPState(id int64) (on bool, left int, err error) {
	err = s.DB.QueryRow(`SELECT otp_on, (SELECT count(*) FROM otp_codes WHERE user_id=?1) FROM users WHERE id=?1`, id).Scan(&on, &left)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNoUser
	}
	return on, left, err
}

// attempt reserves one of the tries that signing in counts too, so codes and
// passwords can't be guessed here either. done gives it back.
func (s *Service) attempt(u User, ip string) (done func(), err error) {
	ukey, ikey := nameKey(u.Username), "i:"+ip
	at, throttled := s.reserve(ukey, ikey)
	if throttled {
		return nil, ErrThrottled
	}
	return func() {
		s.release(ikey, at)
		s.release(ukey, at)
	}, nil
}

func (s *Service) checkOwn(id int64, password string) error {
	var hash string
	if err := s.DB.QueryRow(`SELECT pass_hash FROM users WHERE id=?`, id).Scan(&hash); err != nil {
		return err
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return ErrOldPassword
	}
	return nil
}

// StartOTP makes a new secret, not yet in use, and the address an
// authenticator app reads it from. One that is on is never written over.
func (s *Service) StartOTP(u User, password, ip string) (secret, uri string, err error) {
	done, err := s.attempt(u, ip)
	if err != nil {
		return "", "", err
	}
	if err := s.checkOwn(u.ID, password); err != nil {
		if !errors.Is(err, ErrOldPassword) {
			done()
		}
		return "", "", err
	}
	done()
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		return "", "", err
	}
	secret = b32.EncodeToString(b)
	res, err := s.DB.Exec(`UPDATE users SET otp_secret=?, otp_last=0 WHERE id=? AND otp_on=0`, secret, u.ID)
	if err != nil {
		return "", "", err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return "", "", errors.Join(err, ErrOTPOn)
	}
	return secret, otpURI(u.Username, secret), nil
}

func otpURI(username, secret string) string {
	name := []rune(strings.ReplaceAll(username, ":", " "))
	if len(name) > maxLabelRunes {
		name = name[:maxLabelRunes]
	}
	issuer := url.PathEscape(otpIssuer)
	return fmt.Sprintf("otpauth://totp/%s:%s?secret=%s&issuer=%s&algorithm=SHA1&digits=%d&period=%d",
		issuer, url.PathEscape(string(name)), secret, issuer, otpDigits, otpPeriod)
}

// newSpares replaces an account's spare codes and returns the new ones, which
// are kept only as hashes.
func newSpares(tx *sql.Tx, id int64) ([]string, error) {
	if _, err := tx.Exec(`DELETE FROM otp_codes WHERE user_id=?`, id); err != nil {
		return nil, err
	}
	var out []string
	for len(out) < spareCount {
		b := make([]byte, spareLen)
		for i := range b {
			n, err := rand.Int(rand.Reader, big.NewInt(int64(len(spareChars))))
			if err != nil {
				return nil, err
			}
			b[i] = spareChars[n.Int64()]
		}
		if _, err := tx.Exec(`INSERT INTO otp_codes(user_id, hash) VALUES(?,?)`, id, spareHash(string(b))); err != nil {
			return nil, err
		}
		out = append(out, string(b))
	}
	return out, nil
}

// ConfirmOTP turns two-step login on with a first code of the app, ends every
// session but keep and returns the spare codes.
func (s *Service) ConfirmOTP(u User, code, keep, ip string) ([]string, error) {
	done, err := s.attempt(u, ip)
	if err != nil {
		return nil, err
	}
	tx, err := s.DB.Begin()
	if err != nil {
		done()
		return nil, err
	}
	defer tx.Rollback()
	var secret string
	var on bool
	if err := tx.QueryRow(`SELECT otp_secret, otp_on FROM users WHERE id=?`, u.ID).Scan(&secret, &on); err != nil {
		done()
		return nil, err
	}
	if on || secret == "" {
		done()
		if on {
			return nil, ErrOTPOn
		}
		return nil, ErrOTPOff
	}
	step, ok := matchStep(secret, cleanCode(code), s.now().Unix(), 0)
	if !ok {
		return nil, ErrWrongCode
	}
	done()
	if _, err := tx.Exec(`UPDATE users SET otp_on=1, otp_last=? WHERE id=?`, step, u.ID); err != nil {
		return nil, err
	}
	codes, err := newSpares(tx, u.ID)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`DELETE FROM sessions WHERE user_id=? AND token_hash<>?`, u.ID, hashToken(keep)); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.markUsed(u.ID, usedStep{secret, step})
	return codes, nil
}

// Reauth asks a signed-in user for the password again, and for a code when
// two-step login is on: for what a stolen session must not do by itself.
func (s *Service) Reauth(u User, password, code, ip string) error {
	on, _, err := s.OTPState(u.ID)
	if err != nil {
		return err
	}
	if password == "" { // nothing was typed: not a try
		return ErrOldPassword
	}
	if on {
		return s.prove(u, password, code, ip)
	}
	done, err := s.attempt(u, ip)
	if err != nil {
		return err
	}
	if err := s.checkOwn(u.ID, password); err != nil {
		if !errors.Is(err, ErrOldPassword) {
			done()
		}
		return err
	}
	done()
	return nil
}

// prove asks a signed-in user for the password and a code again.
func (s *Service) prove(u User, password, code, ip string) error {
	done, err := s.attempt(u, ip)
	if err != nil {
		return err
	}
	if err := s.checkOwn(u.ID, password); err != nil {
		if !errors.Is(err, ErrOldPassword) {
			done()
		}
		return err
	}
	var secret string
	var on bool
	var last int64
	if err := s.DB.QueryRow(`SELECT otp_secret, otp_on, otp_last FROM users WHERE id=?`, u.ID).Scan(&secret, &on, &last); err != nil {
		done()
		return err
	}
	if code = cleanCode(code); !on || code == "" {
		done()
		if !on {
			return ErrOTPOff
		}
		return ErrCodeNeeded
	}
	ok, err := s.useCode(u.ID, secret, last, code)
	if err != nil {
		done()
		return err
	}
	if !ok {
		return ErrWrongCode
	}
	done()
	return nil
}

func clearOTP(tx *sql.Tx, id int64) (found bool, err error) {
	res, err := tx.Exec(`UPDATE users SET otp_secret='', otp_on=0, otp_last=0 WHERE id=?`, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	_, err = tx.Exec(`DELETE FROM otp_codes WHERE user_id=?`, id)
	return n > 0, err
}

// TurnOffOTP is a user turning their own two-step login off.
func (s *Service) TurnOffOTP(u User, password, code, ip string) error {
	if err := s.prove(u, password, code, ip); err != nil {
		return err
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := clearOTP(tx, u.ID); err != nil {
		return err
	}
	return tx.Commit()
}

// NewSpareCodes replaces the spare codes.
func (s *Service) NewSpareCodes(u User, password, code, ip string) ([]string, error) {
	if err := s.prove(u, password, code, ip); err != nil {
		return nil, err
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var on bool
	if err := tx.QueryRow(`SELECT otp_on FROM users WHERE id=?`, u.ID).Scan(&on); err != nil {
		return nil, err
	}
	if !on {
		return nil, ErrOTPOff
	}
	codes, err := newSpares(tx, u.ID)
	if err != nil {
		return nil, err
	}
	return codes, tx.Commit()
}

// RemoveOTP is an admin turning it off for an account that lost its phone, and
// signing that account out everywhere. Not for one's own: that asks for a code.
func (s *Service) RemoveOTP(id, by int64) error {
	if id == by {
		return ErrSelf
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	found, err := clearOTP(tx, id)
	if err != nil {
		return err
	}
	if !found {
		return ErrNoUser
	}
	if _, err := tx.Exec(`DELETE FROM sessions WHERE user_id=?`, id); err != nil {
		return err
	}
	return tx.Commit()
}
