package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/davidho/media-explorer/internal/fold"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/metadata"
	"github.com/davidho/media-explorer/internal/works"
)

// ---- details (DLsite, r18.dev) ----

func (s *server) registerWorks(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/terms", s.terms)
	mux.HandleFunc("PUT /api/work", s.putWork)
	mux.HandleFunc("GET /api/work/find", s.findWork)
	mux.HandleFunc("GET /api/work/cover", s.workCover)
	mux.HandleFunc("GET /api/chars", s.chars)
	mux.HandleFunc("GET /api/metadata", s.metadataStatus)
}

// WorkInfo is what was looked up about a folder or file.
type WorkInfo struct {
	Source   string          `json:"source"` // "dlsite" or "r18"
	Code     string          `json:"code"`
	Title    string          `json:"title"` // in traditional Chinese, else simplified, else as sold
	AltTitle string          `json:"altTitle,omitempty"`
	Original string          `json:"original,omitempty"` // the title as sold, when Title is a Chinese edition's
	Released string          `json:"released,omitempty"`
	Rating   float64         `json:"rating,omitempty"`
	Votes    int             `json:"votes,omitempty"`  // how many gave the stars Rating is the average of
	Age      string          `json:"age,omitempty"`    // "all", "r15", "r18"
	Site     string          `json:"site,omitempty"`   // DLsite's shop floor, for the address of its page
	PlayMs   int64           `json:"playMs,omitempty"` // folders: how long everything in it plays
	Terms    []metadata.Term `json:"terms,omitempty"`
	Brief    bool            `json:"brief,omitempty"` // Terms are only those a card shows
}

// termsMax is the most rows a listing may have and still carry every tag and
// name; longer ones only get those a card shows.
const termsMax = 500

// onCard is how many terms of a kind a card may show; other kinds: none.
var onCard = map[string]int{metadata.KindMaker: 1, metadata.KindActor: 3, metadata.KindTag: 4}

// works loads the details of the given (root, rel) pairs, keyed by pathKey;
// without terms only the names a card shows.
func (d *Deps) works(pairs [][2]string, terms bool) (map[string]*WorkInfo, error) {
	out := map[string]*WorkInfo{}
	if len(pairs) == 0 {
		return out, nil
	}
	b, err := json.Marshal(pairs)
	if err != nil {
		return nil, err
	}
	rows, err := d.Store.DB.Query(`SELECT w.root, w.rel, w.source, w.code, w.title, w.alt_title, w.title_zht, w.title_zhs, w.released, w.rating,
			COALESCE(x.votes,0), COALESCE(x.age,''), COALESCE(x.site,'')
		FROM json_each(?) j CROSS JOIN works w ON w.root=json_extract(j.value,'$[0]') AND w.rel=json_extract(j.value,'$[1]')
		LEFT JOIN work_facts x ON x.code=w.code
		WHERE w.state='ok'`, string(b))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	found := [][2]string{}
	for rows.Next() {
		var p [2]string
		w := &WorkInfo{Brief: !terms}
		var zht, zhs string
		if err := rows.Scan(&p[0], &p[1], &w.Source, &w.Code, &w.Title, &w.AltTitle, &zht, &zhs, &w.Released, &w.Rating, &w.Votes, &w.Age, &w.Site); err != nil {
			return nil, err
		}
		if zh := cmp.Or(zht, zhs); zh != "" && zh != w.Title {
			w.Original, w.Title = w.Title, zh
		}
		if w.Source == "r18" { // nothing else is listed there
			w.Age = "r18"
		}
		out[pathKey(p[0], p[1])] = w
		found = append(found, p)
	}
	if err := rows.Err(); err != nil || len(found) == 0 {
		return out, err
	}
	if b, err = json.Marshal(found); err != nil {
		return nil, err
	}
	// The lengths are read beside the names: in a long listing both take a while.
	var times map[works.Key]int64
	var timesErr error
	var wg sync.WaitGroup
	wg.Go(func() { times, timesErr = works.PlayTimes(d.Store.DB, string(b)) })
	err = d.workTerms(out, string(b), terms)
	wg.Wait()
	if err = cmp.Or(err, timesErr); err != nil {
		return nil, err
	}
	for k, ms := range times {
		out[pathKey(k.Root, k.Rel)].PlayMs = ms
	}
	return out, nil
}

