package services

import (
	"errors"
	"net/url"
	"path/filepath"
	"testing"
	"time"

	"github.com/davidho/media-explorer/internal/db"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	s := &Store{DB: d}
	if err := s.Load(); err != nil {
		t.Fatal(err)
	}
	return s
}

func ptr[T any](v T) *T { return &v }

func TestSpend_StopsAtTheLimit(t *testing.T) {
	s := newStore(t)
	now := time.Date(2026, 12, 31, 23, 0, 0, 0, pacific)
	s.Now = func() time.Time { return now }
	if err := s.Spend(Vision); !errors.Is(err, ErrNoKey) {
		t.Fatalf("no key: %v", err)
	}
	if err := s.Save(Change{VisionKey: ptr("k"), VisionMonthly: ptr(3)}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := s.Spend(Vision); err != nil {
			t.Fatalf("request %d: %v", i+1, err)
		}
	}
	if err := s.Spend(Vision); !errors.Is(err, ErrLimit) {
		t.Fatalf("past the limit: %v", err)
	}
	// A new month in Pacific time starts again.
	now = now.Add(2 * time.Hour)
	if err := s.Spend(Vision); err != nil {
		t.Fatalf("new month: %v", err)
	}
	if err := s.Save(Change{VisionMonthly: ptr(MaxVisionMonth + 1)}); err == nil {
		t.Fatal("a limit past the free allowance was taken")
	}
}

func TestSpend_RestAfterTooMany(t *testing.T) {
	s := newStore(t)
	now := time.Date(2026, 6, 1, 10, 0, 0, 0, pacific)
	s.Now = func() time.Time { return now }
	s.Save(Change{GeminiKey: ptr("k")})
	s.Rest(Gemini, "too many")
	if err := s.Spend(Gemini); !errors.Is(err, ErrLimit) {
		t.Fatalf("while resting: %v", err)
	}
	now = now.Add(15 * time.Hour) // the next day
	if err := s.Spend(Gemini); err != nil {
		t.Fatalf("next day: %v", err)
	}
	u, err := s.Usages()
	if err != nil || u[1].Service != Gemini || u[1].Used != 1 || u[1].Ready {
		t.Fatalf("usage %+v %v (not ready: no proxy)", u, err)
	}
}

func TestProxy(t *testing.T) {
	s := newStore(t)
	env, _ := url.Parse("http://env:1")
	s.EnvProxy = env
	if s.Proxy() != env {
		t.Fatal("the server's proxy is not used while none is set")
	}
	if err := s.Save(Change{ProxyHost: ptr("203.0.113.5"), ProxyPort: ptr(8080), ProxyUser: ptr("me"), ProxyPassword: ptr("p@ss word")}); err != nil {
		t.Fatal(err)
	}
	p := s.Proxy()
	if p.String() != "http://me:p%40ss%20word@203.0.113.5:8080" {
		t.Fatalf("proxy %s", p)
	}
	for _, bad := range []Change{{ProxyHost: ptr("a/b")}, {ProxyPort: ptr(70000)}, {ProxyHost: ptr("ftp://x")}, {NVIDIAVisionModel: ptr("a b")}} {
		if err := s.Save(bad); err == nil {
			t.Errorf("%+v taken", bad)
		}
	}
	// Saved and loaded again, the password stays.
	s2 := &Store{DB: s.DB}
	if err := s2.Load(); err != nil || s2.Get().ProxyPassword != "p@ss word" {
		t.Fatalf("reloaded: %v", err)
	}
	s.Save(Change{ProxyHost: ptr("")})
	if s.Proxy() != env {
		t.Fatal("removed proxy")
	}
}
