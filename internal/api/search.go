package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/fold"
	"github.com/davidho/media-explorer/internal/media"
	"github.com/davidho/media-explorer/internal/metadata"
)

const (
	searchDefault = 200
	searchMax     = 1000
	trigramMin    = 3 // shortest term the trigram index can match
	maxTerms      = 40
)

// registerSearch adds what belongs to searching besides GET /api/search.
func (s *server) registerSearch(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/searches", s.listSaved)
	mux.HandleFunc("PUT /api/searches", s.putSaved)
	mux.HandleFunc("DELETE /api/searches/{id}", s.deleteSaved)
	mux.HandleFunc("GET /api/blocked", s.getBlocked)
	mux.HandleFunc("PUT /api/blocked", s.putBlocked)
	mux.HandleFunc("POST /api/adult", s.adult)
	mux.HandleFunc("POST /api/lengths", s.folderLengths)
}

type searchResponse struct {
	Entries   []Entry `json:"entries"`
	Truncated bool    `json:"truncated"`
	Total     int     `json:"total"`            // everything that matches, not only what is sent
	Hidden    int     `json:"hidden,omitempty"` // matches left out for a blocked tag
}

// ftsPhrase quotes term as an FTS5 phrase.
func ftsPhrase(term string) string {
	return `"` + strings.ReplaceAll(term, `"`, `""`) + `"`
}

// likeContains is a LIKE pattern (ESCAPE '\') matching names containing term.
func likeContains(term string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(term) + "%"
}

// bounds is a range with both ends included; 0 leaves an end open.
type bounds struct{ from, to float64 }

func (b bounds) set() bool            { return b.from > 0 || b.to > 0 }
func (b bounds) holds(v float64) bool { return v > 0 && v >= b.from && (b.to == 0 || v <= b.to) }

// How far the user is with something.
const (
	progressNew     = "new"
	progressStarted = "started"
	progressDone    = "finished"
)

// searchFilters is everything a search can ask for besides its folder. Within
// one kind of term all the names must be there, or with the kind in any, one
// of them; the other lists always mean "one of these".
type searchFilters struct {
	q             string
	kinds         []string
	tags, notTags []string        // none of notTags
	terms         []metadata.Term // people, circles and series
	any           []string        // kinds of which one name is enough
	released      []string        // YYYY, YYYY-MM or YYYY-MM-DD
	ages, langs   []string        // "" is a work without a known age rating
	rating        bounds          // DLsite's, 0 to 5
	stars         bounds          // the user's
	minutes       bounds
	progress      []string
	subs          bool // has subtitle files
	favorite      bool
	uid           int64 // whose favourites, stars and progress
}

func (s searchFilters) empty() bool {
	return s.q == "" && len(s.kinds)+len(s.tags)+len(s.notTags)+len(s.terms)+len(s.released)+len(s.ages)+len(s.langs)+len(s.progress) == 0 &&
		!s.rating.set() && !s.stars.set() && !s.minutes.set() && !s.subs && !s.favorite
}

