package api

import (
	"cmp"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/davidho/media-explorer/internal/recommend"
	"github.com/davidho/media-explorer/internal/works"
)

// ---- listening statistics ----

// ---- counting, from the position saves of the players ----

const (
	// Players save every 10 s while playing. A longer step than this is a
	// pause, a closed player or a save sent late, and counts for nothing.
	stepMax = 20 * time.Second
	// A position may move this much faster or slower than the clock and still
	// have been played, give or take stepSlack.
	fastest, slowest = 4, 0.5
	stepSlack        = 1000 // ms
	// How many files' last saves are kept.
	savesKept = 4096

	dayLayout = "2006-01-02"
)

type savedFile struct {
	uid       int64
	root, rel string
}

type savedAt struct{ pos, at int64 } // both in ms

// lastSaves is the last save of each file a user is playing.
type lastSaves struct {
	mu sync.Mutex
	m  map[savedFile]savedAt
}

// step keeps a save and answers how long was played since the one before it:
// the time on the clock, or 0 when the position did not go along with it.
func (l *lastSaves) step(k savedFile, pos, at int64) int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	prev, ok := l.m[k]
	if ok && at <= prev.at {
		return 0 // older than what is known
	}
	if l.m == nil {
		l.m = map[savedFile]savedAt{}
	}
	if !ok && len(l.m) >= savesKept {
		// Those too old to count from go; all of them if that is none.
		maps.DeleteFunc(l.m, func(_ savedFile, v savedAt) bool { return at-v.at > stepMax.Milliseconds() })
		if len(l.m) >= savesKept {
			clear(l.m)
		}
	}
	l.m[k] = savedAt{pos, at}
	clock, moved := at-prev.at, pos-prev.pos
	if !ok || clock > stepMax.Milliseconds() || moved <= 0 ||
		float64(moved) < slowest*float64(clock)-stepSlack || moved > fastest*clock+stepSlack {
		return 0
	}
	return clock
}

// countListened adds what was played up to a save reached at (ms) to the day,
// by the server's clock; a step over midnight is shared between the two.
func (s *server) countListened(uid int64, root, rel string, pos, at int64) error {
	ms := s.heard.step(savedFile{uid, root, rel}, pos, at)
	if ms == 0 {
		return nil
	}
	end := time.UnixMilli(at)
	y, m, d := end.Date()
	after := min(ms, at-time.Date(y, m, d, 0, 0, 0, 0, end.Location()).UnixMilli())
	for _, p := range []struct {
		day time.Time
		ms  int64
	}{{end, after}, {time.UnixMilli(at - ms), ms - after}} {
		if p.ms <= 0 {
			continue
		}
		if _, err := s.Store.DB.Exec(`INSERT INTO listened(user_id, day, root, rel, ms) VALUES(?,?,?,?,?)
			ON CONFLICT(user_id, day, root, rel) DO UPDATE SET ms=ms+excluded.ms`, uid, p.day.Format(dayLayout), root, rel, p.ms); err != nil {
			return err
		}
	}
	return nil
}

// ---- the page ----

const (
	statsTop      = 10
	statsUnplayed = 12
)

type statsBar struct {
	At string `json:"at"` // a day (2006-01-02) or a month (2006-01)
	Ms int64  `json:"ms"`
}

type statsName struct {
	Name string `json:"name"`
	Ms   int64  `json:"ms"`
}

type statsWork struct {
	Entry Entry `json:"entry"`
	Ms    int64 `json:"ms"`
}

type statsAnswer struct {
	Range    string      `json:"range"`
	Since    string      `json:"since"` // the first day with counted hours; "": none yet
	TotalMs  int64       `json:"totalMs"`
	Bars     []statsBar  `json:"bars"`
	Works    int         `json:"works"`
	Files    int         `json:"files"`
	Streak   int         `json:"streak"` // days in a row
	Voices   []statsName `json:"voices"`
	Circles  []statsName `json:"circles"`
	Tags     []statsName `json:"tags"`
	Top      []statsWork `json:"top"`
	Unplayed struct {
		Count int     `json:"count"`
		Works []Entry `json:"works"`
	} `json:"unplayed"`
}

