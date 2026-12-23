package api

import (
	"strings"
	"time"

	"github.com/davidho/media-explorer/internal/recommend"
	"github.com/davidho/media-explorer/internal/works"
)

// ---- what a user owns and likes, for internal/recommend ----

// replayGap is how long after it was last played a file is being played
// again, not still.
const replayGap = 6 * time.Hour

// workCopy is one folder or file of an owned work.
type workCopy struct {
	works.Key
	dir   bool
	added int64
}

// owned is every owned work, with its copies by Work.Key.
type ownedWorks struct {
	works  []recommend.Work
	at     map[string]int // Work.Key -> place in works
	copies map[string][]workCopy
	byPath map[string]string // pathKey of a copy -> Work.Key
	last   map[string]int64  // Work.Key -> when it was last played
}

// workOf is the Work.Key of the work a path is, or is inside of.
func (sh *ownedWorks) workOf(root, rel string) string {
	for {
		if k, ok := sh.byPath[pathKey(root, rel)]; ok {
			return k
		}
		i := strings.LastIndexByte(rel, '/')
		if i < 0 {
			return ""
		}
		rel = rel[:i]
	}
}

// loadOwned reads every work of the library and what the user did with it.
// Works the user blocked are on it, marked: they still say what is owned.
func (d *Deps) loadOwned(uid int64) (*ownedWorks, error) {
	sh := &ownedWorks{at: map[string]int{}, copies: map[string][]workCopy{}, byPath: map[string]string{}, last: map[string]int64{}}
	block, err := d.blocked(uid)
	if err != nil {
		return nil, err
	}
	var dirIDs []int64
	ids := map[string]int64{} // pathKey of a folder that holds a work
	rows, err := d.Store.DB.Query(`SELECT w.root, w.rel, w.code, w.released, w.rating, f.id, f.is_dir, f.added_at
		FROM works w JOIN files f ON f.root=w.root AND f.rel=w.rel WHERE w.state='ok' ORDER BY w.root, w.rel`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var c workCopy
		var code, released string
		var rating float64
		var id int64
		if err := rows.Scan(&c.Root, &c.Rel, &code, &released, &rating, &id, &c.dir, &c.added); err != nil {
			return nil, err
		}
		key := code
		if key == "" {
			key = pathKey(c.Root, c.Rel)
		}
		i, ok := sh.at[key]
		if !ok {
			i = len(sh.works)
			sh.at[key] = i
			sh.works = append(sh.works, recommend.Work{Key: key, Code: code, Released: released, Rating: rating})
		}
		w := &sh.works[i]
		w.Added = max(w.Added, c.added)
		w.Blocked = w.Blocked || block.has(c.Root, c.Rel)
		sh.copies[key] = append(sh.copies[key], c)
		sh.byPath[pathKey(c.Root, c.Rel)] = key
		if c.dir {
			dirIDs = append(dirIDs, id)
			ids[pathKey(c.Root, c.Rel)] = id
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := d.ownedTerms(sh); err != nil {
		return nil, err
	}
	return sh, d.ownedMarks(sh, uid, dirIDs, ids)
}

func (d *Deps) ownedTerms(sh *ownedWorks) error {
	rows, err := d.Store.DB.Query(`SELECT t.root, t.rel, t.kind, t.name, t.alt FROM work_terms t
		WHERE t.kind IN ('actor','tag','maker','series') ORDER BY t.root, t.rel, t.pos`)
	if err != nil {
		return err
	}
	defer rows.Close()
	seen := map[[2]string]bool{}
	for rows.Next() {
		var root, rel, kind, name, alt string
		if err := rows.Scan(&root, &rel, &kind, &name, &alt); err != nil {
			return err
		}
		key, ok := sh.byPath[pathKey(root, rel)]
		if !ok {
			continue
		}
		name, _ = shownTerm(kind, name, alt)
		id := [2]string{key, kind + "\x00" + strings.ToLower(name)}
		if seen[id] { // another copy of the work
			continue
		}
		seen[id] = true
		w := &sh.works[sh.at[key]]
		switch kind {
		case recommend.Voice:
			w.Voices = append(w.Voices, name)
		case recommend.Tag:
			w.Tags = append(w.Tags, name)
		case recommend.Series:
			w.Series = append(w.Series, name)
		case recommend.Circle:
			if w.Circle == "" {
				w.Circle = name
			}
		}
	}
	return rows.Err()
}

// ownedMarks rolls the marks, which may be on a track, up to the works.
func (d *Deps) ownedMarks(sh *ownedWorks, uid int64, dirIDs []int64, ids map[string]int64) error {
	m, err := d.userMarks(uid)
	if err != nil {
		return err
	}
	// each calls fn with the work a marked path belongs to.
	each := func(path string, fn func(w *recommend.Work, own bool)) {
		root, rel, _ := strings.Cut(path, "\x00")
		if key := sh.workOf(root, rel); key != "" {
			_, own := sh.byPath[path]
			fn(&sh.works[sh.at[key]], own)
		}
	}
	for p := range m.fav {
		each(p, func(w *recommend.Work, _ bool) { w.Favourite = true })
	}
	rated := map[*recommend.Work]bool{} // rated itself, which beats a track inside
	for p, n := range m.stars {
		each(p, func(w *recommend.Work, own bool) {
			switch {
			case own:
				w.Stars, rated[w] = n, true
			case !rated[w]:
				w.Stars = max(w.Stars, n)
			}
		})
	}
	// A folder counts as finished once everything to play in it was.
	var some []int64
	for path, id := range ids {
		if m.below[path] > 0 {
			some = append(some, id)
		}
	}
	totals, err := d.mediaTotals(some)
	if err != nil {
		return err
	}
	for key, cs := range sh.copies {
		for _, c := range cs {
			p := pathKey(c.Root, c.Rel)
			if m.watched[p] || (c.dir && m.below[p] > 0 && m.below[p] >= totals[ids[p]]) {
				sh.works[sh.at[key]].Finished = true
			}
		}
	}
	rows, err := d.Store.DB.Query(`SELECT root, rel, played_at, plays FROM play_history WHERE user_id=?`, uid)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var root, rel string
		var at int64
		var plays int
		if err := rows.Scan(&root, &rel, &at, &plays); err != nil {
			return err
		}
		if key := sh.workOf(root, rel); key != "" {
			w := &sh.works[sh.at[key]]
			w.Played = true
			w.Replays = max(w.Replays, plays-1)
			sh.last[key] = max(sh.last[key], at)
		}
	}
	return rows.Err()
}

// feedback is what the user's verdicts on picks add to their taste.
func (d *Deps) feedback(uid int64) (map[recommend.Term]float64, error) {
	rows, err := d.Store.DB.Query(`SELECT kind, name, weight FROM taste_terms WHERE user_id=?`, uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[recommend.Term]float64{}
	for rows.Next() {
		var t recommend.Term
		var v float64
		if err := rows.Scan(&t.Kind, &t.Name, &v); err != nil {
			return nil, err
		}
		out[t] = v
	}
	return out, rows.Err()
}