// workTerms adds the names to the works in out; pairs are their paths.
func (d *Deps) workTerms(out map[string]*WorkInfo, pairs string, all bool) error {
	ts, err := d.Store.DB.Query(`SELECT t.root, t.rel, t.kind, t.name, t.alt
		FROM json_each(?) j CROSS JOIN work_terms t ON t.root=json_extract(j.value,'$[0]') AND t.rel=json_extract(j.value,'$[1]')
		WHERE ? OR t.kind IN ('maker','actor','tag') ORDER BY t.root, t.rel, t.pos`, pairs, all)
	if err != nil {
		return err
	}
	defer ts.Close()
	for ts.Next() {
		var root, rel string
		var t metadata.Term
		if err := ts.Scan(&root, &rel, &t.Kind, &t.Name, &t.Alt); err != nil {
			return err
		}
		t.Name, t.Alt = shownTerm(t.Kind, t.Name, t.Alt)
		w := out[pathKey(root, rel)]
		if !all && w != nil && termsOf(w, t.Kind) >= onCard[t.Kind] {
			continue
		}
		if w != nil && !slices.ContainsFunc(w.Terms, func(o metadata.Term) bool { return o.Kind == t.Kind && o.Name == t.Name }) {
			w.Terms = append(w.Terms, t)
		}
	}
	return ts.Err()
}

func termsOf(w *WorkInfo, kind string) (n int) {
	for _, t := range w.Terms {
		if t.Kind == kind {
			n++
		}
	}
	return n
}

// shownTerm orders the two names of a term for showing: tags go by their
// Japanese name (kept as alt), as the sites list them. termCond finds either.
func shownTerm(kind, name, alt string) (string, string) {
	if kind == metadata.KindTag && alt != "" {
		return alt, name
	}
	return name, alt
}

func pairsOf(rows []index.FileRow) [][2]string {
	out := make([][2]string, len(rows))
	for i, f := range rows {
		out[i] = [2]string{f.Root, f.Rel}
	}
	return out
}

// workNear is the details of (root, rel) or of the nearest folder above that
// has some, and which one that is: a subfolder of tracks belongs to the work
// that holds it.
func (d *Deps) workNear(root, rel string) (*WorkInfo, works.Key, error) {
	var pairs [][2]string
	for p := rel; p != ""; {
		pairs = append(pairs, [2]string{root, p})
		i := strings.LastIndexByte(p, '/')
		if i < 0 {
			break
		}
		p = p[:i]
	}
	found, err := d.works(pairs, true)
	if err != nil {
		return nil, works.Key{}, err
	}
	for _, p := range pairs {
		if w := found[pathKey(p[0], p[1])]; w != nil {
			return w, works.Key{Root: p[0], Rel: p[1]}, nil
		}
	}
	return nil, works.Key{}, nil
}

type termCount struct {
	Name  string `json:"name"`
	Alt   string `json:"alt,omitempty"`
	Count int    `json:"count"`
}