// searchWhere builds the WHERE clause for a search: every word must match the
// name (trigram index for 3+ characters, LIKE below that) or the looked-up
// details (title, code, tags, people), and every filter must hold. Hidden
// files, progress, playing time and subtitles are checked on the rows found
// (see searchHits).
func searchWhere(sf searchFilters, root *config.Root, rel string) (string, []any) {
	var conds []string
	var args []any
	const inWork = `SELECT x.id FROM works w CROSS JOIN files x ON x.root=w.root AND x.rel=w.rel
		WHERE w.state='ok' AND w.search LIKE ? ESCAPE '\'`
	// The index and the details hold every character in one form (fold).
	for _, t := range strings.Fields(fold.String(sf.q)) {
		like := likeContains(strings.ToLower(t))
		if utf8.RuneCountInString(t) >= trigramMin {
			conds = append(conds, `f.id IN (SELECT rowid FROM files_fts WHERE files_fts MATCH ? UNION `+inWork+`)`)
			args = append(args, ftsPhrase(t), like)
		} else {
			conds = append(conds, `f.id IN (SELECT rowid FROM files_fts WHERE name LIKE ? ESCAPE '\' UNION `+inWork+`)`)
			args = append(args, likeContains(t), like)
		}
	}
	if len(sf.kinds) > 0 {
		conds = append(conds, `f.kind IN (?`+strings.Repeat(`,?`, len(sf.kinds)-1)+`)`)
		for _, k := range sf.kinds {
			args = append(args, k)
		}
	}
	// Details belong to the folder of a work. Its files match too once
	// folders are left out of the results; otherwise every track of every
	// work would bury the works.
	inside := len(sf.kinds) > 0 && !slices.Contains(sf.kinds, string(media.KindDir))
	add := func(kind string, names []string, not, inside bool) {
		if len(names) == 0 {
			return
		}
		sets := [][]string{names}
		if !not && !slices.Contains(sf.any, kind) {
			sets = nil // each name on its own
			for _, n := range names {
				sets = append(sets, []string{n})
			}
		}
		for _, names := range sets {
			c, a := termCond(kind, names, inside)
			if not {
				c = `NOT ` + c
			}
			conds, args = append(conds, c), append(args, a...)
		}
	}
	add(metadata.KindTag, sf.tags, false, inside)
	add(metadata.KindTag, sf.notTags, true, true)
	for _, k := range metadata.Kinds {
		var names []string
		for _, t := range sf.terms {
			if t.Kind == k {
				names = append(names, t.Name)
			}
		}
		add(k, names, false, inside)
	}
	if wc, wa := workWhere(sf); len(wc) > 0 {
		c, a := workCond(wc, wa, inside)
		conds, args = append(conds, c), append(args, a...)
	}
	if sf.favorite {
		conds = append(conds, `(f.root, f.rel) IN (SELECT root, rel FROM favorites WHERE user_id=?)`)
		args = append(args, sf.uid)
	}
	if sf.stars.set() {
		to := sf.stars.to
		if to == 0 {
			to = 5
		}
		conds = append(conds, `(f.root, f.rel) IN (SELECT root, rel FROM ratings WHERE user_id=? AND stars BETWEEN ? AND ?)`)
		args = append(args, sf.uid, sf.stars.from, to)
	}
	if sf.minutes.set() || sf.subs || len(sf.progress) > 0 {
		conds = append(conds, `f.kind IN ('dir','audio','video')`)
	}
	if root != nil {
		conds = append(conds, `f.root = ?`)
		args = append(args, root.Name)
		if rel != "" {
			// Everything under rel/: '0' is the byte after '/'.
			conds = append(conds, `f.rel >= ? AND f.rel < ?`)
			args = append(args, rel+"/", rel+"0")
		}
	}
	if len(conds) == 0 {
		return `1`, nil
	}
	return strings.Join(conds, " AND "), args
}

// workAge is the age rating of a work h with facts k: JAV has none to look up.
const workAge = `CASE WHEN h.source='r18' THEN 'adult' ELSE COALESCE(k.age, '') END`

// workWhere is what a search asks of a work itself, for workCond.
func workWhere(sf searchFilters) (conds []string, args []any) {
	if len(sf.released) > 0 {
		var or []string
		for _, when := range sf.released {
			or = append(or, `(h.released >= ? AND h.released < ?)`)
			args = append(args, when, when+"~") // "~" sorts after every digit and dash
		}
		conds = append(conds, `(`+strings.Join(or, ` OR `)+`)`)
	}
	if len(sf.ages) > 0 {
		b, _ := json.Marshal(sf.ages)
		conds, args = append(conds, workAge+` IN `+idSet), append(args, string(b))
	}
	if len(sf.langs) > 0 {
		var or []string
		for _, l := range sf.langs {
			or = append(or, `instr(k.langs, ?) > 0`)
			args = append(args, ","+l+",")
		}
		conds = append(conds, `(`+strings.Join(or, ` OR `)+`)`)
	}
	if sf.rating.set() {
		to := sf.rating.to
		if to == 0 {
			to = 5
		}
		conds = append(conds, `h.rating > 0 AND h.rating BETWEEN ? AND ?`)
		args = append(args, sf.rating.from, to)
	}
	return conds, args
}

func validKind(k string) bool {
	switch media.Kind(k) {
	case media.KindDir, media.KindImage, media.KindVideo, media.KindAudio, media.KindSubtitle, media.KindOther:
		return true
	}
	return false
}

