// Package services keeps what an admin set up in the app for outside
// services: the proxy, the API keys, and how much of each free allowance has
// been used. Nothing is sent to a service past the limits set here.
package services

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // the image may have no time zone files
)

// Services.
const (
	NVIDIA = "nvidia"
	Gemini = "gemini"
	Vision = "vision" // Google Cloud Vision
)

// Defaults for what is not set.
const (
	DefaultNVIDIAVision = "nvidia/nemotron-3.5-super-vl-120b-a12b"
	DefaultNVIDIAText   = "qwen/qwen4-35b-a3b"
	DefaultGeminiModel  = "gemini-3.1-flash-lite" // free of charge on the free tier
	DefaultNVIDIADaily  = 300
	DefaultGeminiDaily  = 200
	DefaultVisionMonth  = 900 // Google gives 1,000 a month free
	MaxVisionMonth      = 1000
)

var (
	// ErrLimit: the allowance set for the service is used up for now.
	ErrLimit = errors.New("the free allowance of this service is used up for now")
	// ErrNoKey: the service has not been set up.
	ErrNoKey = errors.New("no API key has been set for this service")
	// ErrNoProxy: Google's services are only asked through the proxy.
	ErrNoProxy = errors.New("Google's services are only used through the proxy, and none is set")
	// ErrRefused: the service would not take this request; a smaller one may do.
	ErrRefused = errors.New("the service refused the request")
)

// Settings is what the admin set. Keys and the proxy password never leave
// the server once saved.
type Settings struct {
	ProxyHost     string `json:"proxyHost"`
	ProxyPort     int    `json:"proxyPort"`
	ProxyUser     string `json:"proxyUser"`
	ProxyPassword string `json:"proxyPassword"`

	NVIDIAKey         string `json:"nvidiaKey"`
	NVIDIAVisionModel string `json:"nvidiaVisionModel"`
	NVIDIATextModel   string `json:"nvidiaTextModel"`
	NVIDIADaily       int    `json:"nvidiaDaily"`

	GeminiKey   string `json:"geminiKey"`
	GeminiModel string `json:"geminiModel"`
	GeminiDaily int    `json:"geminiDaily"`

	VisionKey     string `json:"visionKey"`
	VisionMonthly int    `json:"visionMonthly"`
}

func (s *Settings) defaults() {
	if s.NVIDIAVisionModel == "" {
		s.NVIDIAVisionModel = DefaultNVIDIAVision
	}
	if s.NVIDIATextModel == "" {
		s.NVIDIATextModel = DefaultNVIDIAText
	}
	if s.GeminiModel == "" {
		s.GeminiModel = DefaultGeminiModel
	}
	if s.NVIDIADaily <= 0 {
		s.NVIDIADaily = DefaultNVIDIADaily
	}
	if s.GeminiDaily <= 0 {
		s.GeminiDaily = DefaultGeminiDaily
	}
	if s.VisionMonthly <= 0 {
		s.VisionMonthly = DefaultVisionMonth
	}
	s.VisionMonthly = min(s.VisionMonthly, MaxVisionMonth)
}

// Store holds the settings; it is safe for concurrent use.
type Store struct {
	DB *sql.DB
	// EnvProxy is the proxy from the server's environment, used while none
	// is set in the app.
	EnvProxy *url.URL
	// Now is the clock; tests replace it.
	Now func() time.Time

	mu       sync.Mutex
	set      Settings
	blocked  map[string]time.Time // a service that answered "too many" rests until then
	lastErr  map[string]string
	onChange []func()
}

const settingsKey = "services"

// Load reads the saved settings.
func (s *Store) Load() error {
	var v string
	err := s.DB.QueryRow(`SELECT value FROM app_settings WHERE key=?`, settingsKey).Scan(&v)
	var set Settings
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return err
	default:
		if err := json.Unmarshal([]byte(v), &set); err != nil {
			return fmt.Errorf("services settings: %w", err)
		}
	}
	set.defaults()
	s.mu.Lock()
	s.set = set
	s.mu.Unlock()
	return nil
}

// Get is a copy of the settings, secrets included: for the server only.
func (s *Store) Get() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	set := s.set
	set.defaults()
	return set
}

// OnChange runs f after each save.
func (s *Store) OnChange(f func()) {
	s.mu.Lock()
	s.onChange = append(s.onChange, f)
	s.mu.Unlock()
}

