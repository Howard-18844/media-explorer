package api

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/davidho/media-explorer/internal/recommend"
	"github.com/davidho/media-explorer/internal/works"
)

// ---- the rows of Home ----

const (
	rowSize = 20
	rowMin  = 4 // a row with fewer works is left out

	coldName = "rated" // the name of the first row when there is no history
)

// homeRenew is how long after a mark changed the rows are worked out again,
// so a row does not change under the hand that is marking. Tests shorten it.
var homeRenew = 20 * time.Second

func (s *server) registerHome(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/home", s.getHome)
	mux.HandleFunc("GET /api/home/filter", s.getHomeFilter)
	mux.HandleFunc("PUT /api/home/filter", s.putHomeFilter)
	mux.HandleFunc("GET /api/home/folders", s.findFolders)
	mux.HandleFunc("GET /api/trending", s.getTrending)
}

// homeRow is a row as it is remembered: paths, not entries, so progress and
// what is offline stay current.
type homeRow struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"` // for_you, trending, new, same_cv, because, tag
	Name  string `json:"name,omitempty"`
	keys  []works.Key
	why   []recommend.Why
	about works.Key // because: the work it goes by
}

type homeMade struct {
	day, hard, soft string
	stale           time.Time // when rows made before a mark are made again
	rows            []homeRow
}

type homeCache struct {
	mu   sync.Mutex
	made map[int64]*homeMade
}

// ---- the folder filter ----

const (
	homeFilterKey  = "homeFilter"
	maxFilterPaths = 200
)

// homeFilter is the folders ("root/rel") and libraries ("lib:ID") works are
// taken from; none means everywhere. Rows may have their own.
type homeFilter struct {
	Default []string            `json:"default"`
	Rows    map[string][]string `json:"rows"`
}

func (d *Deps) homeFilter(uid int64) (homeFilter, error) {
	f := homeFilter{Default: []string{}, Rows: map[string][]string{}}
	var v string
	err := d.Store.DB.QueryRow(`SELECT value FROM user_settings WHERE user_id=? AND key=?`, uid, homeFilterKey).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return f, nil
	}
	if err == nil {
		_ = json.Unmarshal([]byte(v), &f) // a broken stored value means everywhere
	}
	return f, err
}

func (s *server) getHomeFilter(w http.ResponseWriter, r *http.Request) {
	f, err := s.homeFilter(userID(r))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, f)
}

func (s *server) putHomeFilter(w http.ResponseWriter, r *http.Request) {
	var f homeFilter
	if !decodeBody(w, r, &f, true) {
		return
	}
	n := len(f.Default)
	for _, l := range f.Rows {
		n += len(l)
	}
	if n > maxFilterPaths || len(f.Rows) > 30 {
		writeErr(w, http.StatusBadRequest, "too many folders")
		return
	}
	b, err := json.Marshal(f)
	if err == nil {
		_, err = s.Store.DB.Exec(`INSERT INTO user_settings(user_id,key,value) VALUES(?,?,?)
			ON CONFLICT(user_id,key) DO UPDATE SET value=excluded.value`, userID(r), homeFilterKey, string(b))
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// findFolders lists folders of every drive by a part of their name, for
// choosing what Home takes from. Without one, those at the top.
func (s *server) findFolders(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	top := q == "" || r.URL.Query().Get("top") == "1"
	like := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(q) + "%"
	rows, err := s.Store.DB.Query(`SELECT root, rel FROM files WHERE is_dir=1 AND rel<>'' AND name NOT LIKE '.%'
		AND name LIKE ? ESCAPE '\' AND (NOT ? OR parent_rel='') ORDER BY root, rel LIMIT 100`, like, top)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var root, rel string
		if err := rows.Scan(&root, &rel); err != nil {
			writeErr(w, http.StatusInternalServerError, "internal error")
			return
		}
		out = append(out, join(root, rel))
	}
	if rows.Err() != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"folders": out})
}

// within is a filter made ready for asking: the folders it allows. nil allows
// everything.
type within []works.Key

func (d *Deps) within(list []string) within {
	if len(list) == 0 {
		return nil
	}
	out := within{}
	for _, p := range list {
		if id, ok := strings.CutPrefix(p, "lib:"); ok {
			n, err := strconv.ParseInt(id, 10, 64)
			if err != nil {
				continue
			}
			lib, err := d.Libs.Get(n)
			if err != nil { // gone since it was chosen
				continue
			}
			for _, f := range lib.Folders {
				out = append(out, works.Key{Root: f.Root, Rel: f.Rel})
			}
			continue
		}
		root, rel, _ := strings.Cut(p, "/")
		out = append(out, works.Key{Root: root, Rel: rel})
	}
	return out
}

