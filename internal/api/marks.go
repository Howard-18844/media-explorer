package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/media"
	"github.com/davidho/media-explorer/internal/volumes"
)

// ---- watched and favourites ----

// registerMarks adds the watched and favourites routes.
func (s *server) registerMarks(mux *http.ServeMux) {
	mux.HandleFunc("PUT /api/watched", s.putWatched)
	mux.HandleFunc("PUT /api/favorite", s.putFavorite)
	mux.HandleFunc("GET /api/favorites", s.listFavorites)
}

// mediaWhere matches the audio and video files (aliased c) that count towards
// a folder being watched: not its cover clip, nothing hidden. The first two
// terms are spelled like the files_lengths index so it can be used.
const mediaWhere = `c.is_dir=0 AND c.kind IN ('audio','video')
	AND (c.name NOT LIKE 'cover.%' OR c.name LIKE 'cover.%.%') AND c.name NOT LIKE '.%' AND c.rel NOT LIKE '.%' AND c.rel NOT LIKE '%/.%'
	AND NOT EXISTS(SELECT 1 FROM cover_files a WHERE a.root=c.root AND a.rel=c.rel)`

// markSet is one user's watched files and favourites.
type markSet struct {
	watched map[string]bool // pathKey of a watched file
	below   map[string]int  // pathKey of a folder -> watched media files anywhere below it
	fav     map[string]bool
	stars   map[string]int
}

// userMarks loads the user's marks (none for uid 0). Files that have gone are
// left out, so a folder never counts more watched files than it holds.
func (d *Deps) userMarks(uid int64) (markSet, error) {
	m := markSet{watched: map[string]bool{}, below: map[string]int{}, fav: map[string]bool{}, stars: map[string]int{}}
	if uid == 0 {
		return m, nil
	}
	rows, err := d.Store.DB.Query(`SELECT c.root, c.rel, (`+mediaWhere+`) FROM watched w
		JOIN files c ON c.root=w.root AND c.rel=w.rel WHERE w.user_id=?`, uid)
	if err != nil {
		return m, err
	}
	defer rows.Close()
	for rows.Next() {
		var root, rel string
		var counts bool
		if err := rows.Scan(&root, &rel, &counts); err != nil {
			return m, err
		}
		m.watched[pathKey(root, rel)] = true
		if !counts {
			continue
		}
		for i := strings.LastIndexByte(rel, '/'); i > 0; i = strings.LastIndexByte(rel[:i], '/') {
			m.below[pathKey(root, rel[:i])]++
		}
	}
	if err := rows.Err(); err != nil {
		return m, err
	}
	favs, err := d.Store.DB.Query(`SELECT root, rel FROM favorites WHERE user_id=?`, uid)
	if err != nil {
		return m, err
	}
	defer favs.Close()
	for favs.Next() {
		var root, rel string
		if err := favs.Scan(&root, &rel); err != nil {
			return m, err
		}
		m.fav[pathKey(root, rel)] = true
	}
	if err := favs.Err(); err != nil {
		return m, err
	}
	stars, err := d.Store.DB.Query(`SELECT root, rel, stars FROM ratings WHERE user_id=?`, uid)
	if err != nil {
		return m, err
	}
	defer stars.Close()
	for stars.Next() {
		var root, rel string
		var n int
		if err := stars.Scan(&root, &rel, &n); err != nil {
			return m, err
		}
		m.stars[pathKey(root, rel)] = n
	}
	return m, stars.Err()
}

// mediaTotals counts the media files below each of the folders ids.
func (d *Deps) mediaTotals(ids []int64) (map[int64]int, error) {
	out := make(map[int64]int, len(ids))
	err := d.eachRow(`SELECT p.id, (SELECT COUNT(*) FROM files c WHERE c.root=p.root
			AND c.rel > p.rel || '/' AND c.rel < p.rel || '0' AND `+mediaWhere+`)
		FROM files p WHERE p.id IN `+idSet, ids, func(rows *sql.Rows) error {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return err
		}
		out[id] = n
		return nil
	})
	return out, err
}

// marked is a file or folder a mark applies to.
type marked struct {
	root string
	row  index.FileRow
}

// markTargets resolves the paths of a mark request ({path} or {paths}). With
// several, the ones that have gone or cannot take the mark are passed over;
// a single one is answered with its error.
func (s *server) markTargets(w http.ResponseWriter, p string, paths []string, ok func(index.FileRow) bool) ([]marked, bool) {
	if len(paths) == 0 {
		paths = []string{p}
	}
	var out []marked
	for _, p := range paths {
		root, row, code, msg := s.resolveEntry(p)
		if code == 0 && !ok(row) {
			code, msg = http.StatusBadRequest, "not an audio or video file"
		}
		if code == http.StatusInternalServerError || (code != 0 && len(paths) == 1) {
			writeErr(w, code, msg)
			return nil, false
		}
		if code == 0 {
			out = append(out, marked{root.Name, row})
		}
	}
	return out, true
}

