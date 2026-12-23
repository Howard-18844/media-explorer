// Package recommend orders the works somebody owns by how much they would
// like them. It only computes: what it is told comes from the caller.
package recommend

import (
	"hash/fnv"
	"io"
	"math"
	"slices"
	"strconv"
	"time"
)

// Term kinds, as metadata spells them.
const (
	Voice  = "actor"
	Tag    = "tag"
	Circle = "maker"
	Series = "series"
)

// Term is a name works share.
type Term struct{ Kind, Name string }

// Work is an owned work and what the user has done with it.
type Work struct {
	Key, Code, Circle    string // Key is unique: copies of a work are one Work
	Voices, Tags, Series []string
	Rating               float64 // DLsite's, 0 to 5
	Released             string  // YYYY-MM-DD
	Added                int64   // ms
	PlayMs               int64

	Favourite, Finished, Blocked bool
	Played                       bool
	Stars, Replays               int
}

// Terms lists the names of w that carry taste.
func (w Work) Terms() []Term {
	out := make([]Term, 0, len(w.Voices)+len(w.Tags)+len(w.Series)+1)
	for _, n := range w.Voices {
		out = append(out, Term{Voice, n})
	}
	for _, n := range w.Tags {
		out = append(out, Term{Tag, n})
	}
	if w.Circle != "" {
		out = append(out, Term{Circle, w.Circle})
	}
	for _, n := range w.Series {
		out = append(out, Term{Series, n})
	}
	return out
}

// signal is how much the user's doings with w say they like it.
func (w Work) signal() (s float64) {
	if w.Favourite {
		s += 4
	}
	switch w.Stars {
	case 5:
		s += 5
	case 4:
		s += 3
	case 2:
		s -= 3
	case 1:
		s -= 5
	}
	s += min(1.5*float64(w.Replays), 4)
	if w.Finished {
		s += 0.5
	}
	return s
}

// Open reports whether w may still be offered.
func (w Work) Open() bool {
	return !w.Finished && !w.Blocked && (w.Stars == 0 || w.Stars > 2)
}

// Taste is what a user likes: Own from what they did, All also counting how
// much of each name the library holds.
type Taste struct{ Own, All map[Term]float64 }

// Learn works out the taste from every work, offered or not. extra is what the
// user said about picks.
func Learn(list []Work, extra map[Term]float64) Taste {
	t := Taste{map[Term]float64{}, map[Term]float64{}}
	owned := map[Term]int{}
	for _, w := range list {
		s := w.signal()
		for _, x := range w.Terms() {
			owned[x]++
			if s != 0 {
				t.Own[x] += s
			}
		}
	}
	for x, v := range extra {
		t.Own[x] += v
	}
	for x, n := range owned {
		t.All[x] = t.Own[x] + math.Log2(1+float64(n))*0.3
	}
	return t
}

var kindWeight = map[string]float64{Voice: 1, Tag: 0.8, Circle: 0.9, Series: 0.6}

// Why is the reason a work is offered: a name the user likes, or "rating",
// "new" or "library" with the name most of the library shares.
type Why struct {
	Kind string `json:"kind"`
	Name string `json:"name,omitempty"`
}

// Pick is a work and why it is offered.
type Pick struct {
	Work  *Work
	Score float64
	Why   Why
}

// Seed makes the order of equal works: the same all day for one user.
type Seed struct {
	User int64
	Day  time.Time
}

func (s Seed) hash(key string) uint64 {
	h := fnv.New64a()
	io.WriteString(h, key+"\x00"+strconv.FormatInt(s.User, 10)+"\x00"+s.Day.Format(time.DateOnly))
	// Stirred: FNV alone keeps names that differ at the end in the same order.
	x := h.Sum64()
	x = (x ^ x>>30) * 0xbf58476d1ce4e5b9
	x = (x ^ x>>27) * 0x94d049bb133111eb
	return x ^ x>>31
}

// newness is 1 for a work out today, 0 for one a year old or older.
func newness(w *Work, day time.Time) float64 {
	d, err := time.Parse(time.DateOnly, w.Released)
	if err != nil {
		if w.Added == 0 {
			return 0
		}
		d = time.UnixMilli(w.Added)
	}
	today := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
	return max(0, min(1, 1-today.Sub(d).Hours()/24/365))
}

func score(w *Work, t Taste, day time.Time) (float64, Why) {
	var sum, count [4]float64
	var best Term
	var bestOwn, bestAll float64
	var common Term
	var commonAll float64
	for _, x := range w.Terms() {
		i := slices.Index(kinds[:], x.Kind)
		v := t.All[x]
		sum[i] += v
		count[i]++
		k := kindWeight[x.Kind]
		if t.Own[x] > 0 && v*k > bestAll {
			best, bestOwn, bestAll = x, t.Own[x], v*k
		}
		if v*k > commonAll {
			common, commonAll = x, v*k
		}
	}
	total := w.Rating*0.3 + newness(w, day)*0.1
	for i, n := range count {
		if n > 0 {
			total += kindWeight[kinds[i]] * sum[i] / math.Sqrt(n)
		}
	}
	why := Why{"library", common.Name}
	switch {
	case bestOwn > 0:
		why = Why{best.Kind, best.Name}
	case w.Rating >= 4:
		why = Why{Kind: "rating"}
	case newness(w, day) > 0.75:
		why = Why{Kind: "new"}
	}
	return total, why
}

var kinds = [4]string{Voice, Tag, Circle, Series}

// Rank orders the open works of list, best first.
func Rank(list []Work, t Taste, seed Seed) []Pick {
	type row struct {
		Pick
		tie uint64
	}
	rows := make([]row, 0, len(list))
	for i := range list {
		w := &list[i]
		if !w.Open() {
			continue
		}
		s, why := score(w, t, seed.Day)
		rows = append(rows, row{Pick{w, s, why}, seed.hash(w.Key)})
	}
	slices.SortFunc(rows, func(a, b row) int {
		switch {
		case a.Score > b.Score:
			return -1
		case a.Score < b.Score:
			return 1
		case a.tie < b.tie:
			return -1
		case a.tie > b.tie:
			return 1
		}
		return 0
	})
	out := make([]Pick, len(rows))
	for i, r := range rows {
		out[i] = r.Pick
	}
	return out
}

const (
	window    = 20
	perCircle = 2
)

// Vary takes up to n of picks, keeping at most two of one circle in any twenty
// in a row. A work held back comes as soon as it fits; when nothing fits, the
// best left is taken, so a library of one circle still fills a row.
func Vary(picks []Pick, n int) []Pick {
	out := make([]Pick, 0, min(n, len(picks)))
	in := map[string]int{} // circle -> how many of it the last window holds
	var held []Pick
	fits := func(p Pick) bool { return p.Work.Circle == "" || in[p.Work.Circle] < perCircle }
	add := func(p Pick) {
		out = append(out, p)
		in[p.Work.Circle]++
		if len(out) >= window {
			in[out[len(out)-window].Work.Circle]--
		}
	}
	next := 0
	for len(out) < n {
		if i := slices.IndexFunc(held, fits); i >= 0 {
			add(held[i])
			held = slices.Delete(held, i, i+1)
			continue
		}
		if next < len(picks) {
			if p := picks[next]; fits(p) {
				add(p)
			} else {
				held = append(held, p)
			}
			next++
			continue
		}
		if len(held) == 0 {
			break
		}
		add(held[0])
		held = held[1:]
	}
	return out
}