// trimAll trims a list of values and drops empty ones.
func trimAll(in []string) []string {
	var out []string
	for _, v := range in {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// boundsOf reads a range from two parameters, each empty or within 0 to top.
func boundsOf(qs url.Values, from, to string, top float64) (bounds, error) {
	var out bounds
	for _, p := range []struct {
		name string
		dst  *float64
	}{{from, &out.from}, {to, &out.to}} {
		v := qs.Get(p.name)
		if v == "" {
			continue
		}
		n, err := strconv.ParseFloat(v, 64)
		if err != nil || !(n >= 0 && n <= top) {
			return out, errors.New(p.name + " must be between 0 and " + strconv.FormatFloat(top, 'f', -1, 64))
		}
		*p.dst = n
	}
	if out.to > 0 && out.from > out.to {
		return out, errors.New(from + " is more than " + to)
	}
	return out, nil
}

// searchFiltersOf reads the filters of a request.
func searchFiltersOf(qs url.Values, uid int64) (searchFilters, error) {
	sf := searchFilters{q: strings.TrimSpace(qs.Get("q")), tags: trimAll(qs["tag"]), notTags: trimAll(qs["notag"]),
		any: trimAll(strings.Split(qs.Get("any"), ",")), released: trimAll(qs["released"]), ages: qs["age"], langs: trimAll(qs["lang"]),
		subs: qs.Get("subs") == "1", favorite: qs.Get("favorite") == "1", uid: uid}
	var err error
	if sf.stars, err = boundsOf(qs, "stars", "starsTo", 5); err != nil {
		return sf, err
	}
	if v := qs.Get("stars"); v == "0" {
		return sf, errors.New("stars must be 1 to 5")
	}
	if sf.rating, err = boundsOf(qs, "rating", "ratingTo", 5); err != nil {
		return sf, err
	}
	if sf.minutes, err = boundsOf(qs, "minutes", "minutesTo", 1e6); err != nil {
		return sf, err
	}
	for _, k := range metadata.Kinds {
		if k != metadata.KindTag {
			for _, n := range trimAll(qs[k]) {
				sf.terms = append(sf.terms, metadata.Term{Kind: k, Name: n})
			}
		}
	}
	for _, k := range sf.any {
		if !slices.Contains(metadata.Kinds, k) {
			return sf, errors.New("any names kinds of terms")
		}
	}
	for _, v := range sf.released {
		if !releasedRe.MatchString(v) {
			return sf, errors.New("released must be a year, a month (2025-08) or a day")
		}
	}
	for i, a := range sf.ages {
		switch a {
		case "unknown":
			sf.ages[i] = ""
		case metadata.AgeAll, metadata.AgeR15, metadata.AgeAdult:
		default:
			return sf, errors.New("age must be all, r15, adult or unknown")
		}
	}
	// kind is one kind or several with commas between them.
	for _, k := range trimAll(strings.Split(qs.Get("kind"), ",")) {
		if !validKind(k) {
			return sf, errors.New("invalid kind")
		}
		sf.kinds = append(sf.kinds, k)
	}
	for _, p := range trimAll(strings.Split(qs.Get("progress"), ",")) {
		if p != progressNew && p != progressStarted && p != progressDone {
			return sf, errors.New("progress must be new, started or finished")
		}
		sf.progress = append(sf.progress, p)
	}
	// The older way to ask for the same.
	switch qs.Get("watched") {
	case "":
	case "yes":
		sf.progress = []string{progressDone}
	case "no":
		sf.progress = []string{progressNew, progressStarted}
	default:
		return sf, errors.New("watched must be yes or no")
	}
	if sf.empty() {
		return sf, errors.New("q or a filter is required")
	}
	if len(sf.tags)+len(sf.notTags)+len(sf.terms) > maxTerms || len(strings.Fields(sf.q)) > maxTerms || len(sf.released) > maxTerms || len(sf.langs) > maxTerms {
		return sf, errors.New("too many filters")
	}
	return sf, nil
}

func (s *server) search(w http.ResponseWriter, r *http.Request) {
	qs := r.URL.Query()
	sf, err := searchFiltersOf(qs, userID(r))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ord := searchSort{key: qs.Get("sort"), desc: qs.Get("order") == "desc", seed: qs.Get("seed")}
	if ord.key == "" {
		ord.key = "name"
	}
	if searchKeys[ord.key] == "" {
		writeErr(w, http.StatusBadRequest, "invalid sort")
		return
	}
	limit, ok := queryLimit(r, searchDefault, searchMax)
	if !ok {
		writeErr(w, http.StatusBadRequest, "limit must be 1..1000")
		return
	}
	var scope *config.Root
	var rel string
	if in := qs.Get("in"); in != "" {
		root, rl, code, msg := s.resolveDir(in)
		if code != 0 {
			writeErr(w, code, msg)
			return
		}
		scope, rel = &root, rl
	}
	where, args := searchWhere(sf, scope, rel)
	hits, hidden, err := s.searchHits(r.Context(), sf, where, args, ord, qs.Get("blocked") == "show")
	if err != nil {
		if r.Context().Err() == nil { // else a newer search called this one off
			writeErr(w, http.StatusInternalServerError, "internal error")
		}
		return
	}
	total := len(hits)
	hits = firstHits(hits, limit, ord)
	ids, keys := make([]int64, len(hits)), make([]string, len(hits))
	for i, h := range hits {
		ids[i], keys[i] = h.id, join(h.root, h.rel)
	}
	entries := []Entry{}
	if len(ids) > 0 {
		rows, err := s.Store.Select(r.Context(), `f.id IN `+idSet, "", []any{idsJSON(ids)}, 0, nil)
		if err == nil {
			entries, err = s.inOrder(sf.uid, rows, keys)
		}
		if err != nil {
			if r.Context().Err() == nil {
				writeErr(w, http.StatusInternalServerError, "internal error")
			}
			return
		}
	}
	writeJSON(w, http.StatusOK, searchResponse{Entries: entries, Truncated: total > limit, Total: total, Hidden: hidden})
}