// requestErr is a failure the user can do something about.
type requestErr struct {
	code int
	msg  string
}

func (e requestErr) Error() string { return e.msg }

// inTx runs fn in a transaction and answers 204, the code of a requestErr, or
// 500 when it fails.
func (s *server) inTx(w http.ResponseWriter, fn func(tx *sql.Tx) error) {
	tx, err := s.Store.DB.Begin()
	if err == nil {
		defer tx.Rollback()
		if err = fn(tx); err == nil {
			err = tx.Commit()
		}
	}
	var re requestErr
	if errors.As(err, &re) {
		writeErr(w, re.code, re.msg)
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// setWatched marks a file, or every media file below a folder, as watched or
// not. Marking as watched also forgets the saved position.
func setWatched(tx *sql.Tx, uid int64, m marked, on bool) error {
	// The rows the mark applies to, for tables keyed by (root, rel).
	where, sel, args := `root=? AND rel=?`, `c.root=? AND c.rel=?`, []any{m.root, m.row.Rel}
	if m.row.IsDir {
		where, args = `root=? AND rel > ? AND rel < ?`, []any{m.root, m.row.Rel + "/", m.row.Rel + "0"}
		sel = `c.root=? AND c.rel > ? AND c.rel < ? AND ` + mediaWhere
	}
	withUID := append([]any{uid}, args...)
	if !on {
		_, err := tx.Exec(`DELETE FROM watched WHERE user_id=? AND `+where, withUID...)
		return err
	}
	_, err := tx.Exec(`INSERT OR IGNORE INTO watched(user_id, root, rel, watched_at)
		SELECT ?, c.root, c.rel, ? FROM files c WHERE `+sel, append([]any{uid, time.Now().UnixMilli()}, args...)...)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`DELETE FROM watch_progress WHERE user_id=? AND `+where, withUID...)
	return err
}

// putWatched marks files and folders as watched or not, all or none.
func (s *server) putWatched(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	var in struct {
		Path    string   `json:"path"`
		Paths   []string `json:"paths"`
		Watched bool     `json:"watched"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	list, ok := s.markTargets(w, in.Path, in.Paths, func(f index.FileRow) bool { return f.IsDir || isPlayable(f) })
	if !ok {
		return
	}
	s.inTx(w, func(tx *sql.Tx) error {
		for _, m := range list {
			if err := setWatched(tx, uid, m, in.Watched); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *server) putFavorite(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	var in struct {
		Path     string   `json:"path"`
		Paths    []string `json:"paths"`
		Favorite bool     `json:"favorite"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	list, ok := s.markTargets(w, in.Path, in.Paths, func(index.FileRow) bool { return true })
	if !ok {
		return
	}
	s.inTx(w, func(tx *sql.Tx) error {
		for _, m := range list {
			var err error
			if in.Favorite {
				_, err = tx.Exec(`INSERT OR IGNORE INTO favorites(user_id, root, rel, added_at) VALUES(?,?,?,?)`,
					uid, m.root, m.row.Rel, time.Now().UnixMilli())
			} else {
				_, err = tx.Exec(`DELETE FROM favorites WHERE user_id=? AND root=? AND rel=?`, uid, m.root, m.row.Rel)
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// listFavorites returns the user's favourites, folders first, including those
// on offline drives.
func (s *server) listFavorites(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	rows, err := s.Store.Select(r.Context(),
		`EXISTS(SELECT 1 FROM favorites v WHERE v.user_id=? AND v.root=f.root AND v.rel=f.rel)`, "", []any{uid}, 0, nil)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	entries, err := buildEntries(s.Deps, uid, rows, sortSpec{Key: "name", DirsFirst: true})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	for i, f := range rows {
		entries[i].Location = join(f.Root, f.ParentRel)
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries})
}

// ---- covers ----

// coverLevels is how many folders are searched for a cover: the file's own
// and the ones above it, so XXXX/mp3/01.mp3 shows XXXX/cover.jpg.
const coverLevels = 3

// folderCover is the cover art a folder holds directly.
type folderCover struct {
	img  index.FileRow
	rank int // of img, 0 best
	has  bool
	vid  int64 // cover.mp4
}

var coverNames = []string{"folder.jpg", "folder.jpeg", "folder.png", "folder.webp",
	"cover.jpg", "cover.jpeg", "cover.png", "cover.webp"}

// coverDirs lists the folders that may supply the cover of something inside
// rel, nearest first. The top of a root, or of a drive, never does: a picture
// there says nothing about what is below.
func (d *Deps) coverDirs(rootName, rel string) []string {
	root, ok := d.rootByName(rootName)
	top := ""
	if ok {
		top = volumes.VolumeOf(root, rel)
	}
	var out []string
	for rel != "" && rel != top && len(out) < coverLevels {
		out = append(out, rel)
		i := strings.LastIndexByte(rel, '/')
		if i < 0 {
			break
		}
		rel = rel[:i]
	}
	return out
}

// folderCovers loads the covers held directly by the given folders, keyed by
// pathKey.
func (d *Deps) folderCovers(dirs map[string][2]string) (map[string]folderCover, error) {
	out := map[string]folderCover{}
	if len(dirs) == 0 {
		return out, nil
	}
	list := make([][2]string, 0, len(dirs))
	for _, v := range dirs {
		list = append(list, v)
	}
	b, err := json.Marshal(list)
	if err != nil {
		return nil, err
	}
	rows, err := d.Store.DB.Query(`SELECT f.id, f.root, f.rel, f.parent_rel, f.name, f.kind, f.size, f.mtime, COALESCE(f.broken,'')
		FROM json_each(?) j CROSS JOIN files f
		ON f.root=json_extract(j.value,'$[0]') AND f.parent_rel=json_extract(j.value,'$[1]')
		WHERE f.is_dir=0 AND (substr(lower(f.name),1,6)='cover.' OR substr(lower(f.name),1,7)='folder.')
			AND f.kind IN ('image','video')`, string(b))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var f index.FileRow
		var kind string
		if err := rows.Scan(&f.ID, &f.Root, &f.Rel, &f.ParentRel, &f.Name, &kind, &f.Size, &f.MTime, &f.Broken); err != nil {
			return nil, err
		}
		f.Kind = media.Kind(kind)
		k := pathKey(f.Root, f.ParentRel)
		c := out[k]
		name := strings.ToLower(f.Name)
		switch r := indexOf(coverNames, name); {
		case f.Kind == media.KindVideo:
			if name == "cover.mp4" || (c.vid == 0 && media.IsCover(name)) {
				c.vid = f.ID
			}
		case r >= 0 && f.Broken == "" && (!c.has || r < c.rank):
			c.img, c.rank, c.has = f, r, true
		}
		out[k] = c
	}
	return out, rows.Err()
}

// coversFor finds the cover picture of each audio file without art of its own
// and of each plain folder: its own cover, or, for a folder that holds audio
// and has no pictures (mosaic), the nearest one above.
func (d *Deps) coversFor(rows []index.FileRow, l *listing) (map[int64]index.FileRow, error) {
	type want struct {
		id   int64
		keys []string
	}
	var wants []want
	var plain []int64
	for _, f := range rows {
		if _, item := l.items[f.ID]; f.IsDir && !item && len(l.mos[f.ID]) == 0 {
			plain = append(plain, f.ID)
		}
	}
	holdsAudio := map[int64]bool{}
	err := d.eachRow(`SELECT p.id FROM files p WHERE p.id IN `+idSet+` AND EXISTS(
		SELECT 1 FROM files c WHERE c.root=p.root AND c.parent_rel=p.rel AND c.kind='audio')`, plain, func(r *sql.Rows) error {
		var id int64
		err := r.Scan(&id)
		holdsAudio[id] = true
		return err
	})
	if err != nil {
		return nil, err
	}
	l.audio = holdsAudio
	dirs := map[string][2]string{}
	perDir := map[string][]string{} // files in one folder share the search
	for _, f := range rows {
		from, levels := f.ParentRel, coverLevels
		if f.IsDir {
			if _, item := l.items[f.ID]; item {
				continue
			}
			from = f.Rel
			if !holdsAudio[f.ID] {
				levels = 1
			}
		} else if f.Kind != media.KindAudio || f.HasEmbeddedArt {
			continue
		}
		k := pathKey(f.Root, from)
		keys, ok := perDir[k]
		if !ok {
			for _, rel := range d.coverDirs(f.Root, from) {
				keys = append(keys, pathKey(f.Root, rel))
			}
			perDir[k] = keys
		}
		keys = keys[:min(levels, len(keys))]
		for _, dk := range keys {
			dirs[dk] = [2]string{f.Root, dk[len(f.Root)+1:]}
		}
		wants = append(wants, want{f.ID, keys})
	}
	found, err := d.folderCovers(dirs)
	if err != nil {
		return nil, err
	}
	out := map[int64]index.FileRow{}
	for _, w := range wants {
		for _, k := range w.keys {
			if c := found[k]; c.has {
				out[w.id] = c.img
				break
			}
		}
	}
	return out, nil
}

// coverVideoNear is the cover clip of folder rel or the nearest one above it
// (0: none).
func (d *Deps) coverVideoNear(root, rel string) (int64, error) {
	dirs := map[string][2]string{}
	near := d.coverDirs(root, rel)
	for _, r := range near {
		dirs[pathKey(root, r)] = [2]string{root, r}
	}
	found, err := d.folderCovers(dirs)
	if err != nil {
		return 0, err
	}
	for _, r := range near {
		if c := found[pathKey(root, r)]; c.vid != 0 {
			return c.vid, nil
		}
	}
	return 0, nil
}
