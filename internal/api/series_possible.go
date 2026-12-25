package api

import (
	"cmp"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/series"
)

// Possible series: folders anywhere in the library that look like volumes of
// one, for an admin to confirm or refuse.

const (
	possiblePage = 30
	// notSeriesKey holds the refused ones: a JSON list of keys.
	notSeriesKey = "not_series"
	mostRefused  = 5000
)

type possible struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	Why  string `json:"why"` // see series.ByTerm and the like
	// Into is the series made by hand that some of its folders are in already;
	// Entries are then only those that are not.
	Into    *seriesCard `json:"into,omitempty"`
	Entries []Entry     `json:"entries"`
	// Paths is Into with the missing folders put where they belong.
	Paths []string `json:"paths,omitempty"`
	rows  []index.FileRow
}

// possibleFor is how long the search is remembered; tests change it.
var possibleFor = time.Minute

// possibleCache remembers the search: opening My list, the window and each
// page of it all ask.
type possibleCache struct {
	mu      sync.Mutex
	at      time.Time
	groups  []possible
	refused int
}

func (c *possibleCache) forget() {
	c.mu.Lock()
	c.at = time.Time{}
	c.mu.Unlock()
}

func (s *server) recentGroups() ([]possible, int, error) {
	c := &s.shared.possible
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.at.IsZero() && time.Since(c.at) < possibleFor {
		return c.groups, c.refused, nil
	}
	groups, refused, err := s.allGroups()
	if err == nil {
		c.at, c.groups, c.refused = time.Now(), groups, refused
	}
	return groups, refused, err
}

type possibleAnswer struct {
	Total   int        `json:"total"`
	Refused int        `json:"refused"` // how many are hidden because someone said no
	Groups  []possible `json:"groups"`
}

// seriesWorks are the folders that can be volumes: looked-up works, item
// folders and folders with audio or video in them; none that lies in a work.
func (s *server) seriesWorks() ([]series.Work, []index.FileRow, error) {
	const from = ` FROM files f LEFT JOIN works w ON w.root=f.root AND w.rel=f.rel AND w.state='ok'
		WHERE f.is_dir=1 AND f.rel<>'' AND f.name NOT LIKE '.%' AND (w.rel IS NOT NULL
			OR EXISTS(SELECT 1 FROM item_folders i WHERE i.dir_id=f.id)
			OR EXISTS(SELECT 1 FROM files c WHERE c.root=f.root AND c.parent_rel=f.rel AND c.is_dir=0 AND c.kind IN ('audio','video')))`
	term := func(kind string) string {
		return `COALESCE((SELECT t.name FROM work_terms t WHERE t.root=w.root AND t.rel=w.rel AND t.kind='` + kind + `' ORDER BY t.pos LIMIT 1),'')`
	}
	rows, err := s.Store.DB.Query(`SELECT f.id, f.root, f.rel, f.parent_rel, f.name, COALESCE(w.title,''), COALESCE(w.code,''), COALESCE(w.released,''),
		` + term("maker") + `, ` + term("series") + from + ` ORDER BY f.root, f.rel||'/'`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var works []series.Work
	var files []index.FileRow
	inside := "" // the work the folders after it lie in
	for rows.Next() {
		var w series.Work
		f := index.FileRow{IsDir: true}
		if err := rows.Scan(&f.ID, &f.Root, &f.Rel, &f.ParentRel, &f.Name, &w.Title, &w.Code, &w.Released, &w.Maker, &w.Term); err != nil {
			return nil, nil, err
		}
		at := f.Root + "/" + f.Rel + "/"
		if inside != "" && strings.HasPrefix(at, inside) {
			continue
		}
		if w.Code != "" || w.Title != "" {
			inside = at
		}
		w.Root, w.Parent, w.Name = f.Root, f.ParentRel, f.Name
		works, files = append(works, w), append(files, f)
	}
	return works, files, rows.Err()
}

func (s *server) refusedSeries() (map[string]bool, error) {
	var v string
	err := s.Store.DB.QueryRow(`SELECT value FROM stream_settings WHERE key=?`, notSeriesKey).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return map[string]bool{}, nil
	}
	if err != nil {
		return nil, err
	}
	var keys []string
	if err := json.Unmarshal([]byte(v), &keys); err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(keys))
	for _, k := range keys {
		out[k] = true
	}
	return out, nil
}