// statsDays is today as the page sees it (zone: minutes east of UTC), and no
// earlier than the server's own day, which the hours are kept by.
func statsDays(now time.Time, zone string) (time.Time, bool) {
	today, _ := time.Parse(dayLayout, now.Format(dayLayout))
	if zone == "" {
		return today, true
	}
	n, err := strconv.Atoi(zone)
	if err != nil || n < -14*60 || n > 14*60 {
		return today, false
	}
	theirs, _ := time.Parse(dayLayout, now.UTC().Add(time.Duration(n)*time.Minute).Format(dayLayout))
	if theirs.After(today) {
		return theirs, true
	}
	return today, true
}

// longestStreak is the most days in a row among days.
func longestStreak(days map[string]bool) int {
	best, run := 0, 0
	var next string
	for _, d := range slices.Sorted(maps.Keys(days)) {
		if d != next {
			run = 0
		}
		run++
		best = max(best, run)
		t, _ := time.Parse(dayLayout, d)
		next = t.AddDate(0, 0, 1).Format(dayLayout)
	}
	return best
}

func topNames(m map[string]int64) []statsName {
	out := make([]statsName, 0, len(m))
	for n, ms := range m {
		out = append(out, statsName{n, ms})
	}
	slices.SortFunc(out, func(a, b statsName) int {
		return cmp.Or(cmp.Compare(b.Ms, a.Ms), strings.Compare(a.Name, b.Name))
	})
	return out[:min(len(out), statsTop)]
}