func (in within) has(k works.Key) bool {
	return in == nil || slices.ContainsFunc(in, func(f works.Key) bool {
		return f.Root == k.Root && (f.Rel == "" || f.Rel == k.Rel || strings.HasPrefix(k.Rel, f.Rel+"/"))
	})
}

// copyOf picks the copy of a work to offer: an allowed one, online if any is.
func (d *Deps) copyOf(sh *ownedWorks, key string, in within) (works.Key, bool) {
	var found works.Key
	ok := false
	for _, c := range sh.copies[key] {
		if !in.has(c.Key) {
			continue
		}
		if _, off := d.offlineVolume(c.Root, c.Rel); !off {
			return c.Key, true
		}
		if !ok {
			found, ok = c.Key, true
		}
	}
	return found, ok
}

// ---- making the rows ----

func (s *server) makeHome(uid int64, day time.Time) ([]homeRow, error) {
	sh, err := s.loadOwned(uid)
	if err != nil {
		return nil, err
	}
	extra, err := s.feedback(uid)
	if err != nil {
		return nil, err
	}
	filter, err := s.homeFilter(uid)
	if err != nil {
		return nil, err
	}
	taste := recommend.Learn(sh.works, extra)
	ranked := recommend.Rank(sh.works, taste, recommend.Seed{User: uid, Day: day})

	rows := []homeRow{}
	// What an earlier row offers is left out of later ones, so rows do not repeat each other.
	shown := map[string]bool{}
	add := func(row homeRow, picks []recommend.Pick) error {
		list, own := filter.Rows[row.ID]
		if !own {
			list = filter.Default
		}
		in := s.within(list)
		// Left out by the filter before the row is cut to length.
		allowed := make([]recommend.Pick, 0, len(picks))
		for _, p := range picks {
			if row.Kind != "trending" && shown[p.Work.Key] { // a ranking stays whole
				continue
			}
			if _, ok := s.copyOf(sh, p.Work.Key, in); ok {
				allowed = append(allowed, p)
			}
		}
		if row.Kind != "new" && row.Kind != "trending" { // those keep their own order
			allowed = recommend.Vary(allowed, rowSize)
		}
		if len(allowed) < rowMin {
			return nil
		}
		for _, p := range allowed[:min(rowSize, len(allowed))] {
			k, _ := s.copyOf(sh, p.Work.Key, in)
			row.keys, row.why = append(row.keys, k), append(row.why, p.Why)
			shown[p.Work.Key] = true
		}
		rows = append(rows, row)
		return nil
	}
	having := func(kind, name string) (out []recommend.Pick) {
		for _, p := range ranked {
			if slices.Contains(p.Work.Terms(), recommend.Term{Kind: kind, Name: name}) {
				out = append(out, p)
			}
		}
		return out
	}

	first := homeRow{ID: "for_you", Kind: "for_you"}
	if len(taste.Own) == 0 {
		first.Name = coldName // nothing to go by yet: the page does not call it "For you"
	}
	if err := add(first, ranked); err != nil {
		return nil, err
	}
	trend, err := s.trendingPicks(ranked)
	if err != nil {
		return nil, err
	}
	if err := add(homeRow{ID: "trending", Kind: "trending"}, trend); err != nil {
		return nil, err
	}
	latest := slices.Clone(ranked)
	slices.SortStableFunc(latest, func(a, b recommend.Pick) int { return cmp.Compare(b.Work.Added, a.Work.Added) })
	for i := range latest {
		latest[i].Why = recommend.Why{Kind: "new"}
	}
	if err := add(homeRow{ID: "new", Kind: "new"}, latest); err != nil {
		return nil, err
	}
	for _, name := range liked(taste, recommend.Voice, 2) {
		if err := add(homeRow{ID: "same_cv:" + name, Kind: "same_cv", Name: name}, having(recommend.Voice, name)); err != nil {
			return nil, err
		}
	}
	if err := s.because(sh, ranked, add); err != nil {
		return nil, err
	}
	for _, name := range liked(taste, recommend.Tag, 2) {
		if err := add(homeRow{ID: "tag:" + name, Kind: "tag", Name: name}, having(recommend.Tag, name)); err != nil {
			return nil, err
		}
	}
	return rows, nil
}

// liked is the up to n names of a kind the user likes best.
func liked(t recommend.Taste, kind string, n int) []string {
	var names []string
	for x, v := range t.Own {
		if x.Kind == kind && v > 0 {
			names = append(names, x.Name)
		}
	}
	slices.SortFunc(names, func(a, b string) int {
		return cmp.Or(cmp.Compare(t.Own[recommend.Term{Kind: kind, Name: b}], t.Own[recommend.Term{Kind: kind, Name: a}]), strings.Compare(a, b))
	})
	return names[:min(n, len(names))]
}

