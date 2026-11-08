package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/davidho/media-explorer/internal/auth"
	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/jobs"
	"github.com/davidho/media-explorer/internal/media"
	"github.com/davidho/media-explorer/internal/pathsafe"
	"github.com/davidho/media-explorer/internal/thumbs"
)

const (
	visibleLimit = 200 // entries considered for thumbnail prioritisation
	inChunk      = 500 // max bound parameters per IN (...) query
	mosaicN      = 4
)

// Entry is one row of an ls response.
type Entry struct {
	ID         int64     `json:"id"`
	Name       string    `json:"name"`
	Path       string    `json:"path"`
	Kind       string    `json:"kind"`
	Size       int64     `json:"size"`
	MTime      int64     `json:"mtime"`
	Width      int       `json:"width,omitempty"`
	Height     int       `json:"height,omitempty"`
	DurationMs int64     `json:"durationMs,omitempty"`
	Broken     string    `json:"broken,omitempty"`
	Thumb      string    `json:"thumb,omitempty"`
	Mosaic     []int64   `json:"mosaic,omitempty"`
	Item       *ItemInfo `json:"item,omitempty"`
}

// ItemInfo describes an item folder's tile and hover preview. MainKind is the
// kind of the first main file ("audio" or "video"), for the fallback icon.
type ItemInfo struct {
	Tile     string     `json:"tile"`
	Hover    *HoverInfo `json:"hover,omitempty"`
	Main     []int64    `json:"main"`
	MainKind string     `json:"mainKind,omitempty"`
}

// HoverInfo is the hover preview source: a video file or an image URL.
type HoverInfo struct {
	Kind string `json:"kind"`
	URL  string `json:"url"`
}

type lsResponse struct {
	Path    string  `json:"path"`
	Entries []Entry `json:"entries"`
}

// resolveDir maps a client path to a root and rel, verifying that a non-root
// path is an indexed directory. On failure it returns an HTTP status.
func (s *server) resolveDir(p string) (root config.Root, rel string, code int, msg string) {
	root, rel, err := s.Roots.Split(p)
	switch {
	case errors.Is(err, pathsafe.ErrOutsideRoot):
		return root, "", http.StatusBadRequest, "invalid path"
	case errors.Is(err, pathsafe.ErrUnknownRoot):
		if p == "" {
			return root, "", http.StatusBadRequest, "path is required"
		}
		return root, "", http.StatusNotFound, "not found"
	case err != nil:
		return root, "", http.StatusBadRequest, "invalid path"
	}
	if rel == "" {
		return root, "", 0, ""
	}
	row, err := s.Store.Lookup(root.Name, rel)
	if errors.Is(err, sql.ErrNoRows) {
		return root, "", http.StatusNotFound, "not found"
	}
	if err != nil {
		return root, "", http.StatusInternalServerError, "internal error"
	}
	if !row.IsDir {
		return root, "", http.StatusBadRequest, "not a directory"
	}
	return root, rel, 0, ""
}

func join(root, rel string) string {
	if rel == "" {
		return root
	}
	return root + "/" + rel
}

