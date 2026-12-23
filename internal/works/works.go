// Package works answers questions about the looked-up works of the library as
// a whole: how long each plays, which language editions belong together, and
// which works are alike.
package works

import (
	"database/sql"
	"encoding/json"
	"math"
	"path"
	"sort"
	"strings"

	"github.com/davidho/media-explorer/internal/metadata"
)

// Key is a file or folder of the index.
type Key struct{ Root, Rel string }

// media matches the files (aliased f) that play: no cover clips, nothing
// hidden. The first two terms are spelled like the index files_lengths.
const media = `f.is_dir=0 AND f.kind IN ('audio','video')
	AND (f.name NOT LIKE 'cover.%' OR f.name LIKE 'cover.%.%') AND f.rel NOT LIKE '.%' AND f.rel NOT LIKE '%/.%'
	AND NOT EXISTS(SELECT 1 FROM cover_files a WHERE a.root=f.root AND a.rel=f.rel)`

// sameLength is how far apart (ms) two copies of one track may be: an MP3 is
// a little longer than its WAV.
const sameLength = 1500

// PlayTimes is how long each of the works that are folders plays (ms). pairs
// is a JSON list of [root, rel]. A track that is there twice, as MP3 and as
// WAV, or with and without effects, counts once.
func PlayTimes(db *sql.DB, pairs string) (map[Key]int64, error) {
	rows, err := db.Query(`SELECT w.root, w.rel, f.name, f.duration_ms
		FROM json_each(?) j CROSS JOIN works w ON w.root=json_extract(j.value,'$[0]') AND w.rel=json_extract(j.value,'$[1]')
		CROSS JOIN files f ON f.root=w.root AND f.rel > w.rel || '/' AND f.rel < w.rel || '0'
		WHERE w.state='ok' AND f.duration_ms > 0 AND `+media, pairs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[Key]int64{}
	seen := map[Key]map[string][]int64{}
	for rows.Next() {
		var k Key
		var name string
		var ms int64
		if err := rows.Scan(&k.Root, &k.Rel, &name, &ms); err != nil {
			return nil, err
		}
		if seen[k] == nil {
			seen[k] = map[string][]int64{}
		}
		stem := strings.ToLower(strings.TrimSuffix(name, path.Ext(name)))
		if !near(seen[k][stem], ms) {
			seen[k][stem] = append(seen[k][stem], ms)
			out[k] += ms
		}
	}
	return out, rows.Err()
}

func near(list []int64, ms int64) bool {
	for _, l := range list {
		if max(l-ms, ms-l) <= sameLength {
			return true
		}
	}
	return false
}

// Edition is a language edition of a work, with the copies of it here.
type Edition struct {
	Code, Lang, Label string
	Copies            []Key
}

// Editions lists the language editions of the work with this code, itself
// among them; nil when it is not known to have others. Where a translation
// is here, the shop's other entries for that language are left out.
func Editions(db *sql.DB, code string) ([]Edition, error) {
	rows, err := db.Query(`SELECT e.code, e.lang, e.label, COALESCE(w.root,''), COALESCE(w.rel,'') FROM work_editions e
		LEFT JOIN works w ON w.code=e.code AND w.state='ok' AND EXISTS(SELECT 1 FROM files f WHERE f.root=w.root AND f.rel=w.rel)
		WHERE e.root IN (SELECT root FROM work_editions WHERE code=?) ORDER BY e.pos, e.code, w.root, w.rel`, code)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var all []Edition
	at := map[string]int{}
	have := map[string]bool{} // languages here
	for rows.Next() {
		var e Edition
		var k Key
		if err := rows.Scan(&e.Code, &e.Lang, &e.Label, &k.Root, &k.Rel); err != nil {
			return nil, err
		}
		i, ok := at[e.Code]
		if !ok {
			i = len(all)
			at[e.Code] = i
			all = append(all, e)
		}
		if k.Root != "" && !contains(all[i].Copies, k) {
			all[i].Copies = append(all[i].Copies, k)
			have[e.Lang] = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var out []Edition
	for _, e := range all {
		if len(e.Copies) > 0 || e.Code == code || e.Lang == "" || !have[e.Lang] {
			out = append(out, e)
		}
	}
	if len(out) < 2 {
		return nil, nil
	}
	return out, nil
}

// weights is how much one shared name of a kind says about two works, before
// how common it is.
var weights = map[string]float64{metadata.KindSeries: 8, metadata.KindActor: 5, metadata.KindMaker: 4,
	metadata.KindScenario: 2, metadata.KindAuthor: 2, metadata.KindIllust: 1.5, metadata.KindMusic: 1, metadata.KindTag: 1.2}

// Match is a work that is like another, and what they share, most telling
// first.
type Match struct {
	Key
	Code string
	Why  []metadata.Term
}

// Similar lists up to limit works of the library most like the one at k,
// best first: shared series, voices, circle, credits and tags, each counting
// for less the more works have it. The work itself, its other copies and its
// editions are left out, and of a work with several copies only one is
// listed. prefer, when set, picks that copy: one it answers true for wins.
// What skip, when set, answers true for is not listed.
func Similar(db *sql.DB, k Key, limit int, skip, prefer func(Key) bool) ([]Match, error) {
	var total int
	if err := db.QueryRow(`SELECT COUNT(*) FROM works WHERE state='ok'`).Scan(&total); err != nil {
		return nil, err
	}
	rows, err := db.Query(`SELECT o.kind, o.name, o.alt, w.root, w.rel, w.code FROM work_terms t
		CROSS JOIN work_terms o ON o.kind=t.kind AND o.name=t.name
		CROSS JOIN works w ON w.root=o.root AND w.rel=o.rel
		WHERE t.root=? AND t.rel=? AND w.state='ok'
		AND EXISTS(SELECT 1 FROM files f WHERE f.root=w.root AND f.rel=w.rel)
		AND w.code NOT IN (SELECT code FROM works WHERE root=? AND rel=?
			UNION SELECT e.code FROM work_editions e WHERE e.root IN
				(SELECT m.root FROM work_editions m JOIN works v ON v.code=m.code WHERE v.root=? AND v.rel=?))
		ORDER BY t.pos, w.code, w.root, w.rel`, k.Root, k.Rel, k.Root, k.Rel, k.Root, k.Rel)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type shared struct {
		term  metadata.Term
		works map[string]bool
	}
	var terms []*shared
	byTerm := map[string]*shared{}
	copies := map[string][]Key{} // code -> where it is
	for rows.Next() {
		var t metadata.Term
		var o Key
		var code string
		if err := rows.Scan(&t.Kind, &t.Name, &t.Alt, &o.Root, &o.Rel, &code); err != nil {
			return nil, err
		}
		if skip != nil && skip(o) {
			continue
		}
		id := t.Kind + "\x00" + strings.ToLower(t.Name)
		s := byTerm[id]
		if s == nil {
			s = &shared{t, map[string]bool{}}
			byTerm[id] = s
			terms = append(terms, s)
		}
		s.works[code] = true
		if l := copies[code]; len(l) == 0 || !contains(l, o) {
			copies[code] = append(l, o)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	type part struct {
		term  metadata.Term
		worth float64
	}
	score := map[string]float64{}
	why := map[string][]part{}
	for _, s := range terms {
		// 1 for a name only these two have, near 0 for one every work has.
		rare := math.Log(1+float64(total)/float64(1+len(s.works))) / math.Log(1+float64(total)/2)
		worth := weights[s.term.Kind] * min(1, rare)
		for code := range s.works {
			score[code] += worth
			why[code] = append(why[code], part{s.term, worth})
		}
	}
	codes := make([]string, 0, len(score))
	for c := range score {
		codes = append(codes, c)
	}
	sort.Slice(codes, func(i, j int) bool {
		if a, b := score[codes[i]], score[codes[j]]; a != b {
			return a > b
		}
		return codes[i] < codes[j]
	})
	out := []Match{}
	for _, c := range codes[:min(limit, len(codes))] {
		m := Match{Key: copies[c][0], Code: c}
		for _, o := range copies[c] {
			if prefer != nil && prefer(o) {
				m.Key = o
				break
			}
		}
		p := why[c]
		sort.SliceStable(p, func(i, j int) bool { return p[i].worth > p[j].worth })
		for _, x := range p {
			m.Why = append(m.Why, x.term)
		}
		out = append(out, m)
	}
	return out, nil
}

func contains(l []Key, k Key) bool {
	for _, o := range l {
		if o == k {
			return true
		}
	}
	return false
}

// Pairs is keys as PlayTimes takes them.
func Pairs(keys ...Key) string {
	l := make([][2]string, len(keys))
	for i, k := range keys {
		l[i] = [2]string{k.Root, k.Rel}
	}
	b, _ := json.Marshal(l)
	return string(b)
}
