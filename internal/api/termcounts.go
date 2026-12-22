package api

import (
	"context"
	"strings"

	"github.com/davidho/media-explorer/internal/metadata"
)

// termCounts counts the works behind everything a search can filter on, by
// kind of term, besides "month" (years and months), "age" and "lang". Works
// that have gone or have a tag the user blocked do not count. The rows are
// counted here: SQLite would sort them all first.
func (s *server) termCounts(ctx context.Context, uid int64) (map[string][]termCount, error) {
	block, err := s.blocked(uid)
	if err != nil {
		return nil, err
	}
	lists := map[string][]termCount{"month": {}, "age": {}, "lang": {}}
	for _, k := range metadata.Kinds {
		lists[k] = []termCount{}
	}
	type place struct{ i, last int } // of a term in its list; the last work it was counted for
	at := map[string]*place{}
	count := func(kind, name, alt string, work int) {
		k := kind + "\x00" + strings.ToLower(name)
		p := at[k]
		if p == nil {
			p = &place{len(lists[kind]), 0}
			at[k] = p
			lists[kind] = append(lists[kind], termCount{Name: name})
		}
		if t := &lists[kind][p.i]; p.last != work || work == 0 {
			t.Count++
			p.last = work
			if t.Alt == "" {
				t.Alt = alt
			}
		}
	}

	live := map[string]int{} // pathKey of a work -> its number, from 1
	works, err := s.Store.DB.QueryContext(ctx, `SELECT h.root, h.rel, h.released, `+workAge+`, COALESCE(k.langs, '') FROM works h
		LEFT JOIN work_facts k ON k.code=h.code WHERE h.state='ok' AND EXISTS(SELECT 1 FROM files f WHERE f.root=h.root AND f.rel=h.rel)`)
	if err != nil {
		return nil, err
	}
	defer works.Close()
	for works.Next() {
		var root, rel, released, age, langs string
		if err := works.Scan(&root, &rel, &released, &age, &langs); err != nil {
			return nil, err
		}
		if block.has(root, rel) {
			continue
		}
		n := len(live) + 1
		live[pathKey(root, rel)] = n
		if len(released) >= 7 {
			count("month", released[:4], "", n)
			count("month", released[:7], "", n)
		}
		if age == "" {
			age = "unknown"
		}
		count("age", age, "", n)
		for _, l := range trimAll(strings.Split(langs, ",")) {
			count("lang", l, "", n)
		}
	}
	if err := works.Err(); err != nil {
		return nil, err
	}

	// The terms of a work are stored one after the other.
	terms, err := s.Store.DB.QueryContext(ctx, `SELECT root, rel, kind, name, alt FROM work_terms`)
	if err != nil {
		return nil, err
	}
	defer terms.Close()
	var lastRoot, lastRel string
	work := 0
	for terms.Next() {
		var root, rel, kind, name, alt string
		if err := terms.Scan(&root, &rel, &kind, &name, &alt); err != nil {
			return nil, err
		}
		if rel != lastRel || root != lastRoot {
			lastRoot, lastRel, work = root, rel, live[pathKey(root, rel)]
		}
		if work > 0 {
			name, alt = shownTerm(kind, name, alt)
			count(kind, name, alt, work)
		}
	}
	if err := terms.Err(); err != nil {
		return nil, err
	}

	// The user's own tags, beside the looked-up ones.
	own, err := s.Store.DB.QueryContext(ctx, `SELECT ft.root, ft.rel, t.name FROM tags t JOIN file_tags ft ON ft.tag_id=t.id
		WHERE EXISTS(SELECT 1 FROM files f WHERE f.root=ft.root AND f.rel=ft.rel)`)
	if err != nil {
		return nil, err
	}
	defer own.Close()
	for own.Next() {
		var root, rel, name string
		if err := own.Scan(&root, &rel, &name); err != nil {
			return nil, err
		}
		if !block.has(root, rel) {
			count(metadata.KindTag, name, "", 0)
		}
	}
	return lists, own.Err()
}
