package api

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/davidho/media-explorer/internal/metadata"
)

// ---- SFW mode: what is not for everyone's eyes ----

const maxAdultAsk = 5000

// adult answers which of the given files (by id, as thumbnails name them) and
// paths belong to works not rated for all ages. The page asks only while SFW
// mode is on, so listings carry nothing for it.
func (s *server) adult(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs   []int64  `json:"ids"`
		Paths []string `json:"paths"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	if len(in.IDs)+len(in.Paths) > maxAdultAsk {
		writeErr(w, http.StatusBadRequest, "too many at once")
		return
	}
	at := map[int64]string{}
	all := append([]string{}, in.Paths...)
	err := s.eachRow(`SELECT id, root || '/' || rel FROM files WHERE id IN `+idSet, in.IDs, func(rows *sql.Rows) error {
		var id int64
		var p string
		err := rows.Scan(&id, &p)
		at[id] = p
		all = append(all, p)
		return err
	})
	var is map[string]bool
	if err == nil {
		is, err = s.adultPaths(all)
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	ids, paths := []int64{}, []string{}
	for _, id := range in.IDs {
		if is[at[id]] {
			ids = append(ids, id)
		}
	}
	for _, p := range in.Paths {
		if is[p] {
			paths = append(paths, p)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ids": ids, "paths": paths})
}

// adultPaths reports which paths ("<root>/<rel>") are adult. The nearest work
// at or above a path decides by its age rating; one without a rating, and what
// lies in a folder of ASMR or JAV works, counts as adult.
func (d *Deps) adultPaths(paths []string) (map[string]bool, error) {
	// Every path with the folders above it, each once.
	asked := map[string]bool{}
	pairs := [][2]string{}
	for _, p := range paths {
		root, rel, _ := strings.Cut(p, "/")
		for rel != "" && !asked[root+"/"+rel] {
			asked[root+"/"+rel] = true
			pairs = append(pairs, [2]string{root, rel})
			i := strings.LastIndexByte(rel, '/')
			if i < 0 {
				break
			}
			rel = rel[:i]
		}
	}
	b, err := json.Marshal(pairs)
	if err != nil {
		return nil, err
	}
	// A code without details (not found on the site) still says what it is.
	rows, err := d.Store.DB.Query(`SELECT w.root || '/' || w.rel, w.source='dlsite' AND COALESCE(k.age, '')='all'
		FROM json_each(?) j CROSS JOIN works w ON w.root=json_extract(j.value,'$[0]') AND w.rel=json_extract(j.value,'$[1]')
		LEFT JOIN work_facts k ON k.code=w.code WHERE w.state='ok' OR w.code<>''`, string(b))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	safe := map[string]bool{} // of each work found
	for rows.Next() {
		var p string
		var ok bool
		if err := rows.Scan(&p, &ok); err != nil {
			return nil, err
		}
		safe[p] = ok
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	words := d.AdultFolders
	if len(words) == 0 {
		words = []string{"asmr", "jav"}
	}
	out := make(map[string]bool, len(paths))
next:
	for _, p := range paths {
		for at := p; ; {
			if ok, work := safe[at]; work {
				out[p] = !ok
				continue next
			}
			i := strings.LastIndexByte(at, '/')
			if i < 0 {
				break
			}
			at = at[:i]
		}
		out[p] = metadata.Shelved(p, words)
	}
	return out, nil
}
