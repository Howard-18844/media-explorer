package idle

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/davidho/media-explorer/internal/db"
)

func TestScheduleNext(t *testing.T) {
	at := func(day, h, m int) time.Time { return time.Date(2026, 3, day, h, m, 0, 0, time.UTC) } // 2 March 2026 is a Monday
	mon := [7]bool{time.Monday: true}
	all := [7]bool{true, true, true, true, true, true, true}
	for _, c := range []struct {
		name string
		s    Schedule
		now  time.Time
		open bool
		next time.Time
	}{
		{"any time", Schedule{}, at(3, 12, 0), true, time.Time{}},
		{"inside", Schedule{Chosen: true, Days: mon, From: 60, To: 420}, at(2, 1, 0), true, time.Time{}},
		{"end is out", Schedule{Chosen: true, Days: mon, From: 60, To: 420}, at(2, 7, 0), false, at(9, 1, 0)},
		{"later today", Schedule{Chosen: true, Days: mon, From: 60, To: 420}, at(2, 0, 30), false, at(2, 1, 0)},
		{"past midnight belongs to the day it began", Schedule{Chosen: true, Days: mon, From: 23 * 60, To: 360}, at(3, 5, 0), true, time.Time{}},
		{"and not to the next", Schedule{Chosen: true, Days: mon, From: 23 * 60, To: 360}, at(2, 5, 0), false, at(2, 23, 0)},
		{"same time: a whole day", Schedule{Chosen: true, Days: mon, From: 600, To: 600}, at(3, 9, 59), true, time.Time{}},
		{"no day", Schedule{Chosen: true, From: 60, To: 420}, at(2, 2, 0), false, time.Time{}},
		{"every day, after", Schedule{Chosen: true, Days: all, From: 60, To: 420}, at(2, 8, 0), false, at(3, 1, 0)},
	} {
		open, next := c.s.Next(c.now)
		if open != c.open || !next.Equal(c.next) {
			t.Errorf("%s: %v %v, want %v %v", c.name, open, next, c.open, c.next)
		}
	}
	if (Schedule{Chosen: true}).Valid() == nil || (Schedule{From: 1440}).Valid() == nil || (Schedule{}).Valid() != nil {
		t.Error("Valid")
	}
}

func TestScheduleHoldsGate(t *testing.T) {
	g := New(0)
	g.clock = func() time.Time { return time.Date(2026, 3, 2, 12, 0, 0, 0, time.UTC) }
	g.SetSchedule(Schedule{Chosen: true, Days: [7]bool{time.Monday: true}, From: 780, To: 800})
	if g.Left() != time.Hour || !g.Busy() || g.Using() != 0 {
		t.Fatalf("left %v", g.Left())
	}
	g.SetSchedule(Schedule{})
	if g.Busy() {
		t.Fatal("any time holds nothing back")
	}
}

func TestScheduleKept(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "me.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	s, err := Load(d)
	if err != nil || s.Chosen {
		t.Fatalf("first: %+v %v", s, err)
	}
	s.Chosen, s.From = true, 90
	if err := Save(d, s); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(d); err != nil || got != s {
		t.Fatalf("kept: %+v %v", got, err)
	}
}

func TestRest_ChosenTimesMayWakeDrives(t *testing.T) {
	for _, c := range []struct{ sleep, chosen, want bool }{{true, false, true}, {true, true, false}, {false, false, false}} {
		if got := (Schedule{LetSleep: c.sleep, Chosen: c.chosen}).Rest(); got != c.want {
			t.Errorf("LetSleep %v, Chosen %v: %v", c.sleep, c.chosen, got)
		}
	}
}