// Change is a save: nil leaves a setting as it is; for keys and the
// password, "" removes them.
type Change struct {
	ProxyHost     *string `json:"proxyHost"`
	ProxyPort     *int    `json:"proxyPort"`
	ProxyUser     *string `json:"proxyUser"`
	ProxyPassword *string `json:"proxyPassword"`

	NVIDIAKey         *string `json:"nvidiaKey"`
	NVIDIAVisionModel *string `json:"nvidiaVisionModel"`
	NVIDIATextModel   *string `json:"nvidiaTextModel"`
	NVIDIADaily       *int    `json:"nvidiaDaily"`

	GeminiKey   *string `json:"geminiKey"`
	GeminiModel *string `json:"geminiModel"`
	GeminiDaily *int    `json:"geminiDaily"`

	VisionKey     *string `json:"visionKey"`
	VisionMonthly *int    `json:"visionMonthly"`
}

// Save applies a change, checks it, and stores it.
func (s *Store) Save(c Change) error {
	s.mu.Lock()
	set := s.set
	str := func(dst *string, v *string) {
		if v != nil {
			*dst = strings.TrimSpace(*v)
		}
	}
	str(&set.ProxyHost, c.ProxyHost)
	str(&set.ProxyUser, c.ProxyUser)
	if c.ProxyPassword != nil {
		set.ProxyPassword = *c.ProxyPassword // may start or end with a space
	}
	str(&set.NVIDIAKey, c.NVIDIAKey)
	str(&set.NVIDIAVisionModel, c.NVIDIAVisionModel)
	str(&set.NVIDIATextModel, c.NVIDIATextModel)
	str(&set.GeminiKey, c.GeminiKey)
	str(&set.GeminiModel, c.GeminiModel)
	str(&set.VisionKey, c.VisionKey)
	for _, p := range []struct {
		dst      *int
		v        *int
		max      int
		what     string
		zeroFree bool
	}{
		{&set.ProxyPort, c.ProxyPort, 65535, "proxy port", true},
		{&set.NVIDIADaily, c.NVIDIADaily, 100000, "NVIDIA requests a day", false},
		{&set.GeminiDaily, c.GeminiDaily, 100000, "Gemini requests a day", false},
		{&set.VisionMonthly, c.VisionMonthly, MaxVisionMonth, "Google Vision requests a month", false},
	} {
		if p.v == nil {
			continue
		}
		if *p.v < 0 || *p.v > p.max || (*p.v == 0 && !p.zeroFree) {
			s.mu.Unlock()
			return fmt.Errorf("%s must be 1 to %d", p.what, p.max)
		}
		*p.dst = *p.v
	}
	if set.ProxyHost != "" {
		if _, err := proxyURL(set); err != nil {
			s.mu.Unlock()
			return err
		}
	}
	for _, m := range []string{set.NVIDIAVisionModel, set.NVIDIATextModel, set.GeminiModel} {
		if !modelRe(m) {
			s.mu.Unlock()
			return fmt.Errorf("model names are letters, digits and . _ - / : only")
		}
	}
	set.defaults()
	b, err := json.Marshal(set)
	if err == nil {
		_, err = s.DB.Exec(`INSERT INTO app_settings(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, settingsKey, string(b))
	}
	if err != nil {
		s.mu.Unlock()
		return err
	}
	s.set = set
	s.blocked, s.lastErr = nil, nil // new keys or limits: try again
	fs := append([]func(){}, s.onChange...)
	s.mu.Unlock()
	for _, f := range fs {
		f()
	}
	return nil
}

func modelRe(m string) bool {
	if m == "" || len(m) > 100 {
		return m == ""
	}
	for _, r := range m {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._-/:", r)) {
			return false
		}
	}
	return true
}

// Proxy is the proxy to use: the one set in the app, else the server's.
func (s *Store) Proxy() *url.URL {
	set := s.Get()
	if set.ProxyHost == "" {
		return s.EnvProxy
	}
	u, err := proxyURL(set)
	if err != nil {
		return nil
	}
	return u
}

// ProxySet reports whether the proxy comes from the app's settings.
func (s *Store) ProxySet() bool { return s.Get().ProxyHost != "" }

func proxyURL(set Settings) (*url.URL, error) {
	host := set.ProxyHost
	scheme := "http"
	if i := strings.Index(host, "://"); i >= 0 {
		scheme, host = strings.ToLower(host[:i]), host[i+3:]
	}
	host = strings.TrimSuffix(host, "/")
	if scheme != "http" && scheme != "https" && scheme != "socks5" {
		return nil, fmt.Errorf("the proxy must be http, https or socks5")
	}
	if set.ProxyPort == 0 {
		h, p, err := net.SplitHostPort(host)
		if err != nil {
			return nil, fmt.Errorf("set the proxy's port")
		}
		host = net.JoinHostPort(h, p)
	} else {
		if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") && net.ParseIP(host) == nil {
			return nil, fmt.Errorf("put the proxy's port in the port field only")
		}
		host = net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(set.ProxyPort))
	}
	if strings.ContainsAny(host, "/?#@ ") {
		return nil, fmt.Errorf("the proxy's address must be an IP or a host name")
	}
	u := &url.URL{Scheme: scheme, Host: host}
	if set.ProxyUser != "" {
		u.User = url.UserPassword(set.ProxyUser, set.ProxyPassword)
	}
	return u, nil
}

// Key is the API key of a service ("" when not set).
func (s *Store) Key(service string) string {
	set := s.Get()
	switch service {
	case NVIDIA:
		return set.NVIDIAKey
	case Gemini:
		return set.GeminiKey
	case Vision:
		return set.VisionKey
	}
	return ""
}

var pacific = func() *time.Location {
	l, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		return time.UTC
	}
	return l
}()

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// period is the counter a request falls in, and the most it may hold.
func (s *Store) period(service string) (string, int, time.Time) {
	set := s.Get()
	t := s.now().In(pacific)
	if service == Vision {
		next := time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, pacific)
		return t.Format("2006-01"), set.VisionMonthly, next
	}
	limit := set.NVIDIADaily
	if service == Gemini {
		limit = set.GeminiDaily
	}
	next := time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, pacific)
	return t.Format("2006-01-02"), limit, next
}

// Spend counts one request to service before it is sent, or answers ErrLimit
// (or ErrNoKey) when it may not be sent. A request is counted even if it then
// fails: one that timed out may still have been counted by the service.
func (s *Store) Spend(service string) error {
	if s.Key(service) == "" {
		return ErrNoKey
	}
	s.mu.Lock()
	until := s.blocked[service]
	s.mu.Unlock()
	if s.now().Before(until) {
		return ErrLimit
	}
	p, limit, _ := s.period(service)
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRow(`SELECT COALESCE((SELECT count FROM service_usage WHERE service=? AND period=?), 0)`, service, p).Scan(&n); err != nil {
		return err
	}
	if n >= limit {
		return ErrLimit
	}
	if _, err := tx.Exec(`INSERT INTO service_usage(service, period, count) VALUES(?, ?, 1)
		ON CONFLICT(service, period) DO UPDATE SET count=count+1`, service, p); err != nil {
		return err
	}
	return tx.Commit()
}

// Rest keeps a service that answered "too many requests" or "quota used up"
// alone until its counters start again (at least an hour).
func (s *Store) Rest(service, why string) {
	_, _, next := s.period(service)
	if floor := s.now().Add(time.Hour); next.Before(floor) {
		next = floor
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.blocked == nil {
		s.blocked = map[string]time.Time{}
	}
	s.blocked[service] = next
	s.note(service, why)
}

// RestFor keeps a service alone for d (a burst that was too fast, or a
// setting that has to be fixed first).
func (s *Store) RestFor(service string, d time.Duration, why string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.blocked == nil {
		s.blocked = map[string]time.Time{}
	}
	if until := s.now().Add(d); until.After(s.blocked[service]) {
		s.blocked[service] = until
	}
	s.note(service, why)
}

// Unrest lets a service be asked again at once (after a test the user ran
// on purpose, whose failure should not keep the service resting).
func (s *Store) Unrest(service string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.blocked, service)
}

// Note keeps the last problem a service had, for the settings page.
func (s *Store) Note(service, why string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.note(service, why)
}

func (s *Store) note(service, why string) {
	if s.lastErr == nil {
		s.lastErr = map[string]string{}
	}
	if why == "" {
		delete(s.lastErr, service)
	} else {
		s.lastErr[service] = why
	}
}

// Usage is one service's state, for the settings page.
type Usage struct {
	Service   string `json:"service"`
	Ready     bool   `json:"ready"` // a key is set (and for Google, a proxy)
	Used      int    `json:"used"`
	Limit     int    `json:"limit"`
	Per       string `json:"per"` // "day" or "month"
	ResetsAt  int64  `json:"resetsAt"`
	RestUntil int64  `json:"restUntil,omitempty"`
	Error     string `json:"error,omitempty"`
}

// Usages lists the state of every service.
func (s *Store) Usages() ([]Usage, error) {
	var out []Usage
	for _, sv := range []string{NVIDIA, Gemini, Vision} {
		p, limit, next := s.period(sv)
		u := Usage{Service: sv, Limit: limit, Per: "day", ResetsAt: next.UnixMilli(), Ready: s.Key(sv) != ""}
		if sv == Vision {
			u.Per = "month"
		}
		if sv != NVIDIA && s.Proxy() == nil {
			u.Ready = false
		}
		if err := s.DB.QueryRow(`SELECT COALESCE((SELECT count FROM service_usage WHERE service=? AND period=?), 0)`, sv, p).Scan(&u.Used); err != nil {
			return nil, err
		}
		s.mu.Lock()
		if t := s.blocked[sv]; s.now().Before(t) {
			u.RestUntil = t.UnixMilli()
		}
		u.Error = s.lastErr[sv]
		s.mu.Unlock()
		out = append(out, u)
	}
	return out, nil
}
