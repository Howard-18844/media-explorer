package api

import (
	"fmt"
	"slices"
	"strconv"
	"testing"
	"time"
)

func TestStats_Steps(t *testing.T) {
	k := savedFile{1, "media", "a.mp3"}
	for name, c := range map[string]struct{ clock, moved, want int64 }{
		"playing":           {10_000, 10_000, 10_000},
		"twice as fast":     {10_000, 20_000, 10_000},
		"four times":        {10_000, 40_000, 10_000},
		"half speed":        {10_000, 5_000, 10_000},
		"jump ahead":        {10_000, 600_000, 0},
		"jump back":         {10_000, -5_000, 0},
		"paused":            {10_000, 0, 0},
		"mostly paused":     {18_000, 2_000, 0},
		"long gap":          {60_000, 60_000, 0},
		"sent out of order": {-5_000, 10_000, 0},
	} {
		var l lastSaves
		if got := l.step(k, 100_000, 1_000_000); got != 0 {
			t.Fatal("the first save counted", got)
		}
		if got := l.step(k, 100_000+c.moved, 1_000_000+c.clock); got != c.want {
			t.Error(name, got, "want", c.want)
		}
	}
	// Each user and file on its own, and no more of them than savesKept.
	var l lastSaves
	l.step(k, 0, 1000)
	if got := l.step(savedFile{2, "media", "a.mp3"}, 10_000, 11_000); got != 0 {
		t.Fatal("another user's save", got)
	}
	for i := range savesKept * 2 {
		l.step(savedFile{1, "media", strconv.Itoa(i)}, 0, 2000)
	}
	if len(l.m) > savesKept {
		t.Fatal(len(l.m))
	}
}

// save sends a position reached at a time.
func (c *client) save(t *testing.T, path string, pos int64, at time.Time) {
	t.Helper()
	body := fmt.Sprintf(`{"path":%q,"positionMs":%d,"durationMs":3600000,"at":%d}`, path, pos, at.UnixMilli())
	if code, b := c.body("PUT", "/api/progress", body); code != 204 {
		t.Fatal(code, b)
	}
}

// play saves like a player that runs for n times 10 seconds from from.
func (c *client) play(t *testing.T, path string, from time.Time, n int) {
	t.Helper()
	for i := range n + 1 {
		c.save(t, path, int64(60_000+i*10_000), from.Add(time.Duration(i)*10*time.Second))
	}
}

func (c *client) stats(t *testing.T, q string) statsAnswer {
	t.Helper()
	var out statsAnswer
	if code := c.getJSON("/api/stats?"+q, &out); code != 200 {
		t.Fatal(q, code)
	}
	return out
}

func named(list []statsName) []string {
	out := []string{}
	for _, n := range list {
		out = append(out, fmt.Sprintf("%s=%d", n.Name, n.Ms/1000))
	}
	return out
}

func TestStats_CountedAndShown(t *testing.T) {
	e := newEnv(t)
	for _, d := range []string{"A", "B", "C"} {
		e.add(d, "dir", 0, 1, false, "")
		e.add(d+"/1.mp3", "audio", 1, 1, false, "")
		e.add(d+"/2.mp3", "audio", 1, 1, false, "")
	}
	e.add("loose.mp3", "audio", 1, 1, false, "")
	e.work("A", "RJ01000001", "One", "actor:Ann", "maker:Circle", "tag:Ears=耳")
	e.work("B", "RJ01000002", "Two", "actor:Ann", "actor:Bea", "tag:Rain")
	e.work("C", "RJ01000003", "Three", "actor:Cat")
	c := e.login()

	got := c.stats(t, "")
	if got.Range != "week" || got.TotalMs != 0 || got.Since != "" || len(got.Bars) != 7 || got.Unplayed.Count != 3 || len(got.Unplayed.Works) != 3 {
		t.Fatalf("%+v", got)
	}

	now := time.Now()
	noon := time.Date(now.Year(), now.Month(), now.Day(), 12, 0, 0, 0, now.Location()).AddDate(0, 0, -1)
	c.play(t, "media/A/1.mp3", noon.AddDate(0, 0, -1), 6) // two days ago, 60 s
	c.play(t, "media/A/2.mp3", noon, 3)                   // yesterday, 30 s
	c.play(t, "media/B/1.mp3", noon.Add(time.Hour), 2)    // 20 s
	c.play(t, "media/loose.mp3", noon.Add(2*time.Hour), 1)
	c.play(t, "media/B/2.mp3", noon.AddDate(0, 0, -20), 4)  // 40 s, not this week
	c.play(t, "media/B/2.mp3", noon.AddDate(0, 0, -400), 5) // older than what is known: nothing

	got = c.stats(t, "range=week")
	if got.TotalMs != 120_000 || got.Works != 2 || got.Files != 4 || got.Streak != 2 {
		t.Fatalf("%+v", got)
	}
	if s := fmt.Sprint(named(got.Voices), named(got.Circles), named(got.Tags)); s != "[Ann=110 Bea=20] [Circle=90] [耳=90 Rain=20]" {
		t.Fatal(s)
	}
	if len(got.Top) != 2 || got.Top[0].Entry.Path != "media/A" || got.Top[0].Ms != 90_000 || got.Top[1].Entry.Path != "media/B" {
		t.Fatalf("%+v", got.Top)
	}
	if got.Unplayed.Count != 1 || got.Unplayed.Works[0].Path != "media/C" {
		t.Fatalf("%+v", got.Unplayed)
	}
	if got.Since != noon.AddDate(0, 0, -20).Format(dayLayout) || got.Bars[len(got.Bars)-2] != (statsBar{noon.Format(dayLayout), 60_000}) {
		t.Fatal(got.Since, got.Bars)
	}
	if m := c.stats(t, "range=month"); m.TotalMs != 160_000 || len(m.Bars) != 30 {
		t.Fatal(m.TotalMs, len(m.Bars))
	}
	if y := c.stats(t, "range=year"); y.TotalMs != 160_000 || len(y.Bars) != 12 {
		t.Fatal(y.TotalMs, y.Bars)
	}
	if a := c.stats(t, "range=all"); a.TotalMs != 160_000 || len(a.Bars) < 1 || len(a.Bars) > 2 {
		t.Fatal(a.TotalMs, a.Bars)
	}
	for _, q := range []string{"range=day", "zone=x", "zone=900"} {
		if code, _ := c.body("GET", "/api/stats?"+q, ""); code != 400 {
			t.Fatal(q, code)
		}
	}

	// Another account has its own.
	other := e.user("other")
	if o := other.stats(t, "range=all"); o.TotalMs != 0 || o.Unplayed.Count != 3 {
		t.Fatalf("%+v", o)
	}

	// Blocked works are left out everywhere.
	if code, b := c.body("PUT", "/api/blocked", `{"tag":"Rain","blocked":true}`); code != 200 {
		t.Fatal(code, b)
	}
	got = c.stats(t, "range=week")
	if got.TotalMs != 100_000 || got.Works != 1 || got.Files != 3 || fmt.Sprint(named(got.Voices)) != "[Ann=90]" {
		t.Fatalf("%+v", got)
	}

	// Clearing the history clears the hours, of this account alone.
	other.play(t, "media/C/1.mp3", noon, 1)
	if code, _ := c.body("DELETE", "/api/history", ""); code != 204 {
		t.Fatal(code)
	}
	if got = c.stats(t, "range=all"); got.TotalMs != 0 || got.Since != "" {
		t.Fatalf("%+v", got)
	}
	if o := other.stats(t, "range=all"); o.TotalMs != 10_000 {
		t.Fatal(o.TotalMs)
	}
}