// allGroups are the possible series that are not one yet, and how many of them
// were refused.
func (s *server) allGroups() (out []possible, refused int, err error) {
	no, err := s.refusedSeries()
	if err != nil {
		return nil, 0, err
	}
	works, files, err := s.seriesWorks()
	if err != nil {
		return nil, 0, err
	}
	// The series made by hand, by folder.
	type made struct {
		id   int64
		name string
	}
	in := map[string]made{}
	inside := map[int64][]string{} // the folders of each, in order
	rows, err := s.Store.DB.Query(`SELECT s.id, s.name, m.root, m.rel FROM series s JOIN series_folders m ON m.series_id=s.id ORDER BY s.id DESC, m.position, m.rel`)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var m made
		var root, rel string
		if err := rows.Scan(&m.id, &m.name, &root, &rel); err != nil {
			return nil, 0, err
		}
		in[join(root, rel)] = m
		inside[m.id] = append(inside[m.id], join(root, rel))
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	rows.Close()
	for i, f := range files {
		_, works[i].Taken = in[join(f.Root, f.Rel)]
	}
	shown := map[string]bool{} // folders already shown as a series
	asked := map[string]bool{}
	isShown := func(root, rel string) (bool, error) {
		k := join(root, rel)
		if !asked[k] {
			asked[k] = true
			row, err := s.Store.Lookup(root, rel)
			if errors.Is(err, sql.ErrNoRows) {
				return false, nil
			}
			if err != nil {
				return false, err
			}
			state, err := s.seriesState(row)
			if err != nil {
				return false, err
			}
			shown[k] = state == "on"
		}
		return shown[k], nil
	}
	for _, g := range series.Suggest(works) {
		p := possible{Key: g.Key, Name: g.Name, Why: g.Why, Entries: []Entry{}}
		var into made
		several, together := false, true
		for _, i := range g.Members {
			f := files[i]
			if m, ok := in[join(f.Root, f.Rel)]; ok {
				several = several || into.id != 0 && into.id != m.id
				into = m
				continue
			}
			p.rows = append(p.rows, f)
			together = together && f.Root == p.rows[0].Root && f.ParentRel == p.rows[0].ParentRel
		}
		if len(p.rows) == 0 || len(p.rows) > maxEpisodes || several && len(p.rows) < 2 {
			continue
		}
		if into.id != 0 && !several {
			p.Into = &seriesCard{ID: into.id, Name: into.name}
			// Each missing one goes behind the volume before it; the order
			// somebody gave the others stays.
			p.Paths = slices.Clone(inside[into.id])
			at := 0
			for _, i := range g.Members {
				k := join(files[i].Root, files[i].Rel)
				if n := slices.Index(p.Paths, k); n >= 0 {
					at = n + 1
				} else {
					p.Paths = slices.Insert(p.Paths, at, k)
					at++
				}
			}
			// A no is about these folders: a volume that comes later is asked about.
			h := sha256.New()
			for _, f := range p.rows {
				h.Write([]byte(join(f.Root, f.Rel) + "\x00"))
			}
			p.Key += "|" + strconv.FormatInt(into.id, 10) + "|" + hex.EncodeToString(h.Sum(nil)[:8])
		} else if together {
			on, err := isShown(p.rows[0].Root, p.rows[0].ParentRel)
			if err != nil {
				return nil, 0, err
			}
			if on {
				continue
			}
		}
		if no[p.Key] {
			refused++
			continue
		}
		out = append(out, p)
	}
	// What only needs adding to a series that is there comes first.
	slices.SortStableFunc(out, func(a, b possible) int {
		first := func(p possible) int {
			if p.Into != nil {
				return 0
			}
			return 1
		}
		return cmp.Compare(first(a), first(b))
	})
	return out, refused, nil
}

// possibleSeries answers a page of them, from ?from= on; ?count=1 only tells
// how many there are.
func (s *server) possibleSeries(w http.ResponseWriter, r *http.Request) {
	groups, refused, err := s.recentGroups()
	if err != nil {
		fail500(w)
		return
	}
	out := possibleAnswer{Total: len(groups), Refused: refused, Groups: []possible{}}
	if r.URL.Query().Get("count") == "" {
		from, _ := strconv.Atoi(r.URL.Query().Get("from"))
		from = min(max(0, from), len(groups))
		out.Groups = append(out.Groups, groups[from:min(len(groups), from+possiblePage)]...)
	}
	// Whole rows for those shown, all in one go.
	var rows []index.FileRow
	for _, g := range out.Groups {
		for _, f := range g.rows {
			row, err := s.Store.Get(f.ID)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				fail500(w)
				return
			}
			rows = append(rows, row)
		}
	}
	entries, err := s.entriesByID(userID(r), rows)
	if err != nil {
		fail500(w)
		return
	}
	for i := range out.Groups {
		g := &out.Groups[i]
		for _, f := range g.rows {
			if e, ok := entries[f.ID]; ok {
				g.Entries = append(g.Entries, e)
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// notSeries remembers that a possible series is none.
func (s *server) notSeries(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Key string `json:"key"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	if in.Key == "" || len(in.Key) > 4000 {
		writeErr(w, http.StatusBadRequest, "say which one")
		return
	}
	s.shared.refusing.Lock()
	defer s.shared.refusing.Unlock()
	no, err := s.refusedSeries()
	if err != nil {
		fail500(w)
		return
	}
	no[in.Key] = true
	keys := make([]string, 0, len(no))
	for k := range no {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	if len(keys) > mostRefused {
		writeErr(w, http.StatusBadRequest, "too many are hidden; show them again first")
		return
	}
	b, _ := json.Marshal(keys)
	if _, err := s.Store.DB.Exec(`INSERT INTO stream_settings(key,value) VALUES(?,?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value`, notSeriesKey, string(b)); err != nil {
		fail500(w)
		return
	}
	s.shared.possible.forget()
	w.WriteHeader(http.StatusNoContent)
}

// allPossible asks about the refused ones again.
func (s *server) allPossible(w http.ResponseWriter, r *http.Request) {
	if _, err := s.Store.DB.Exec(`DELETE FROM stream_settings WHERE key=?`, notSeriesKey); err != nil {
		fail500(w)
		return
	}
	s.shared.possible.forget()
	w.WriteHeader(http.StatusNoContent)
}
