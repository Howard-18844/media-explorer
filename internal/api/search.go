package api

import (
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/fold"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/media"
	"github.com/davidho/media-explorer/internal/metadata"
)

const (
	searchDefault = 200
	searchMax     = 1000
	trigramMin    = 3 // shortest term the trigram index can match
	maxTerms      = 40
)

type searchResponse struct {
	Entries   []Entry `json:"entries"`
	Truncated bool    `json:"truncated"`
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

// searchFilters is everything a search can ask for besides its folder.
type searchFilters struct {
	q             string
	kinds         []string
	tags, notTags []string        // all of tags, none of notTags
	terms         []metadata.Term // people, circles and series: all of them
	released      string          // YYYY, YYYY-MM or YYYY-MM-DD
	favorite      bool
	stars         int   // at least this many
	uid           int64 // whose favourites and stars
}

func (s searchFilters) empty() bool {
	return s.q == "" && len(s.kinds) == 0 && len(s.tags) == 0 && len(s.notTags) == 0 && len(s.terms) == 0 && s.released == "" && !s.favorite && s.stars == 0
}

// searchWhere builds the WHERE clause for a search: every word must match the
// name (trigram index for 3+ characters, LIKE below that) or the looked-up
// details (title, code, tags, people), and every filter must hold.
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
	inside := len(sf.kinds) > 0 && indexOf(sf.kinds, string(media.KindDir)) < 0
	add := func(kind string, names []string, not, inside bool) {
		for _, n := range names {
			c, a := termCond(kind, n, inside)
			if not {
				c = `NOT ` + c
			}
			conds, args = append(conds, c), append(args, a...)
		}
	}
	add(metadata.KindTag, sf.tags, false, inside)
	add(metadata.KindTag, sf.notTags, true, true)
	for _, t := range sf.terms {
		add(t.Kind, []string{t.Name}, false, inside)
	}
	if sf.released != "" {
		c, a := releasedCond(sf.released, inside)
		conds, args = append(conds, c), append(args, a...)
	}
	if sf.favorite {
		conds = append(conds, `EXISTS(SELECT 1 FROM favorites v WHERE v.user_id=? AND v.root=f.root AND v.rel=f.rel)`)
		args = append(args, sf.uid)
	}
	if sf.stars > 0 {
		conds = append(conds, `(f.root, f.rel) IN (SELECT root, rel FROM ratings WHERE user_id=? AND stars>=?)`)
		args = append(args, sf.uid, sf.stars)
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
	// Hidden files and anything inside a hidden folder, as listings hide them.
	conds = append(conds, `f.name NOT LIKE '.%'`, `f.rel NOT LIKE '.%'`, `f.rel NOT LIKE '%/.%'`)
	return strings.Join(conds, " AND "), args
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

func (s *server) search(w http.ResponseWriter, r *http.Request) {
	qs := r.URL.Query()
	in := qs.Get("in")
	sf := searchFilters{q: strings.TrimSpace(qs.Get("q")), tags: trimAll(qs["tag"]), notTags: trimAll(qs["notag"]),
		released: qs.Get("released"), favorite: qs.Get("favorite") == "1", uid: userID(r)}
	if v := qs.Get("stars"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 5 {
			writeErr(w, http.StatusBadRequest, "stars must be 1 to 5")
			return
		}
		sf.stars = n
	}
	for _, k := range metadata.Kinds {
		if k != metadata.KindTag {
			for _, n := range trimAll(qs[k]) {
				sf.terms = append(sf.terms, metadata.Term{Kind: k, Name: n})
			}
		}
	}
	if sf.released != "" && !releasedRe.MatchString(sf.released) {
		writeErr(w, http.StatusBadRequest, "released must be a year, a month (2025-08) or a day")
		return
	}
	// kind is one kind or several with commas between them.
	for _, k := range trimAll(strings.Split(qs.Get("kind"), ",")) {
		if !validKind(k) {
			writeErr(w, http.StatusBadRequest, "invalid kind")
			return
		}
		sf.kinds = append(sf.kinds, k)
	}
	watched := qs.Get("watched")
	if watched != "" && watched != "yes" && watched != "no" {
		writeErr(w, http.StatusBadRequest, "watched must be yes or no")
		return
	}
	if sf.empty() && watched == "" {
		writeErr(w, http.StatusBadRequest, "q or a filter is required")
		return
	}
	if len(sf.tags)+len(sf.notTags)+len(sf.terms) > maxTerms || len(strings.Fields(sf.q)) > maxTerms {
		writeErr(w, http.StatusBadRequest, "too many filters")
		return
	}
	limit, ok := queryLimit(r, searchDefault, searchMax)
	if !ok {
		writeErr(w, http.StatusBadRequest, "limit must be 1..1000")
		return
	}
	var scope *config.Root
	var rel string
	if in != "" {
		root, rl, code, msg := s.resolveDir(in)
		if code != 0 {
			writeErr(w, code, msg)
			return
		}
		scope, rel = &root, rl
	}
	where, args := searchWhere(sf, scope, rel)
	offline := s.offlineFunc()
	keep := func(f index.FileRow) bool { return !offline(f) }
	if watched != "" {
		ok, err := s.watchedFilter(sf.uid, watched == "yes")
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "internal error")
			return
		}
		keep = func(f index.FileRow) bool { return !offline(f) && ok(f) }
	}
	// Folders first, then names; one extra row tells whether there are more.
	rows, err := s.Store.Select(r.Context(), where, `f.is_dir DESC, f.name COLLATE NOCASE, f.id`, args, limit+1, keep)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	truncated := len(rows) > limit
	if truncated {
		rows = rows[:limit]
	}
	entries, err := buildEntries(s.Deps, userID(r), rows, sortSpec{Key: "name", DirsFirst: true})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	for i, f := range rows { // buildEntries sorted rows in step with entries
		entries[i].Location = join(f.Root, f.ParentRel)
	}
	writeJSON(w, http.StatusOK, searchResponse{Entries: entries, Truncated: truncated})
}
