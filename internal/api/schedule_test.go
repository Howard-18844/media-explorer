package api

import (
	"testing"
	"time"
)

func TestUntilText(t *testing.T) {
	now := time.Date(2026, 3, 2, 0, 30, 0, 0, time.UTC)
	for want, next := range map[string]time.Time{"": {}, "01:00": now.Add(30 * time.Minute), "Tue 01:00": now.Add(24*time.Hour + 30*time.Minute)} {
		if got := untilText(now, next); got != want {
			t.Errorf("%v: %q, want %q", next, got, want)
		}
	}
}
