package idle

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	_ "time/tzdata" // the slim image has no zone files, and TZ says which to use
)

// Schedule is when background work may run, in the server's time zone. The
// zero value is any time.
type Schedule struct {
	Chosen bool    `json:"chosen"` // false: any time
	Days   [7]bool `json:"days"`   // from Sunday, as time.Weekday
	// From and To are minutes after midnight. To before From ends the next
	// day; the range belongs to the day it starts. To equal to From is 24 h.
	From int `json:"from"`
	To   int `json:"to"`
	// LetSleep: background work leaves resting drives alone (internal/power).
	LetSleep bool `json:"letSleep"`
}

// Rest reports whether background work must leave resting drives alone. Hours
// somebody chose for it are hours it may wake them in: a drive nobody uses at
// night would otherwise never be worked on.
func (s Schedule) Rest() bool { return s.LetSleep && !s.Chosen }

// Valid says what is wrong with s, or nil.
func (s Schedule) Valid() error {
	if s.From < 0 || s.From >= 24*60 || s.To < 0 || s.To >= 24*60 {
		return errors.New("times are from 00:00 to 23:59")
	}
	if s.Chosen && s.Days == ([7]bool{}) {
		return errors.New("choose at least one day")
	}
	return nil
}

// Next reports whether background work may run at now and, when it may not,
// when it next may (zero: never, no day is on).
func (s Schedule) Next(now time.Time) (open bool, next time.Time) {
	if !s.Chosen {
		return true, time.Time{}
	}
	y, m, d := now.Date()
	at := func(day, minute int) time.Time { return time.Date(y, m, day, 0, minute, 0, 0, now.Location()) }
	// From yesterday, whose range may reach into today.
	for i := -1; i <= 7; i++ {
		start := at(d+i, s.From)
		if !s.Days[at(d+i, 12*60).Weekday()] {
			continue
		}
		last := d + i
		if s.To <= s.From {
			last++
		}
		if !now.Before(start) {
			if now.Before(at(last, s.To)) {
				return true, time.Time{}
			}
			continue
		}
		return false, start
	}
	return false, time.Time{}
}

const scheduleKey = "schedule"

// Load reads the schedule kept in app_settings; none kept: any time.
func Load(db *sql.DB) (Schedule, error) {
	var v string
	s := Schedule{LetSleep: true, From: 60, To: 7 * 60, Days: [7]bool{true, true, true, true, true, true, true}}
	err := db.QueryRow(`SELECT value FROM app_settings WHERE key=?`, scheduleKey).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal([]byte(v), &s); err != nil {
		return s, fmt.Errorf("kept schedule: %w", err)
	}
	return s, nil
}

// Save keeps the schedule.
func Save(db *sql.DB, s Schedule) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	_, err = db.Exec(`INSERT INTO app_settings(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, scheduleKey, string(b))
	return err
}
