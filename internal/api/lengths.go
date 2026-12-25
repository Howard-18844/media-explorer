package api

import (
	"context"
	"database/sql"
	"net/http"
	"strconv"
	"strings"
)

// ---- playing time of folders ----

const maxLengthsAsk = 20000

// lengthsEach is up to how many folders are added up one by one; past it one
// pass over every file is quicker.
const lengthsEach = 400

// folderRef is a folder whose playing time is wanted.
type folderRef struct {
	id        int64
	root, rel string
}

// lengths adds up the playing time (ms) of the audio and video below folders.
// Ones with nothing timed below are absent.
func (d *Deps) lengths(ctx context.Context, dirs []folderRef) (map[int64]int64, error) {
	out := map[int64]int64{}
	if len(dirs) == 0 {
		return out, nil
	}
	if len(dirs) <= lengthsEach {
		ids := make([]int64, len(dirs))
		for i, f := range dirs {
			ids[i] = f.id
		}
		err := d.eachRow(`SELECT p.id, (SELECT COALESCE(SUM(c.duration_ms), 0) FROM files c`+d.indexedBy("files_lengths")+` WHERE c.root=p.root
				AND c.rel > p.rel || '/' AND c.rel < p.rel || '0' AND `+mediaWhere+`)
			FROM files p WHERE p.id IN `+idSet, ids, func(rows *sql.Rows) error {
			var id, ms int64
			if err := rows.Scan(&id, &ms); err != nil {
				return err
			}
			if ms > 0 {
				out[id] = ms
			}
			return nil
		})
		return out, err
	}
	want := make(map[string]int64, len(dirs)) // pathKey -> id
	for _, f := range dirs {
		want[pathKey(f.root, f.rel)] = f.id
	}
	rows, err := d.Store.DB.QueryContext(ctx, `SELECT c.root, c.rel, c.duration_ms FROM files c`+d.indexedBy("files_lengths")+` WHERE c.duration_ms > 0 AND `+mediaWhere)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var root, rel string
		var ms int64
		if err := rows.Scan(&root, &rel, &ms); err != nil {
			return nil, err
		}
		k := pathKey(root, rel)
		for i := strings.LastIndexByte(k, '/'); i > len(root); i = strings.LastIndexByte(k[:i], '/') {
			if id, ok := want[k[:i]]; ok {
				out[id] += ms
			}
		}
	}
	return out, rows.Err()
}

// folderLengths answers the playing time of folders by id, for sorting a
// listing by it: a listing itself only knows the length of files.
func (s *server) folderLengths(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	if len(in.IDs) > maxLengthsAsk {
		writeErr(w, http.StatusBadRequest, "too many at once")
		return
	}
	var dirs []folderRef
	err := s.eachRow(`SELECT f.id, f.root, f.rel FROM files f WHERE f.id IN `+idSet+` AND f.is_dir=1`, in.IDs, func(rows *sql.Rows) error {
		var f folderRef
		err := rows.Scan(&f.id, &f.root, &f.rel)
		dirs = append(dirs, f)
		return err
	})
	var ms map[int64]int64
	if err == nil {
		ms, err = s.lengths(r.Context(), dirs)
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	out := make(map[string]int64, len(ms))
	for id, v := range ms {
		out[strconv.FormatInt(id, 10)] = v
	}
	writeJSON(w, http.StatusOK, map[string]any{"ms": out})
}