// terms lists what the search can filter on: tags (the user's own and the
// looked-up ones together), people, circles and series, most used first, and
// the years and months works were released in, latest first.
func (s *server) terms(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Store.DB.QueryContext(r.Context(), `SELECT kind, name, MAX(alt), COUNT(DISTINCT root || char(0) || rel) FROM (
				SELECT root, rel, kind, iif(kind='tag' AND alt<>'', alt, name) COLLATE NOCASE name, iif(kind='tag' AND alt<>'', name, alt) alt FROM work_terms) wt
			WHERE EXISTS(SELECT 1 FROM files f WHERE f.root=wt.root AND f.rel=wt.rel) GROUP BY kind, name
		UNION ALL SELECT 'tag', t.name, '', COUNT(*) FROM tags t JOIN file_tags ft ON ft.tag_id=t.id
			WHERE EXISTS(SELECT 1 FROM files f WHERE f.root=ft.root AND f.rel=ft.rel) GROUP BY t.id
		UNION ALL SELECT 'month', substr(w.released, 1, 4), '', COUNT(*) FROM works w WHERE w.state='ok' AND w.released<>''
			AND EXISTS(SELECT 1 FROM files f WHERE f.root=w.root AND f.rel=w.rel) GROUP BY 2
		UNION ALL SELECT 'month', substr(w.released, 1, 7), '', COUNT(*) FROM works w WHERE w.state='ok' AND w.released<>''
			AND EXISTS(SELECT 1 FROM files f WHERE f.root=w.root AND f.rel=w.rel) GROUP BY 2`)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	defer rows.Close()
	lists := map[string][]termCount{"month": {}}
	for _, k := range metadata.Kinds {
		lists[k] = []termCount{}
	}
	at := map[string]int{}
	for rows.Next() {
		var kind string
		var t termCount
		if err := rows.Scan(&kind, &t.Name, &t.Alt, &t.Count); err != nil {
			writeErr(w, http.StatusInternalServerError, "internal error")
			return
		}
		k := kind + "\x00" + strings.ToLower(t.Name)
		if i, seen := at[k]; seen {
			lists[kind][i].Count += t.Count
			if lists[kind][i].Alt == "" {
				lists[kind][i].Alt = t.Alt
			}
			continue
		}
		at[k] = len(lists[kind])
		lists[kind] = append(lists[kind], t)
	}
	if rows.Err() != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	for kind, l := range lists {
		sort.SliceStable(l, func(i, j int) bool {
			if kind == "month" { // 2025, 2025-08, 2025-03, 2024, …
				a, b := l[i].Name, l[j].Name
				if a[:4] == b[:4] && len(a) != len(b) {
					return len(a) < len(b)
				}
				return a > b
			}
			if l[i].Count != l[j].Count {
				return l[i].Count > l[j].Count
			}
			return strings.ToLower(l[i].Name) < strings.ToLower(l[j].Name)
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"tags": lists[metadata.KindTag], "actors": lists[metadata.KindActor],
		"makers": lists[metadata.KindMaker], "series": lists[metadata.KindSeries], "authors": lists[metadata.KindAuthor],
		"scenarios": lists[metadata.KindScenario], "illusts": lists[metadata.KindIllust], "musics": lists[metadata.KindMusic], "months": lists["month"]})
}

func (s *server) metadataStatus(w http.ResponseWriter, r *http.Request) {
	if s.Meta == nil {
		writeJSON(w, http.StatusOK, metadata.Status{})
		return
	}
	st, err := s.Meta.Status()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// chars lists the characters a search treats as one, for the lists the page
// filters by itself.
func (s *server) chars(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	io.WriteString(w, fold.Forms)
}

const (
	metaOff     = "looking up details is turned off on this server (ME_METADATA)"
	siteRefused = "the site could not be reached or refused the request; try again later"
	maxFindText = 200
)

// findWork searches for the work a title or a code means, for the user to
// pick the right one.
func (s *server) findWork(w http.ResponseWriter, r *http.Request) {
	if s.Meta == nil {
		writeErr(w, http.StatusConflict, metaOff)
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" || utf8.RuneCountInString(q) > maxFindText {
		writeErr(w, http.StatusBadRequest, "type a title or a code")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	found, err := s.Meta.C.Find(ctx, q)
	switch {
	case errors.Is(err, metadata.ErrRefused), errors.Is(err, context.DeadlineExceeded):
		writeErr(w, http.StatusBadGateway, siteRefused)
		return
	case err != nil:
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	for i := range found {
		if found[i].Cover != "" {
			found[i].Cover = "/api/work/cover?p=" + url.QueryEscape(found[i].Cover)
		}
	}
	if found == nil {
		found = []metadata.Found{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": found})
}

// workCover passes a search result's picture on: the page itself may only
// load pictures from this server, and DLsite may only be reachable from it.
func (s *server) workCover(w http.ResponseWriter, r *http.Request) {
	if s.Meta == nil {
		writeErr(w, http.StatusConflict, metaOff)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	b, ct, err := s.Meta.C.Cover(ctx, r.URL.Query().Get("p"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "no picture")
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Write(b)
}

// putWork sets the work a folder or file is by its code ("" removes the
// details) and answers with what was found.
func (s *server) putWork(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path string `json:"path"`
		Code string `json:"code"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	if s.Meta == nil {
		writeErr(w, http.StatusConflict, metaOff)
		return
	}
	root, row, code, msg := s.resolveEntry(in.Path)
	if code != 0 {
		writeErr(w, code, msg)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	switch err := s.Meta.SetCode(ctx, root.Name, row.Rel, in.Code); {
	case errors.Is(err, metadata.ErrNotFound):
		writeErr(w, http.StatusNotFound, "no work with that code was found")
		return
	case errors.Is(err, metadata.ErrRefused), errors.Is(err, context.DeadlineExceeded):
		writeErr(w, http.StatusBadGateway, siteRefused)
		return
	case err != nil:
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	found, err := s.works([][2]string{{root.Name, row.Rel}}, true)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	out := struct {
		Work  *WorkInfo `json:"work"`
		Label string    `json:"label,omitempty"`
	}{Work: found[pathKey(root.Name, row.Rel)]}
	if out.Work != nil {
		out.Label = metadata.Display(row.Name, row.IsDir, out.Work.Code, out.Work.Title)
	}
	writeJSON(w, http.StatusOK, out)
}

// ---- search conditions ----

// termCond matches rows (aliased f) that carry one of the given names as a
// term of kind, in either language. Tags also match the ones added by hand.
// With inside set, what is in a folder that carries it matches as well.
func termCond(kind, name string, inside bool) (string, []any) {
	// The row itself and what is below it are separate selects: joined with
	// OR, SQLite would read every file of the root for each match.
	ons := []string{`x.root=h.root AND x.rel=h.rel`}
	if inside {
		ons = append(ons, `x.root=h.root AND x.rel > h.rel || '/' AND x.rel < h.rel || '0'`)
	}
	var parts []string
	var args []any
	for _, on := range ons {
		parts = append(parts, `SELECT x.id FROM work_terms h CROSS JOIN files x ON `+on+` WHERE h.kind=? AND (h.name=? OR h.alt=?)`)
		args = append(args, kind, name, name)
		if kind == metadata.KindTag {
			parts = append(parts, `SELECT x.id FROM tags t JOIN file_tags h ON h.tag_id=t.id CROSS JOIN files x ON `+on+` WHERE t.name=?`)
			args = append(args, name)
		}
	}
	return `f.id IN (` + strings.Join(parts, ` UNION ALL `) + `)`, args
}

var releasedRe = regexp.MustCompile(`^\d{4}(-\d{2}(-\d{2})?)?$`)

// releasedCond matches rows (aliased f) of works released in a year, in a
// month or on a day; with inside set, what is in their folders too.
func releasedCond(when string, inside bool) (string, []any) {
	const from = `SELECT x.id FROM works h CROSS JOIN files x ON `
	const is = ` WHERE h.state='ok' AND h.released >= ? AND h.released < ?`
	q, args := from+`x.root=h.root AND x.rel=h.rel`+is, []any{when, when + "~"} // "~" sorts after every digit and dash
	if inside {
		q += ` UNION ALL ` + from + `x.root=h.root AND x.rel > h.rel || '/' AND x.rel < h.rel || '0'` + is
		args = append(args, args...)
	}
	return `f.id IN (` + q + `)`, args
}

// watchedFilter returns a check of a row against ?watched=yes|no. A folder is
// watched when everything in it is.
func (d *Deps) watchedFilter(uid int64, want bool) (func(index.FileRow) bool, error) {
	m, err := d.userMarks(uid)
	if err != nil {
		return nil, err
	}
	return func(f index.FileRow) bool {
		k := pathKey(f.Root, f.Rel)
		seen := m.watched[k]
		if f.IsDir && m.below[k] > 0 {
			t, err := d.mediaTotals([]int64{f.ID})
			seen = err == nil && m.below[k] >= t[f.ID]
		}
		return seen == want
	}, nil
}