func (s *server) roots(w http.ResponseWriter, r *http.Request) {
	out := []map[string]string{}
	for _, rt := range s.Roots.List() {
		out = append(out, map[string]string{"name": rt.Name})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) tree(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	type node struct {
		Name        string `json:"name"`
		Path        string `json:"path"`
		HasChildren bool   `json:"hasChildren"`
	}
	out := []node{}
	if p == "" { // top level: the roots themselves
		for _, rt := range s.Roots.List() {
			var has bool
			err := s.Store.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM files WHERE root=? AND parent_rel='' AND is_dir=1)`, rt.Name).Scan(&has)
			if err != nil {
				writeErr(w, http.StatusInternalServerError, "internal error")
				return
			}
			out = append(out, node{rt.Name, rt.Name, has})
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	root, rel, code, msg := s.resolveDir(p)
	if code != 0 {
		writeErr(w, code, msg)
		return
	}
	rows, err := s.Store.DB.Query(`SELECT f.name, f.rel,
			EXISTS(SELECT 1 FROM files c WHERE c.root=f.root AND c.parent_rel=f.rel AND c.is_dir=1)
		FROM files f WHERE f.root=? AND f.parent_rel=? AND f.is_dir=1`, root.Name, rel)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	defer rows.Close()
	for rows.Next() {
		var n node
		var crel string
		if err := rows.Scan(&n.Name, &crel, &n.HasChildren); err != nil {
			writeErr(w, http.StatusInternalServerError, "internal error")
			return
		}
		n.Path = join(root.Name, crel)
		out = append(out, n)
	}
	if rows.Err() != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	sort.SliceStable(out, func(i, j int) bool { return media.NaturalLess(out[i].Name, out[j].Name) })
	writeJSON(w, http.StatusOK, out)
}

// fileRowsByID loads rows for ids with chunked IN (...) queries.
func (s *server) fileRowsByID(ids []int64) (map[int64]index.FileRow, error) {
	out := make(map[int64]index.FileRow, len(ids))
	for i := 0; i < len(ids); i += inChunk {
		end := min(i+inChunk, len(ids))
		chunk := ids[i:end]
		args := make([]any, len(chunk))
		for j, id := range chunk {
			args[j] = id
		}
		rows, err := s.Store.DB.Query(`SELECT id, root, rel, name, kind, size, mtime, has_embedded_art, broken,
			(probed_mtime IS NOT NULL AND probed_mtime = mtime)
			FROM files WHERE id IN (`+strings.TrimSuffix(strings.Repeat("?,", len(chunk)), ",")+`)`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var f index.FileRow
			var kind string
			var broken sql.NullString
			if err := rows.Scan(&f.ID, &f.Root, &f.Rel, &f.Name, &kind, &f.Size, &f.MTime, &f.HasEmbeddedArt, &broken, &f.Probed); err != nil {
				rows.Close()
				return nil, err
			}
			f.Kind, f.Broken = media.Kind(kind), broken.String
			out[f.ID] = f
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// itemsIn loads the item_folders rows of all directories directly under
// (root, parentRel) in one query.
func (s *server) itemsIn(root, parentRel string) (map[int64]media.Item, error) {
	rows, err := s.Store.DB.Query(`SELECT i.dir_id, i.folder_img_id, i.cover_video_id, i.cover_image_id, i.main_ids
		FROM item_folders i JOIN files f ON f.id = i.dir_id
		WHERE f.root=? AND f.parent_rel=?`, root, parentRel)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]media.Item{}
	for rows.Next() {
		var dir int64
		var fi, cv, ci sql.NullInt64
		var mains string
		if err := rows.Scan(&dir, &fi, &cv, &ci, &mains); err != nil {
			return nil, err
		}
		it := media.Item{FolderImg: fi.Int64, CoverVideo: cv.Int64, CoverImage: ci.Int64}
		if err := json.Unmarshal([]byte(mains), &it.Main); err != nil {
			return nil, err
		}
		out[dir] = it
	}
	return out, rows.Err()
}

// mosaics returns, for each non-item child directory (keyed by its rel), up
// to 4 ids of non-broken image/video children in name order, in one query.
func (s *server) mosaics(root, parentRel string) (map[string][]int64, error) {
	rows, err := s.Store.DB.Query(`SELECT id, parent_rel FROM (
			SELECT c.id, c.parent_rel,
				ROW_NUMBER() OVER (PARTITION BY c.parent_rel ORDER BY c.name) AS rn
			FROM files c
			WHERE c.root=? AND c.kind IN ('image','video') AND (c.broken IS NULL OR c.broken='')
			  AND c.parent_rel IN (
				SELECT d.rel FROM files d WHERE d.root=? AND d.parent_rel=? AND d.is_dir=1
				  AND NOT EXISTS (SELECT 1 FROM item_folders i WHERE i.dir_id=d.id))
		) WHERE rn<=? ORDER BY parent_rel, rn`, root, root, parentRel, mosaicN)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]int64{}
	for rows.Next() {
		var id int64
		var p string
		if err := rows.Scan(&id, &p); err != nil {
			return nil, err
		}
		out[p] = append(out[p], id)
	}
	return out, rows.Err()
}

func lessBy(sortKey string, a, b index.FileRow) (less, tie bool) {
	switch sortKey {
	case "size":
		return a.Size < b.Size, a.Size == b.Size
	case "mtime":
		return a.MTime < b.MTime, a.MTime == b.MTime
	case "kind":
		return a.Kind < b.Kind, a.Kind == b.Kind
	}
	return media.NaturalLess(a.Name, b.Name), false
}

func sortRows(rows []index.FileRow, sortKey string, desc bool) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.IsDir != b.IsDir {
			return a.IsDir
		}
		less, tie := lessBy(sortKey, a, b)
		if tie {
			return media.NaturalLess(a.Name, b.Name) // ties always name-ascending
		}
		if sortKey == "name" {
			if desc {
				return media.NaturalLess(b.Name, a.Name)
			}
			return less
		}
		if desc {
			return !less
		}
		return less
	})
}

func (s *server) thumbURL(f index.FileRow, art bool, v string) string {
	prefix := "/api/thumb/"
	if art {
		prefix = "/api/art/"
	}
	u := fmt.Sprintf("%s%d?k=%s", prefix, f.ID, thumbs.Key(f.Root, f.Rel, f.Size, f.MTime)[:8])
	if v != "" {
		u += "&v=" + v
	}
	return u
}

// tileVariant is the 256 variant used for a tile built from f.
func tileVariant(art bool) thumbs.Variant {
	if art {
		return thumbs.Art256
	}
	return thumbs.V256
}

type failKey struct {
	id int64
	v  thumbs.Variant
}

// failedSet checks the failure markers of the candidates. One os.Stat each
// costs ~20us on Windows, so callers only pass the visible window.
func (s *server) failedSet(cands []failCand) map[failKey]bool {
	out := map[failKey]bool{}
	for _, c := range cands {
		if s.Gen.Failed(c.f, c.v) {
			out[failKey{c.f.ID, c.v}] = true
		}
	}
	return out
}

type failCand struct {
	f index.FileRow
	v thumbs.Variant
}

// usable reports whether a 256 thumbnail (or art) can be offered for f.
func usable(f index.FileRow, art bool, failed map[failKey]bool) bool {
	return f.Broken == "" && !failed[failKey{f.ID, tileVariant(art)}]
}

func (s *server) ls(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	sortKey, order := q.Get("sort"), q.Get("order")
	if sortKey == "" {
		sortKey = "name"
	}
	if order == "" {
		order = "asc"
	}
	switch sortKey {
	case "name", "size", "mtime", "kind":
	default:
		writeErr(w, http.StatusBadRequest, "invalid sort")
		return
	}
	if order != "asc" && order != "desc" {
		writeErr(w, http.StatusBadRequest, "invalid order")
		return
	}
	p := q.Get("path")
	root, rel, code, msg := s.resolveDir(p)
	if code != 0 {
		writeErr(w, code, msg)
		return
	}
	rows, err := s.Store.Children(root.Name, rel)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	items, err := s.itemsIn(root.Name, rel)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	mos, err := s.mosaics(root.Name, rel)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	var refIDs []int64
	for _, it := range items {
		for _, id := range []int64{it.FolderImg, it.CoverVideo, it.CoverImage} {
			if id != 0 {
				refIDs = append(refIDs, id)
			}
		}
		if len(it.Main) > 0 {
			refIDs = append(refIDs, it.Main[0])
		}
	}
	refs, err := s.fileRowsByID(refIDs)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}

	sortRows(rows, sortKey, order == "desc")

	// Failure markers are only checked for the visible window (the first
	// visibleLimit entries): stat-ing all of a 10k-entry folder is too slow.
	// Past the window a previously failed thumb is still offered; fetching it
	// then yields the not-ready/failed response from the thumb endpoint.
	var cands []failCand
	tiles := map[int64]media.Source{}
	for i, f := range rows {
		if i >= visibleLimit {
			break
		}
		if it, ok := items[f.ID]; f.IsDir && ok {
			src := media.TileSource(it, itemChildren(it, refs))
			tiles[f.ID] = src
			if tf, ok := refs[src.FileID]; ok && src.Kind != "none" && tf.Broken == "" {
				cands = append(cands, failCand{tf, tileVariant(src.Embedded)})
			}
		} else if !f.IsDir && (f.Kind == media.KindImage || f.Kind == media.KindVideo) && f.Broken == "" {
			cands = append(cands, failCand{f, thumbs.V256})
		}
	}
	failed := s.failedSet(cands)
	entries := make([]Entry, 0, len(rows))
	for i, f := range rows {
		e := Entry{
			ID: f.ID, Name: f.Name, Path: join(root.Name, f.Rel), Kind: string(f.Kind),
			Size: f.Size, MTime: f.MTime, Width: f.Width, Height: f.Height,
			DurationMs: f.DurationMs, Broken: f.Broken,
		}
		visible := i < visibleLimit
		switch {
		case f.IsDir:
			if it, ok := items[f.ID]; ok {
				src, have := tiles[f.ID]
				if !have {
					src = media.TileSource(it, itemChildren(it, refs))
				}
				e.Item = s.itemInfo(it, src, refs, failed, visible)
			} else if ids := mos[f.Rel]; len(ids) > 0 {
				e.Mosaic = ids
			}
		case f.Kind == media.KindImage || f.Kind == media.KindVideo:
			if usable(f, false, failed) {
				e.Thumb = s.thumbURL(f, false, "")
				if visible {
					s.want(f, thumbs.V256)
				}
			}
		}
		entries = append(entries, e)
	}
	writeJSON(w, http.StatusOK, lsResponse{Path: p, Entries: entries})
}

// want enqueues the variant at visible priority when it is missing. A video
// that has not been probed yet gets a visible-priority probe instead; the
// probe hands its priority on to the thumbnails it queues.
func (s *server) want(f index.FileRow, v thumbs.Variant) {
	if s.Q == nil || s.Gen.Exists(f, v) {
		return
	}
	_ = s.enqueueVariant(f, v)
}

// enqueueVariant queues variant v of f at visible priority, or the probe it
// depends on (see thumbs.NeedsProbe).
func (s *server) enqueueVariant(f index.FileRow, v thumbs.Variant) error {
	if thumbs.NeedsProbe(f, v) {
		return s.Q.Enqueue("probe", f.ID, "", jobs.PrioVisible)
	}
	return s.Q.Enqueue("thumb", f.ID, string(v), jobs.PrioVisible)
}

// itemChildren builds the minimal child list TileSource/HoverSource consult.
func itemChildren(it media.Item, refs map[int64]index.FileRow) []media.Child {
	var children []media.Child
	seen := map[int64]bool{}
	ids := []int64{it.FolderImg, it.CoverVideo, it.CoverImage}
	if len(it.Main) > 0 {
		ids = append(ids, it.Main[0])
	}
	for _, id := range ids {
		if f, ok := refs[id]; ok && !seen[id] {
			seen[id] = true
			children = append(children, media.Child{ID: id, Name: f.Name, Kind: f.Kind, HasEmbeddedArt: f.HasEmbeddedArt})
		}
	}
	return children
}

func (s *server) itemInfo(it media.Item, tile media.Source, refs map[int64]index.FileRow, failed map[failKey]bool, visible bool) *ItemInfo {
	children := itemChildren(it, refs)
	info := &ItemInfo{Main: it.Main}
	if info.Main == nil {
		info.Main = []int64{}
	}
	if len(it.Main) > 0 {
		if m, ok := refs[it.Main[0]]; ok && (m.Kind == media.KindAudio || m.Kind == media.KindVideo) {
			info.MainKind = string(m.Kind)
		}
	}
	if src := tile; src.Kind != "none" {
		if f, ok := refs[src.FileID]; ok && usable(f, src.Embedded, failed) {
			info.Tile = s.thumbURL(f, src.Embedded, "")
			if visible {
				s.want(f, tileVariant(src.Embedded))
			}
		}
	}
	if src := media.HoverSource(it, children); src.Kind != "none" {
		if f, ok := refs[src.FileID]; ok {
			switch {
			case src.Kind == "video":
				info.Hover = &HoverInfo{Kind: "video", URL: fmt.Sprintf("/api/file/%d", f.ID)}
			default:
				info.Hover = &HoverInfo{Kind: "image", URL: s.thumbURL(f, src.Embedded, "512")}
			}
		}
	}
	return info
}

// ---- settings ----

// UserSettings are the per-user UI preferences.
type UserSettings struct {
	HoverSound   bool    `json:"hoverSound"`
	HoverDelayMs int     `json:"hoverDelayMs"`
	HoverVolume  float64 `json:"hoverVolume"`
	TileSize     int     `json:"tileSize"`
	View         string  `json:"view"`
}

func defaultSettings() UserSettings {
	return UserSettings{HoverSound: false, HoverDelayMs: 300, HoverVolume: 0.6, TileSize: 160, View: "grid"}
}

func (s *server) loadSettings(uid int64) (UserSettings, error) {
	st := defaultSettings()
	rows, err := s.Store.DB.Query(`SELECT key, value FROM user_settings WHERE user_id=?`, uid)
	if err != nil {
		return st, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return st, err
		}
		// A malformed stored value falls back to the default.
		switch k {
		case "hoverSound":
			_ = json.Unmarshal([]byte(v), &st.HoverSound)
		case "hoverDelayMs":
			_ = json.Unmarshal([]byte(v), &st.HoverDelayMs)
		case "hoverVolume":
			_ = json.Unmarshal([]byte(v), &st.HoverVolume)
		case "tileSize":
			_ = json.Unmarshal([]byte(v), &st.TileSize)
		case "view":
			_ = json.Unmarshal([]byte(v), &st.View)
		}
	}
	return st, rows.Err()
}

func (s *server) getSettings(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFrom(r.Context())
	if !ok {
		writeErr(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	st, err := s.loadSettings(u.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *server) putSettings(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFrom(r.Context())
	if !ok {
		writeErr(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var in struct {
		HoverSound   *bool    `json:"hoverSound"`
		HoverDelayMs *int     `json:"hoverDelayMs"`
		HoverVolume  *float64 `json:"hoverVolume"`
		TileSize     *int     `json:"tileSize"`
		View         *string  `json:"view"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	set := map[string]any{}
	if in.HoverSound != nil {
		set["hoverSound"] = *in.HoverSound
	}
	if v := in.HoverDelayMs; v != nil {
		if *v < 0 || *v > 2000 {
			writeErr(w, http.StatusBadRequest, "hoverDelayMs must be 0..2000")
			return
		}
		set["hoverDelayMs"] = *v
	}
	if v := in.HoverVolume; v != nil {
		if !(*v >= 0 && *v <= 1) {
			writeErr(w, http.StatusBadRequest, "hoverVolume must be 0..1")
			return
		}
		set["hoverVolume"] = *v
	}
	if v := in.TileSize; v != nil {
		if *v < 96 || *v > 384 {
			writeErr(w, http.StatusBadRequest, "tileSize must be 96..384")
			return
		}
		set["tileSize"] = *v
	}
	if v := in.View; v != nil {
		if *v != "grid" && *v != "details" {
			writeErr(w, http.StatusBadRequest, "view must be grid or details")
			return
		}
		set["view"] = *v
	}
	tx, err := s.Store.DB.Begin()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	defer tx.Rollback()
	for k, v := range set {
		b, _ := json.Marshal(v)
		if _, err := tx.Exec(`INSERT INTO user_settings(user_id,key,value) VALUES(?,?,?)
			ON CONFLICT(user_id,key) DO UPDATE SET value=excluded.value`, u.ID, k, string(b)); err != nil {
			writeErr(w, http.StatusInternalServerError, "internal error")
			return
		}
	}
	if err := tx.Commit(); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	st, err := s.loadSettings(u.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, st)
}
