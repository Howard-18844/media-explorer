package api

import (
	"net/http"
	"time"

	"github.com/davidho/media-explorer/internal/idle"
	"github.com/davidho/media-explorer/internal/jobs"
)

// When background work runs. Everybody may see it, an admin changes it.

func (s *server) registerSchedule(in *http.ServeMux) {
	in.HandleFunc("GET /api/schedule", s.getSchedule)
	in.Handle("PUT /api/schedule", s.Auth.RequireAdmin(http.HandlerFunc(s.putSchedule)))
}

type scheduleAnswer struct {
	idle.Schedule
	Zone string `json:"zone"` // the server's time zone, "HKT (UTC+08:00)"
	// What runs now: "closed" (waiting for Until), "busy" (someone is using
	// the app), "working" or "done".
	Now   string `json:"now"`
	Until string `json:"until,omitempty"` // "01:00", "Mon 01:00"
	Left  int    `json:"left"`
}

func zoneName(t time.Time) string { return t.Format("MST (UTC-07:00)") }

// untilText says when next is, as seen at now.
func untilText(now, next time.Time) string {
	switch y, m, d := now.Date(); {
	case next.IsZero():
		return ""
	case next.Before(time.Date(y, m, d+1, 0, 0, 0, 0, now.Location())):
		return next.Format("15:04")
	}
	return next.Format("Mon 15:04")
}

// waiting is how much background work there is.
func (s *server) waiting() (int, error) {
	var n int
	if err := s.Store.DB.QueryRow(`SELECT COUNT(*) FROM jobs WHERE state IN ('queued','running') AND priority<=?`,
		jobs.PrioBackground).Scan(&n); err != nil {
		return 0, err
	}
	if s.Meta != nil {
		st, err := s.Meta.Status()
		if err != nil {
			return 0, err
		}
		n += st.Waiting
	}
	return n, nil
}

func (s *server) getSchedule(w http.ResponseWriter, r *http.Request) {
	sch, err := idle.Load(s.Store.DB)
	var left int
	if err == nil {
		left, err = s.waiting()
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	now := time.Now()
	a := scheduleAnswer{Schedule: sch, Zone: zoneName(now), Now: "done", Left: left}
	switch open, next := sch.Next(now); {
	case !open:
		a.Now, a.Until = "closed", untilText(now, next)
	case left > 0 && s.Idle.Using() > 0:
		a.Now = "busy"
	case left > 0:
		a.Now = "working"
	}
	writeJSON(w, http.StatusOK, a)
}

func (s *server) putSchedule(w http.ResponseWriter, r *http.Request) {
	var sch idle.Schedule
	if !decodeBody(w, r, &sch, true) {
		return
	}
	if err := sch.Valid(); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := idle.Save(s.Store.DB, sch); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	s.Idle.SetSchedule(sch)
	s.getSchedule(w, r)
}