func TestStats_TwoDevicesMidnightAndSavesWithoutAt(t *testing.T) {
	e := newEnv(t)
	e.add("a.mp3", "audio", 1, 1, false, "")
	e.add("b.mp3", "audio", 1, 1, false, "")
	c := e.login()
	now := time.Now()
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, -1)

	// 15 s before midnight to 15 s after.
	c.play(t, "media/a.mp3", midnight.Add(-15*time.Second), 3)
	var days []string
	for _, d := range []time.Time{midnight.Add(-time.Hour), midnight} {
		var ms int64
		if err := e.db.QueryRow(`SELECT ms FROM listened WHERE day=?`, d.Format(dayLayout)).Scan(&ms); err != nil {
			t.Fatal(err)
		}
		days = append(days, strconv.FormatInt(ms, 10))
	}
	if !slices.Equal(days, []string{"15000", "15000"}) {
		t.Fatal(days)
	}

	// Two devices on one file, far apart in it: never more than the clock.
	at := midnight.Add(time.Hour)
	for i := range 6 {
		c.save(t, "media/b.mp3", int64(100_000+i*10_000), at.Add(time.Duration(i)*10*time.Second))
		c.save(t, "media/b.mp3", int64(900_000+i*10_000), at.Add(time.Duration(i)*10*time.Second+3*time.Second))
	}
	var ms int64
	if err := e.db.QueryRow(`SELECT COALESCE(SUM(ms),0) FROM listened WHERE rel='b.mp3'`).Scan(&ms); err != nil || ms > 53_000 {
		t.Fatal(ms, err)
	}

	// Saves that say no time are counted by the server's clock.
	e.db.Exec(`DELETE FROM listened`)
	for _, pos := range []string{"20000", "20100"} {
		if code, b := c.body("PUT", "/api/progress", `{"path":"media/b.mp3","positionMs":`+pos+`,"durationMs":3600000}`); code != 204 {
			t.Fatal(code, b)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err := e.db.QueryRow(`SELECT COALESCE(SUM(ms),0) FROM listened`).Scan(&ms); err != nil || ms < 90 || ms > 2000 {
		t.Fatal(ms, err)
	}
}

func TestStats_LimitedAccount(t *testing.T) {
	l := newLimited(t)
	day := time.Now().Format(dayLayout)
	for _, rel := range []string{"Both/Kids/Work/a.mp4", secret + "/W/" + secret + ".mp3", "Both/" + secret + "/" + secret + ".mp4"} {
		l.exec(`INSERT INTO listened(user_id,day,root,rel,ms) VALUES(?,?,'media',?,1000)`, l.kidID, day, rel)
	}
	got := l.kid.stats(t, "range=all")
	if got.TotalMs != 1000 || got.Files != 1 || got.Works != 1 || got.Unplayed.Count != 0 || len(got.Top) != 1 {
		t.Fatalf("%+v", got)
	}
	if s := fmt.Sprint(named(got.Voices), named(got.Circles), named(got.Tags)); s != "[Someone=1] [Circle=1] [Common=1]" {
		t.Fatal(s)
	}
}
