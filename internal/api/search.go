package api

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/media"
)

const (
	searchDefault = 200
	searchMax     = 1000
	trigramMin    = 3 // shortest term the trigram index can match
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

// searchWhere builds the WHERE clause for a search: every term must match
// the name (trigram index for 3+ characters, LIKE below that), plus the kind,
// tag and folder filters.
func searchWhere(q, kind, tag string, root *config.Root, rel string) (string, []any) {
	var conds []string
	var args []any
	var phrases []string
	for _, t := range strings.Fields(q) {
		if utf8.RuneCountInString(t) >= trigramMin {
			phrases = append(phrases, ftsPhrase(t))
		} else {
			conds = append(conds, `f.name LIKE ? ESCAPE '\'`)
			args = append(args, likeContains(t))
		}
	}
	if len(phrases) > 0 {
		conds = append([]string{`f.id IN (SELECT rowid FROM files_fts WHERE files_fts MATCH ?)`}, conds...)
		args = append([]any{strings.Join(phrases, " AND ")}, args...)
	}
	if kind != "" {
		conds = append(conds, `f.kind = ?`)
		args = append(args, kind)
	}
	if tag != "" {
		conds = append(conds, `EXISTS(SELECT 1 FROM file_tags ft JOIN tags t ON t.id=ft.tag_id
			WHERE ft.root=f.root AND ft.rel=f.rel AND t.name=?)`)
		args = append(args, tag)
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

func (s *server) search(w http.ResponseWriter, r *http.Request) {
	qs := r.URL.Query()
	q, kind, tag, in := strings.TrimSpace(qs.Get("q")), qs.Get("kind"), strings.TrimSpace(qs.Get("tag")), qs.Get("in")
	if q == "" && kind == "" && tag == "" {
		writeErr(w, http.StatusBadRequest, "q, kind or tag is required")
		return
	}
	if kind != "" && !validKind(kind) {
		writeErr(w, http.StatusBadRequest, "invalid kind")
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
	where, args := searchWhere(q, kind, tag, scope, rel)
	offline := s.offlineFunc()
	// Folders first, then names; one extra row tells whether there are more.
	rows, err := s.Store.Select(r.Context(), where, `f.is_dir DESC, f.name COLLATE NOCASE, f.id`, args, limit+1,
		func(f index.FileRow) bool { return !offline(f) })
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
