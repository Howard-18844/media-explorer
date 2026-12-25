package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/davidho/media-explorer/internal/covers"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/media"
	"github.com/davidho/media-explorer/internal/series"
)

// ---- series: folders shown as episodes ----

func (s *server) registerSeries(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/series", s.getSeriesAt)
	mux.Handle("POST /api/series", s.adminOnly(s.addSeries))
	mux.Handle("GET /api/series/possible", s.adminOnly(s.possibleSeries))
	mux.Handle("POST /api/series/possible/no", s.adminOnly(s.notSeries))
	mux.Handle("DELETE /api/series/possible/no", s.adminOnly(s.allPossible))
	mux.HandleFunc("GET /api/series/{id}", s.getSeries)
	mux.Handle("PUT /api/series/{id}", s.adminOnly(s.putSeries))
	mux.Handle("DELETE /api/series/{id}", s.adminOnly(s.deleteSeries))
	mux.Handle("PUT /api/series/pref", s.adminOnly(s.putSeriesPref))
}

var disc = regexp.MustCompile(`(?i)^(?:disc|disk|cd|dvd|ディスク)[\s._-]*\d+$`)

// maxEpisodes is how many folders one series holds.
const maxEpisodes = 300

type episode struct {
	Entry      Entry   `json:"entry"`
	Number     int     `json:"number"`
	Title      string  `json:"title"`
	DurationMs int64   `json:"durationMs"`
	Watched    bool    `json:"watched"`
	Progress   float64 `json:"progress"` // 0 to 1
	// PV and Preview play small and silent: the PV, and a video of the
	// episode to show the middle of. "" where there is none to play.
	PV      string `json:"pv"`
	Preview string `json:"preview"`
	// Files are what playing the episode plays.
	Files []Entry `json:"files"`
}

type seriesView struct {
	ID       int64     `json:"id,omitempty"`
	Title    string    `json:"title"`
	Auto     bool      `json:"auto"`
	Episodes []episode `json:"episodes"`
}

type seriesCard struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Count int    `json:"count"`
	// Cover is the first folder, for its picture. Parent is the folder all of
	// them lie in, "" when they lie apart.
	Cover  *Entry `json:"cover,omitempty"`
	Parent string `json:"parent"`
}

func fail500(w http.ResponseWriter) { writeErr(w, http.StatusInternalServerError, "internal error") }

// subfolders are the folders of (root, rel) as detection sees them.
func (d *Deps) subfolders(root, rel string) ([]series.Folder, []string, error) {
	rows, err := d.Store.DB.Query(`SELECT f.name, f.rel,
			EXISTS(SELECT 1 FROM item_folders i WHERE i.dir_id=f.id)
			OR EXISTS(SELECT 1 FROM works w WHERE w.root=f.root AND w.rel=f.rel AND w.state='ok'),
			COALESCE((SELECT t.name FROM work_terms t WHERE t.root=f.root AND t.rel=f.rel AND t.kind='series' LIMIT 1), '')
		FROM files f WHERE f.root=? AND f.parent_rel=? AND f.rel<>'' AND f.is_dir=1 AND f.name NOT LIKE '.%'
		ORDER BY f.rel`, root, rel)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var folders []series.Folder
	var rels []string
	for rows.Next() {
		var f series.Folder
		var r string
		if err := rows.Scan(&f.Name, &r, &f.Item, &f.Term); err != nil {
			return nil, nil, err
		}
		folders, rels = append(folders, f), append(rels, r)
	}
	return folders, rels, rows.Err()
}