// because adds the works like the one the user enjoyed last.
func (s *server) because(sh *ownedWorks, ranked []recommend.Pick, add func(homeRow, []recommend.Pick) error) error {
	best, at := "", int64(-1)
	for _, w := range sh.works {
		good := w.Favourite || w.Stars >= 4 || (w.Played && (w.Stars == 0 || w.Stars > 2))
		if t := sh.last[w.Key]; good && !w.Blocked && t > at {
			best, at = w.Key, t
		}
	}
	if best == "" {
		return nil
	}
	from := sh.copies[best][0].Key
	like, err := works.Similar(s.Store.DB, from, 4*rowSize, nil, nil)
	if err != nil {
		return err
	}
	byKey := map[string]recommend.Pick{}
	for _, p := range ranked {
		byKey[p.Work.Key] = p
	}
	var picks []recommend.Pick
	for _, m := range like {
		p, ok := byKey[sh.workOf(m.Root, m.Rel)]
		if !ok {
			continue
		}
		if len(m.Why) > 0 {
			name, _ := shownTerm(m.Why[0].Kind, m.Why[0].Name, m.Why[0].Alt)
			p.Why = recommend.Why{Kind: m.Why[0].Kind, Name: name}
		}
		picks = append(picks, p)
	}
	return add(homeRow{ID: "because:" + best, Kind: "because", about: from}, picks)
}

// ---- answering ----

// homeSigns sum up what the rows were made from: hard changes are shown at
// once, soft ones (marks) a little later.
func (d *Deps) homeSigns(uid int64) (hard, soft string, err error) {
	err = d.Store.DB.QueryRow(`SELECT
		COALESCE((SELECT value FROM user_settings WHERE user_id=?1 AND key=?2),'')
			||'|'||COALESCE((SELECT group_concat(name) FROM blocked_tags WHERE user_id=?1),'')
			||'|'||(SELECT limited FROM users WHERE id=?1)||COALESCE((SELECT group_concat(root||'/'||rel, '//') FROM account_folders WHERE user_id=?1),''),
		(SELECT count(*)||','||total(added_at) FROM favorites WHERE user_id=?1)
			||'|'||(SELECT count(*)||','||total(stars*rowid) FROM ratings WHERE user_id=?1)
			||'|'||(SELECT count(*)||','||total(plays) FROM play_history WHERE user_id=?1)
			||'|'||(SELECT count(*) FROM watched WHERE user_id=?1)
			||'|'||(SELECT count(*)||','||total(weight) FROM taste_terms WHERE user_id=?1)
			||'|'||(SELECT total(at) FROM ranking_tries)`, uid, homeFilterKey).Scan(&hard, &soft)
	return hard, soft, err
}

func (s *server) homeRows(uid int64, now time.Time) ([]homeRow, error) {
	hard, soft, err := s.homeSigns(uid)
	if err != nil {
		return nil, err
	}
	day := now.Format(time.DateOnly)
	s.home.mu.Lock()
	defer s.home.mu.Unlock()
	if m := s.home.made[uid]; m != nil && m.day == day && m.hard == hard {
		if m.soft == soft {
			return m.rows, nil
		}
		if m.stale.IsZero() {
			m.stale = now.Add(homeRenew)
		}
		if now.Before(m.stale) {
			return m.rows, nil
		}
	}
	rows, err := s.makeHome(uid, now)
	if err != nil {
		return nil, err
	}
	if s.home.made == nil {
		s.home.made = map[int64]*homeMade{}
	}
	delete(s.home.made, uid)
	if len(rows) > 0 { // nothing yet: the library may still be read in
		s.home.made[uid] = &homeMade{day: day, hard: hard, soft: soft, rows: rows}
	}
	return rows, nil
}

// homeOut is a row as sent. The page words titles and reasons itself, so SFW
// mode can leave names out.
type homeOut struct {
	homeRow
	About   *Entry                   `json:"about,omitempty"`
	Entries []Entry                  `json:"entries"`
	Why     map[string]recommend.Why `json:"why"` // by the entry's path
}

func (s *server) getHome(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	rows, err := s.homeRows(uid, time.Now())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	var all []works.Key
	seen := map[works.Key]bool{}
	for _, row := range rows {
		for _, k := range append(slices.Clone(row.keys), row.about) {
			if k.Root != "" && !seen[k] {
				seen[k] = true
				all = append(all, k)
			}
		}
	}
	entries, err := s.entriesOf(uid, all)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	out := []homeOut{}
	for _, row := range rows {
		o := homeOut{homeRow: row, Entries: []Entry{}, Why: map[string]recommend.Why{}}
		if e, ok := entries[row.about]; ok {
			o.About = &e
		}
		for i, k := range row.keys {
			if e, ok := entries[k]; ok {
				o.Entries = append(o.Entries, e)
				o.Why[e.Path] = row.why[i]
			}
		}
		if len(o.Entries) > 0 {
			out = append(out, o)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"rows": out})
}
