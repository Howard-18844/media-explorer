package api

import (
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/jobs"
	"github.com/davidho/media-explorer/internal/media"
	"github.com/davidho/media-explorer/internal/thumbs"
	"github.com/davidho/media-explorer/internal/volumes"
)

const (
	visibleLimit = 200 // entries considered for thumbnail prioritisation
	mosaicN      = 4
)

// Entry is one row of an ls or library response.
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
	Location   string    `json:"location,omitempty"` // root name or drive label; library responses only
	Offline    bool      `json:"offline,omitempty"`
	Added      int64     `json:"added,omitempty"` // ms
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

// idSet is the SQL set of ids, bound to one JSON-array parameter: one
// statement regardless of the count, instead of chunked IN (?,?,...) lists.
const idSet = `(SELECT value FROM json_each(?))`

func idsJSON(ids []int64) string {
	b, _ := json.Marshal(ids)
	return string(b)
}

// eachRow runs q with the JSON id list as its first argument and calls each
// per result row.
func (d *Deps) eachRow(q string, ids []int64, each func(*sql.Rows) error, args ...any) error {
	if len(ids) == 0 {
		return nil
	}
	rows, err := d.Store.DB.Query(q, append([]any{idsJSON(ids)}, args...)...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := each(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

// fileRowsByID loads the rows of ids.
func (d *Deps) fileRowsByID(ids []int64) (map[int64]index.FileRow, error) {
	out := make(map[int64]index.FileRow, len(ids))
	err := d.eachRow(`SELECT id, root, rel, parent_rel, name, is_dir, kind, size, mtime,
		width, height, duration_ms, has_embedded_art, broken,
		(probed_mtime IS NOT NULL AND probed_mtime = mtime), added_at
		FROM files WHERE id IN `+idSet, ids, func(rows *sql.Rows) error {
		var f index.FileRow
		var kind string
		var w, h, dur sql.NullInt64
		var broken sql.NullString
		if err := rows.Scan(&f.ID, &f.Root, &f.Rel, &f.ParentRel, &f.Name, &f.IsDir, &kind, &f.Size, &f.MTime,
			&w, &h, &dur, &f.HasEmbeddedArt, &broken, &f.Probed, &f.AddedAt); err != nil {
			return err
		}
		f.Kind, f.Broken = media.Kind(kind), broken.String
		f.Width, f.Height, f.DurationMs = int(w.Int64), int(h.Int64), dur.Int64
		out[f.ID] = f
		return nil
	})
	return out, err
}

// itemsByDir loads the item_folders rows of the given directories.
func (d *Deps) itemsByDir(dirIDs []int64) (map[int64]media.Item, error) {
	out := map[int64]media.Item{}
	err := d.eachRow(`SELECT dir_id, folder_img_id, cover_video_id, cover_image_id, main_ids
		FROM item_folders WHERE dir_id IN `+idSet, dirIDs, func(rows *sql.Rows) error {
		var dir int64
		var fi, cv, ci sql.NullInt64
		var mains string
		if err := rows.Scan(&dir, &fi, &cv, &ci, &mains); err != nil {
			return err
		}
		it := media.Item{FolderImg: fi.Int64, CoverVideo: cv.Int64, CoverImage: ci.Int64}
		if err := json.Unmarshal([]byte(mains), &it.Main); err != nil {
			return err
		}
		out[dir] = it
		return nil
	})
	return out, err
}

// mosaics returns, for each of the given (non-item) directories, up to 4 ids
// of non-broken image/video children in name order.
func (d *Deps) mosaics(dirIDs []int64) (map[int64][]int64, error) {
	out := map[int64][]int64{}
	err := d.eachRow(`SELECT id, dir FROM (
			SELECT c.id, p.id AS dir,
				ROW_NUMBER() OVER (PARTITION BY p.id ORDER BY c.name) AS rn
			FROM files p JOIN files c ON c.root=p.root AND c.parent_rel=p.rel
			WHERE p.id IN `+idSet+` AND c.kind IN ('image','video') AND (c.broken IS NULL OR c.broken='')
		) WHERE rn<=? ORDER BY dir, rn`, dirIDs, func(rows *sql.Rows) error {
		var id, dir int64
		if err := rows.Scan(&id, &dir); err != nil {
			return err
		}
		out[dir] = append(out[dir], id)
		return nil
	}, mosaicN)
	return out, err
}

// itemMeta copies width, height and duration of each item folder's first
// main file onto its row, so item folders sort by duration and resolution.
func (d *Deps) itemMeta(rows []index.FileRow) error {
	at := map[int64]int{}
	var ids []int64
	for i, r := range rows {
		if r.IsDir {
			at[r.ID] = i
			ids = append(ids, r.ID)
		}
	}
	return d.eachRow(`SELECT i.dir_id, m.width, m.height, m.duration_ms
		FROM item_folders i JOIN files m ON m.id = json_extract(i.main_ids, '$[0]')
		WHERE i.dir_id IN `+idSet, ids, func(rs *sql.Rows) error {
		var dir int64
		var w, h, dur sql.NullInt64
		if err := rs.Scan(&dir, &w, &h, &dur); err != nil {
			return err
		}
		r := &rows[at[dir]]
		r.Width, r.Height, r.DurationMs = int(w.Int64), int(h.Int64), dur.Int64
		return nil
	})
}

// sortListing sorts rows for a listing, loading item metadata first when the
// sort key needs it.
func (d *Deps) sortListing(rows []index.FileRow, sortKey string, desc, dirsFirst bool) error {
	if sortKey == "duration" || sortKey == "resolution" {
		if err := d.itemMeta(rows); err != nil {
			return err
		}
	}
	sortRows(rows, sortKey, desc, dirsFirst)
	return nil
}

func (d *Deps) rootByName(name string) (config.Root, bool) {
	for _, r := range d.Roots.List() {
		if r.Name == name {
			return r, true
		}
	}
	return config.Root{}, false
}

// online reports whether volume vol of root is online; without a volume
// source everything is.
func (d *Deps) online(root, vol string) bool {
	return d.Vols == nil || d.Vols.Online(root, vol)
}

// volumeLabel names the volume holding rel: the drive label on a removable
// root, otherwise the root name.
func volumeLabel(root config.Root, rel string) string {
	if v := volumes.VolumeOf(root, rel); v != "" {
		return v
	}
	return root.Name
}

// offlineVolume reports whether (rootName, rel) is on an offline volume, and
// that volume's label.
func (d *Deps) offlineVolume(rootName, rel string) (string, bool) {
	root, ok := d.rootByName(rootName)
	if !ok || d.online(root.Name, volumes.VolumeOf(root, rel)) {
		return "", false
	}
	return volumeLabel(root, rel), true
}

// offlineFunc returns a per-call cached offline check for rows.
func (d *Deps) offlineFunc() func(f index.FileRow) bool {
	roots := map[string]config.Root{}
	for _, r := range d.Roots.List() {
		roots[r.Name] = r
	}
	type key struct{ root, vol string }
	cache := map[key]bool{}
	return func(f index.FileRow) bool {
		root, ok := roots[f.Root]
		if !ok || d.Vols == nil {
			return false
		}
		k := key{f.Root, volumes.VolumeOf(root, f.Rel)}
		off, seen := cache[k]
		if !seen {
			off = !d.Vols.Online(k.root, k.vol)
			cache[k] = off
		}
		return off
	}
}

func (d *Deps) thumbURL(f index.FileRow, art bool, v string) string {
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
func (d *Deps) failedSet(cands []failCand) map[failKey]bool {
	out := map[failKey]bool{}
	for _, c := range cands {
		if d.Gen.Failed(c.f, c.v) {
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

// buildEntries turns sorted rows (from any roots and parents) into entries.
// Thumbnails are prioritised for the first visibleLimit rows.
func buildEntries(d Deps, rows []index.FileRow) ([]Entry, error) {
	var dirIDs []int64
	for _, f := range rows {
		if f.IsDir {
			dirIDs = append(dirIDs, f.ID)
		}
	}
	items, err := d.itemsByDir(dirIDs)
	if err != nil {
		return nil, err
	}
	var plain []int64
	for _, id := range dirIDs {
		if _, ok := items[id]; !ok {
			plain = append(plain, id)
		}
	}
	mos, err := d.mosaics(plain)
	if err != nil {
		return nil, err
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
	refs, err := d.fileRowsByID(refIDs)
	if err != nil {
		return nil, err
	}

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
	failed := d.failedSet(cands)
	offline := d.offlineFunc()
	entries := make([]Entry, 0, len(rows))
	for i, f := range rows {
		e := Entry{
			ID: f.ID, Name: f.Name, Path: join(f.Root, f.Rel), Kind: string(f.Kind),
			Size: f.Size, MTime: f.MTime, Width: f.Width, Height: f.Height,
			DurationMs: f.DurationMs, Broken: f.Broken, Offline: offline(f), Added: f.AddedAt,
		}
		visible := i < visibleLimit
		switch {
		case f.IsDir:
			if it, ok := items[f.ID]; ok {
				src, have := tiles[f.ID]
				if !have {
					src = media.TileSource(it, itemChildren(it, refs))
				}
				e.Item = d.itemInfo(it, src, refs, failed, visible)
				if len(it.Main) > 0 {
					if m, ok := refs[it.Main[0]]; ok {
						e.Width, e.Height, e.DurationMs = m.Width, m.Height, m.DurationMs
					}
				}
			} else if ids := mos[f.ID]; len(ids) > 0 {
				e.Mosaic = ids
			}
		case f.Kind == media.KindImage || f.Kind == media.KindVideo:
			if usable(f, false, failed) {
				e.Thumb = d.thumbURL(f, false, "")
				if visible {
					d.want(f, thumbs.V256)
				}
			}
		}
		entries = append(entries, e)
	}
	return entries, nil
}

// want enqueues the variant at visible priority when it is missing. A video
// that has not been probed yet gets a visible-priority probe instead; the
// probe hands its priority on to the thumbnails it queues.
func (d *Deps) want(f index.FileRow, v thumbs.Variant) {
	if d.Q == nil || d.Gen.Exists(f, v) {
		return
	}
	_ = d.enqueueVariant(f, v)
}

// enqueueVariant queues variant v of f at visible priority, or the probe it
// depends on (see thumbs.NeedsProbe).
func (d *Deps) enqueueVariant(f index.FileRow, v thumbs.Variant) error {
	if thumbs.NeedsProbe(f, v) {
		return d.Q.Enqueue("probe", f.ID, "", jobs.PrioVisible)
	}
	return d.Q.Enqueue("thumb", f.ID, string(v), jobs.PrioVisible)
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

func (d *Deps) itemInfo(it media.Item, tile media.Source, refs map[int64]index.FileRow, failed map[failKey]bool, visible bool) *ItemInfo {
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
			info.Tile = d.thumbURL(f, src.Embedded, "")
			if visible {
				d.want(f, tileVariant(src.Embedded))
			}
		}
	}
	if src := media.HoverSource(it, children); src.Kind != "none" {
		if f, ok := refs[src.FileID]; ok {
			switch {
			case src.Kind == "video":
				info.Hover = &HoverInfo{Kind: "video", URL: fmt.Sprintf("/api/file/%d", f.ID)}
			default:
				info.Hover = &HoverInfo{Kind: "image", URL: d.thumbURL(f, src.Embedded, "512")}
			}
		}
	}
	return info
}
