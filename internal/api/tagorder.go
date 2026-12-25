package api

import (
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/davidho/media-explorer/internal/metadata"
	"github.com/davidho/media-explorer/internal/recommend"
)

// ---- which of a work's tags come first on its card ----

const (
	tagsOnCard  = 8 // how many a long listing sends
	tagWorthFor = 5 * time.Minute
)

// tagWorth keeps how much each tag says, by user: a tag few works have says
// more than one that nearly all have, and one the user's favourites have more
// often than other works counts on top. Words about the file (its quality,
// where it is sold) come last.
type tagWorth struct {
	mu sync.Mutex
	of map[int64]tagWorths
}

type tagWorths struct {
	at    time.Time
	worth map[string]float64 // by the name in the database, lower case
}

func (d *Deps) tagWorths(uid int64) (map[string]float64, error) {
	if d.tagMem == nil {
		return nil, nil
	}
	d.tagMem.mu.Lock()
	w, ok := d.tagMem.of[uid]
	d.tagMem.mu.Unlock()
	if ok && time.Since(w.at) < tagWorthFor {
		return w.worth, nil
	}
	count := func(q string, args ...any) (map[string]float64, error) {
		rows, err := d.Store.DB.Query(q, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := map[string]float64{}
		for rows.Next() {
			var name string
			var n float64
			if err := rows.Scan(&name, &n); err != nil {
				return nil, err
			}
			out[strings.ToLower(name)] += n
		}
		return out, rows.Err()
	}
	all, err := count(`SELECT name, COUNT(*) FROM work_terms WHERE kind='tag' GROUP BY name`)
	if err != nil {
		return nil, err
	}
	const mine = `(SELECT root, rel FROM favorites WHERE user_id=? UNION SELECT root, rel FROM ratings WHERE user_id=? AND stars>=4)`
	liked, err := count(`SELECT t.name, COUNT(*) FROM `+mine+` l CROSS JOIN work_terms t ON t.root=l.root AND t.rel=l.rel WHERE t.kind='tag' GROUP BY t.name`, uid, uid)
	if err != nil {
		return nil, err
	}
	var works, likedWorks float64
	if err := d.Store.DB.QueryRow(`SELECT (SELECT COUNT(*) FROM works WHERE state='ok'),
		(SELECT COUNT(*) FROM `+mine+` l JOIN works w ON w.root=l.root AND w.rel=l.rel AND w.state='ok')`, uid, uid).Scan(&works, &likedWorks); err != nil {
		return nil, err
	}
	worth := make(map[string]float64, len(all))
	for name, n := range all {
		// 0 for one every work has, near 1 for a rare one; what only one work
		// has may be a whim of the shop, so it stands in the middle.
		v := math.Log(max(1, works/n)) / math.Log(max(2, works))
		if n < 2 {
			v = 0.5
		}
		if l := liked[name]; l >= 2 && likedWorks > 0 {
			v += min(1, max(0, math.Log2((l/likedWorks)/(n/max(1, works)))/2))
		}
		worth[name] = v
	}
	d.tagMem.mu.Lock()
	defer d.tagMem.mu.Unlock()
	if d.tagMem.of == nil || len(d.tagMem.of) > 200 {
		d.tagMem.of = map[int64]tagWorths{}
	}
	d.tagMem.of[uid] = tagWorths{time.Now(), worth}
	return worth, nil
}

// rankTags puts the tags that say most first, and keeps only those a card
// shows in short details.
func (d *Deps) rankTags(found map[string]*WorkInfo, uid int64) error {
	if len(found) == 0 {
		return nil
	}
	worth, err := d.tagWorths(uid)
	if err != nil {
		return err
	}
	known := map[metadata.Term]float64{}
	look := func(t metadata.Term) float64 {
		if recommend.AboutFile(t.Name) || recommend.AboutFile(t.Alt) {
			return -1
		}
		// The name in the database is either of the two (see shownTerm).
		if v, ok := worth[strings.ToLower(t.Alt)]; ok && t.Alt != "" {
			return v
		}
		return worth[strings.ToLower(t.Name)]
	}
	of := func(t metadata.Term) float64 {
		v, ok := known[t]
		if !ok {
			v = look(t)
			known[t] = v
		}
		return v
	}
	for _, w := range found {
		var tags, rest []metadata.Term
		for _, t := range w.Terms {
			if t.Kind == metadata.KindTag {
				tags = append(tags, t)
			} else {
				rest = append(rest, t)
			}
		}
		if len(tags) == 0 {
			continue
		}
		slices.SortStableFunc(tags, func(a, b metadata.Term) int {
			x, y := of(a), of(b)
			switch {
			case x > y:
				return -1
			case x < y:
				return 1
			}
			return 0
		})
		if w.Brief {
			tags = tags[:min(len(tags), tagsOnCard)]
		}
		w.Terms = append(tags, rest...)
	}
	return nil
}