// seriesState says how the folder row is shown: "on" as a series, "off" as
// folders because someone chose so, "" as any folder.
func (s *server) seriesState(row index.FileRow) (string, error) {
	var on bool
	err := s.Store.DB.QueryRow(`SELECT "on" FROM series_pref WHERE root=? AND rel=?`, row.Root, row.Rel).Scan(&on)
	switch {
	case err == nil && on:
		return "on", nil
	case err == nil:
		return "off", nil
	case !errors.Is(err, sql.ErrNoRows):
		return "", err
	}
	folders, _, err := s.subfolders(row.Root, row.Rel)
	if err != nil || !series.Detect(folders) {
		return "", err
	}
	// A work, or a folder inside one, holds parts of it rather than episodes.
	var item bool
	if err := s.Store.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM item_folders WHERE dir_id=?)`, row.ID).Scan(&item); err != nil || item {
		return "", err
	}
	if work, _, err := s.workNear(row.Root, row.Rel); err != nil || work != nil {
		return "", err
	}
	return "on", nil
}

// episodeFiles is what playing the folder row plays: its own audio and video,
// else those of the first folder below that has any.
func (s *server) episodeFiles(row index.FileRow) ([]index.FileRow, error) {
	all, err := s.Store.Select(context.Background(), `f.root=? AND f.rel>? AND f.rel<? AND f.is_dir=0 AND f.kind IN ('audio','video')`,
		"f.rel", []any{row.Root, row.Rel + "/", row.Rel + "0"}, treeMax, nil)
	if err != nil {
		return nil, err
	}
	if all, err = covers.NotArt(s.Store.DB, all); err != nil {
		return nil, err
	}
	groups := map[string][]index.FileRow{}
	best, bestScore := "", -1
	for _, f := range all {
		sub := f.Rel[len(row.Rel):]
		if media.IsCover(f.Name) || strings.Contains(sub, "/.") || covers.IsPV(sub[1:]) {
			continue
		}
		dir := f.ParentRel
		groups[dir] = append(groups[dir], f)
		// The folder itself first, then one that is no bonus, then by name.
		score := 0
		if dir == row.Rel {
			score = 2
		} else if !strings.Contains(dir, "特典") && !strings.Contains(dir, "おまけ") {
			score = 1
		}
		if score > bestScore || score == bestScore && media.NaturalLess(dir, best) {
			best, bestScore = dir, score
		}
	}
	files := groups[best]
	if disc.MatchString(baseName(best)) {
		for dir, more := range groups {
			if dir != best && parentRel(dir) == parentRel(best) && disc.MatchString(baseName(dir)) {
				files = append(files, more...)
			}
		}
	}
	slices.SortStableFunc(files, func(a, b index.FileRow) int {
		if media.NaturalLess(a.Rel, b.Rel) {
			return -1
		}
		return 1
	})
	return files, nil
}

// episode adds what showing and previewing an episode needs to out. rows are
// the files it plays, out.Files their entries.
func (s *server) episode(uid int64, row index.FileRow, rows []index.FileRow, out *episode) error {
	var done float64
	watched := 0
	for _, f := range out.Files {
		out.DurationMs += f.DurationMs
		switch {
		case f.Watched:
			watched++
			done += float64(f.DurationMs)
		case f.Progress != nil:
			done += float64(f.Progress.PositionMs)
		}
	}
	out.Watched = len(out.Files) > 0 && watched == len(out.Files)
	if out.Watched {
		out.Progress = 1
	} else if out.DurationMs > 0 {
		out.Progress = min(1, done/float64(out.DurationMs))
	}
	if out.Entry.Offline {
		return nil
	}
	// Only a PV on this computer: DLsite's sample is fetched when asked for.
	pv, err := s.pvOf(uid, row, out.Entry.Work)
	if err != nil {
		return err
	}
	if pv != nil {
		out.PV = pv.URL
	}
	for _, f := range rows {
		if f.Kind != media.KindVideo {
			continue
		}
		ok, err := s.loops(f)
		if ok {
			out.Preview = "/api/file/" + strconv.FormatInt(f.ID, 10)
		}
		return err
	}
	return nil
}

// entriesByID builds the entries of many rows in one go.
func (s *server) entriesByID(uid int64, rows []index.FileRow) (map[int64]Entry, error) {
	out := make(map[int64]Entry, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	// buildEntries sorts what it is given, so it gets a copy.
	entries, err := buildEntries(s.Deps, uid, slices.Clone(rows), sortSpec{Key: "name"})
	for _, e := range entries {
		out[e.ID] = e
	}
	return out, err
}

// episodesOf describes the folders in the order given. numbers may be nil:
// they are then counted from 1. A folder that is gone gets a stand-in.
func (s *server) episodesOf(uid int64, root, rel []string, numbers []int) ([]episode, error) {
	seen := map[int]bool{}
	named := len(numbers) > 0
	for _, n := range numbers {
		named = named && n > 0 && !seen[n]
		seen[n] = true
	}
	folders := make([]index.FileRow, len(rel))
	files := make([][]index.FileRow, len(rel))
	var found, all []index.FileRow
	for i := range rel {
		row, err := s.Store.Lookup(root[i], rel[i])
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if files[i], err = s.episodeFiles(row); err != nil {
			return nil, err
		}
		folders[i], found, all = row, append(found, row), append(all, files[i]...)
	}
	dirs, err := s.entriesByID(uid, found)
	if err != nil {
		return nil, err
	}
	played, err := s.entriesByID(uid, all)
	if err != nil {
		return nil, err
	}
	out := []episode{}
	for i := range rel {
		ep := episode{Number: i + 1, Files: []Entry{}}
		if named {
			ep.Number = numbers[i]
		}
		if row := folders[i]; row.ID == 0 {
			ep.Entry = goneEntry(root[i], rel[i])
		} else {
			ep.Entry = dirs[row.ID]
			for _, f := range files[i] {
				ep.Files = append(ep.Files, played[f.ID])
			}
			if err := s.episode(uid, row, files[i], &ep); err != nil {
				return nil, err
			}
		}
		if ep.Title = ep.Entry.Name; ep.Entry.Label != "" {
			ep.Title = ep.Entry.Label
		}
		out = append(out, ep)
	}
	return out, nil
}

func goneEntry(root, rel string) Entry {
	return Entry{Name: baseName(rel), Path: join(root, rel), Kind: string(media.KindDir), Offline: true}
}

// folderEntry is one folder of the index, or a stand-in for one that is gone.
func (s *server) folderEntry(uid int64, root, rel string) (Entry, error) {
	row, err := s.Store.Lookup(root, rel)
	if errors.Is(err, sql.ErrNoRows) {
		return goneEntry(root, rel), nil
	}
	if err != nil {
		return Entry{}, err
	}
	m, err := s.entriesByID(uid, []index.FileRow{row})
	return m[row.ID], err
}

// getSeriesAt answers for the folder at ?path=, or lists the series made by
// hand.
func (s *server) getSeriesAt(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	if p == "" {
		s.listSeries(w, r)
		return
	}
	_, row, code, msg := s.resolveEntry(p)
	if code != 0 {
		writeErr(w, code, msg)
		return
	}
	state, err := s.seriesState(row)
	if err != nil {
		fail500(w)
		return
	}
	folders, rels, err := s.subfolders(row.Root, row.Rel)
	if err != nil {
		fail500(w)
		return
	}
	if !row.IsDir || state != "on" || len(folders) == 0 {
		writeErr(w, http.StatusNotFound, "this folder is not a series")
		return
	}
	var roots, order []string
	var numbers []int
	for _, e := range series.Episodes(folders) {
		roots, order, numbers = append(roots, row.Root), append(order, rels[e.Index]), append(numbers, e.Number)
	}
	self, err := s.folderEntry(userID(r), row.Root, row.Rel)
	if err != nil {
		fail500(w)
		return
	}
	out := seriesView{Title: self.Name, Auto: true}
	if self.Label != "" {
		out.Title = self.Label
	}
	if out.Episodes, err = s.episodesOf(userID(r), roots, order, numbers); err != nil {
		fail500(w)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// members are the folders of a series made by hand, in order.
func (s *server) members(id int64) (roots, rels []string, err error) {
	rows, err := s.Store.DB.Query(`SELECT root, rel FROM series_folders WHERE series_id=? ORDER BY position, rel`, id)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var root, rel string
		if err := rows.Scan(&root, &rel); err != nil {
			return nil, nil, err
		}
		roots, rels = append(roots, root), append(rels, rel)
	}
	return roots, rels, rows.Err()
}

func (s *server) listSeries(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Store.DB.Query(`SELECT id, name FROM series ORDER BY name COLLATE NOCASE, id`)
	if err != nil {
		fail500(w)
		return
	}
	defer rows.Close()
	out := []seriesCard{}
	for rows.Next() {
		var c seriesCard
		if err := rows.Scan(&c.ID, &c.Name); err != nil {
			fail500(w)
			return
		}
		out = append(out, c)
	}
	if rows.Err() != nil {
		fail500(w)
		return
	}
	rows.Close()
	for i := range out {
		roots, rels, err := s.members(out[i].ID)
		if err != nil {
			fail500(w)
			return
		}
		out[i].Count = len(rels)
		for j := range rels {
			parent := ""
			if rels[j] != "" {
				parent = join(roots[j], parentRel(rels[j]))
			}
			if j == 0 {
				out[i].Parent = parent
			} else if out[i].Parent != parent {
				out[i].Parent = ""
			}
		}
		if len(rels) > 0 {
			e, err := s.folderEntry(userID(r), roots[0], rels[0])
			if err != nil {
				fail500(w)
				return
			}
			out[i].Cover = &e
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// seriesByID reads the id in the path and the series' name; it answers itself
// when there is none.
func (s *server) seriesByID(w http.ResponseWriter, r *http.Request) (int64, string, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var name string
	if err == nil {
		err = s.Store.DB.QueryRow(`SELECT name FROM series WHERE id=?`, id).Scan(&name)
	}
	if err != nil {
		writeErr(w, http.StatusNotFound, "no such series")
		return 0, "", false
	}
	return id, name, true
}

func (s *server) getSeries(w http.ResponseWriter, r *http.Request) {
	id, name, ok := s.seriesByID(w, r)
	if !ok {
		return
	}
	roots, rels, err := s.members(id)
	if err != nil {
		fail500(w)
		return
	}
	out := seriesView{ID: id, Title: name}
	if out.Episodes, err = s.episodesOf(userID(r), roots, rels, nil); err != nil {
		fail500(w)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) addSeries(w http.ResponseWriter, r *http.Request) { s.saveSeries(w, r, 0) }
func (s *server) putSeries(w http.ResponseWriter, r *http.Request) {
	if id, _, ok := s.seriesByID(w, r); ok {
		s.saveSeries(w, r, id)
	}
}

// saveSeries makes a series (id 0) or replaces one's name and folders.
func (s *server) saveSeries(w http.ResponseWriter, r *http.Request, id int64) {
	var in struct {
		Name  string   `json:"name"`
		Paths []string `json:"paths"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	name := playlistName(in.Name)
	if name == "" {
		writeErr(w, http.StatusBadRequest, "give the series a name of up to 100 characters")
		return
	}
	// Folders already in it may stay, even while they can't be found.
	kept := map[string]bool{}
	if id != 0 {
		roots, rels, err := s.members(id)
		if err != nil {
			fail500(w)
			return
		}
		for i := range rels {
			kept[join(roots[i], rels[i])] = true
		}
	}
	var keys [][2]string
	seen := map[string]bool{}
	for _, p := range in.Paths {
		root, rel, err := s.Roots.Split(p)
		if err != nil || rel == "" {
			writeErr(w, http.StatusBadRequest, "choose folders inside a library folder")
			return
		}
		if !kept[join(root.Name, rel)] {
			_, row, code, msg := s.resolveEntry(p)
			if code != 0 {
				writeErr(w, code, msg)
				return
			}
			if !row.IsDir {
				writeErr(w, http.StatusBadRequest, "a series is made of folders")
				return
			}
		}
		if k := join(root.Name, rel); !seen[k] {
			seen[k] = true
			keys = append(keys, [2]string{root.Name, rel})
		}
	}
	if len(keys) < 1 || id == 0 && len(keys) < 2 || len(keys) > maxEpisodes {
		writeErr(w, http.StatusBadRequest, "a series takes 2 to "+strconv.Itoa(maxEpisodes)+" folders")
		return
	}
	tx, err := s.Store.DB.Begin()
	if err != nil {
		fail500(w)
		return
	}
	defer tx.Rollback()
	if id == 0 {
		var res sql.Result
		if res, err = tx.Exec(`INSERT INTO series(name, created_at) VALUES(?,?)`, name, time.Now().UnixMilli()); err == nil {
			id, err = res.LastInsertId()
		}
	} else if _, err = tx.Exec(`UPDATE series SET name=? WHERE id=?`, name, id); err == nil {
		_, err = tx.Exec(`DELETE FROM series_folders WHERE series_id=?`, id)
	}
	for i := 0; err == nil && i < len(keys); i++ {
		_, err = tx.Exec(`INSERT INTO series_folders(series_id, root, rel, position) VALUES(?,?,?,?)`, id, keys[i][0], keys[i][1], i)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		fail500(w)
		return
	}
	s.shared.possible.forget()
	writeJSON(w, http.StatusOK, seriesCard{ID: id, Name: name, Count: len(keys)})
}

func (s *server) deleteSeries(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.seriesByID(w, r)
	if !ok {
		return
	}
	// Only the list goes: no folder or file is touched.
	for _, q := range []string{`DELETE FROM series_folders WHERE series_id=?`, `DELETE FROM series WHERE id=?`} {
		if _, err := s.Store.DB.Exec(q, id); err != nil {
			fail500(w)
			return
		}
	}
	s.shared.possible.forget()
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) putSeriesPref(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path string `json:"path"`
		On   bool   `json:"on"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	_, row, code, msg := s.resolveEntry(in.Path)
	if code != 0 {
		writeErr(w, code, msg)
		return
	}
	if !row.IsDir {
		writeErr(w, http.StatusBadRequest, "only a folder can be a series")
		return
	}
	if _, err := s.Store.DB.Exec(`INSERT INTO series_pref(root, rel, "on") VALUES(?,?,?)
		ON CONFLICT(root, rel) DO UPDATE SET "on"=excluded."on"`, row.Root, row.Rel, in.On); err != nil {
		fail500(w)
		return
	}
	s.shared.possible.forget()
	w.WriteHeader(http.StatusNoContent)
}