func (s *server) stats(w http.ResponseWriter, r *http.Request) {
	out := statsAnswer{Range: cmp.Or(r.URL.Query().Get("range"), "week"), Bars: []statsBar{}, Top: []statsWork{}}
	end, ok := statsDays(time.Now(), r.URL.Query().Get("zone"))
	if !ok {
		writeErr(w, http.StatusBadRequest, "zone must be minutes from UTC")
		return
	}
	var from time.Time // zero: everything
	monthly := false
	switch out.Range {
	case "week":
		from = end.AddDate(0, 0, -6)
	case "month":
		from = end.AddDate(0, 0, -29)
	case "year":
		from, monthly = time.Date(end.Year(), end.Month()-11, 1, 0, 0, 0, 0, time.UTC), true
	case "all":
		monthly = true
	default:
		writeErr(w, http.StatusBadRequest, "range must be week, month, year or all")
		return
	}
	if err := s.fillStats(&out, userID(r), from, end, monthly); err != nil {
		internalErr(w, "statistics", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) fillStats(out *statsAnswer, uid int64, from, end time.Time, monthly bool) error {
	sh, err := s.loadOwned(uid)
	if err != nil {
		return err
	}
	block, err := s.blocked(uid)
	if err != nil {
		return err
	}
	first, last := "", end.Format(dayLayout)
	if !from.IsZero() {
		first = from.Format(dayLayout)
	}
	rows, err := s.Store.DB.Query(`SELECT l.day, l.root, l.rel, l.ms FROM listened l WHERE l.user_id=?`+s.onlySeen("l"), uid)
	if err != nil {
		return err
	}
	defer rows.Close()
	heard := map[string]bool{} // works played at any time
	bars := map[string]int64{}
	days := map[string]bool{}
	files := map[works.Key]bool{}
	ofWork := map[string]int64{}
	ofCopy := map[string]map[works.Key]int64{}
	for rows.Next() {
		var day, root, rel string
		var ms int64
		if err := rows.Scan(&day, &root, &rel, &ms); err != nil {
			return err
		}
		// The work the file is in, and which copy of it.
		key, copyRel := "", rel
		for {
			if k, ok := sh.byPath[pathKey(root, copyRel)]; ok {
				key = k
				break
			}
			i := strings.LastIndexByte(copyRel, '/')
			if i < 0 {
				break
			}
			copyRel = copyRel[:i]
		}
		if block.has(root, rel) || key != "" && sh.works[sh.at[key]].Blocked {
			continue
		}
		if key != "" {
			heard[key] = true
		}
		if out.Since == "" || day < out.Since {
			out.Since = day
		}
		if day < first || day > last {
			continue
		}
		out.TotalMs += ms
		days[day] = true
		files[works.Key{Root: root, Rel: rel}] = true
		if monthly {
			bars[day[:7]] += ms
		} else {
			bars[day] += ms
		}
		if key != "" {
			ofWork[key] += ms
			if ofCopy[key] == nil {
				ofCopy[key] = map[works.Key]int64{}
			}
			ofCopy[key][works.Key{Root: root, Rel: copyRel}] += ms
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	out.Files, out.Works, out.Streak = len(files), len(ofWork), longestStreak(days)

	// One bar for every day or month, the empty ones too.
	if from.IsZero() {
		from = end
		if t, err := time.Parse(dayLayout, out.Since); err == nil && t.Before(end) {
			from = t
		}
	}
	layout, step := dayLayout, func(t time.Time) time.Time { return t.AddDate(0, 0, 1) }
	if monthly {
		from = time.Date(from.Year(), from.Month(), 1, 0, 0, 0, 0, time.UTC)
		layout, step = "2006-01", func(t time.Time) time.Time { return t.AddDate(0, 1, 0) }
	}
	for t := from; !t.After(end); t = step(t) {
		at := t.Format(layout)
		out.Bars = append(out.Bars, statsBar{at, bars[at]})
	}

	voices, circles, tags := map[string]int64{}, map[string]int64{}, map[string]int64{}
	for key, ms := range ofWork {
		w := sh.works[sh.at[key]]
		for _, n := range w.Voices {
			voices[n] += ms
		}
		for _, n := range w.Tags {
			tags[n] += ms
		}
		if w.Circle != "" {
			circles[w.Circle] += ms
		}
	}
	out.Voices, out.Circles, out.Tags = topNames(voices), topNames(circles), topNames(tags)

	// The most played works, each as the copy that was played most.
	top := slices.SortedFunc(maps.Keys(ofWork), func(a, b string) int {
		return cmp.Or(cmp.Compare(ofWork[b], ofWork[a]), strings.Compare(a, b))
	})
	top = top[:min(len(top), statsTop)]
	var keys []works.Key
	for _, key := range top {
		var best works.Key
		for k, ms := range ofCopy[key] {
			if b := ofCopy[key][best]; ms > b || ms == b && pathKey(k.Root, k.Rel) < pathKey(best.Root, best.Rel) {
				best = k
			}
		}
		keys = append(keys, best)
	}

	never := slices.DeleteFunc(slices.Clone(sh.works), func(w recommend.Work) bool {
		return w.Blocked || w.Played || w.Finished || heard[w.Key]
	})
	out.Unplayed.Count = len(never)
	var drawn []works.Key
	for i := range min(len(never), statsUnplayed) {
		j := i + surpriseIntn(len(never)-i)
		never[i], never[j] = never[j], never[i]
		drawn = append(drawn, sh.copies[never[i].Key][0].Key)
	}

	entries, err := s.entriesOf(uid, append(slices.Clone(keys), drawn...))
	if err != nil {
		return err
	}
	for i, k := range keys {
		if e, ok := entries[k]; ok {
			out.Top = append(out.Top, statsWork{e, ofWork[top[i]]})
		}
	}
	out.Unplayed.Works = []Entry{}
	for _, k := range drawn {
		if e, ok := entries[k]; ok {
			out.Unplayed.Works = append(out.Unplayed.Works, e)
		}
	}
	return nil
}
