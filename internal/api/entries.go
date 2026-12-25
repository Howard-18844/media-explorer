package api

import (
	"database/sql"
	"encoding/json"
	"maps"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/jobs"
	"github.com/davidho/media-explorer/internal/media"
	"github.com/davidho/media-explorer/internal/metadata"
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
	Count      *int      `json:"count,omitempty"` // folders only: direct children
	Tags       []string  `json:"tags,omitempty"`
	Progress   *Progress `json:"progress,omitempty"` // audio/video the user has started
	// Cover is the picture of a plain folder: its own cover, or the nearest one
	// above a folder of audio. Like Thumb it needs a size.
	Cover string `json:"cover,omitempty"`
	// CoverVideo is the clip chosen for the folder of a song: it loops while the song plays.
	CoverVideo string `json:"coverVideo,omitempty"`
	// CoverStill: a picture was chosen for it, so no clip of a folder above loops.
	CoverStill bool `json:"coverStill,omitempty"`
	// Watched: the user finished this file, or every media file in this folder.
	// The counts are set on folders with at least one watched file.
	Watched      bool `json:"watched,omitempty"`
	WatchedCount int  `json:"watchedCount,omitempty"`
	MediaCount   int  `json:"mediaCount,omitempty"`
	Favorite     bool `json:"favorite,omitempty"`
	Stars        int  `json:"stars,omitempty"` // the user's rating, 1 to 5
	// Work is what was looked up about this file or folder; Label is the name
	// to show when its own is only a code.
	Work  *WorkInfo `json:"work,omitempty"`
	Label string    `json:"label,omitempty"`
	// Blocked: this, or the work it is part of, has a tag the user never
	// wants to see. The page leaves it out and counts it.
	Blocked bool `json:"blocked,omitempty"`
}

// Progress is where the user stopped in an audio or video file.
type Progress struct {
	PositionMs int64 `json:"positionMs"`
	DurationMs int64 `json:"durationMs"`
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

// sortSpec is how a listing is ordered.
type sortSpec struct {
	Key       string
	Desc      bool
	DirsFirst bool
}

// listing is what the entries of a set of rows need beyond the rows: item
// folders, the file rows their tile, hover image and first main file come
// from, and mosaics of plain directories.
type listing struct {
	items map[int64]media.Item
	refs  map[int64]index.FileRow
	mos   map[int64][]int64
	count map[int64]int       // folder id -> direct children
	tags  map[string][]string // pathKey -> tag names, A to Z
	prog  map[string]Progress // pathKey -> this user's progress
	marks markSet
	block blockSet // works with a tag the user blocked
	works map[string]*WorkInfo    // pathKey -> looked-up details
	total map[int64]int           // folder id -> media files below (only where some are watched)
	cover map[int64]index.FileRow // row id -> cover picture (see coversFor)
	audio map[int64]bool          // plain folders without pictures that hold audio
	art   *coverArt
}

// pathKey keys tags and progress, which are stored by (root, rel).
func pathKey(root, rel string) string { return root + "\x00" + rel }

// firstTag is the tag a row sorts by ("" when untagged).
func (l *listing) firstTag(f index.FileRow) string {
	if t := l.tags[pathKey(f.Root, f.Rel)]; len(t) > 0 {
		return t[0]
	}
	return ""
}

// itemQuery loads item folders with, in the same row, the few columns their
// entries need of: the file the tile comes from (TileSource's order), the
// hover image when there is no cover video, the first main file, and whether
// the cover video's row exists (a video hover needs it). Each
// column costs, so only those are read; reference files are inside the item
// folder, so they share its root.
const itemQuery = `SELECT i.dir_id, i.folder_img_id, i.cover_video_id, i.cover_image_id, i.main_ids,
	t.id, t.rel, t.kind, t.size, t.mtime, t.has_embedded_art, t.broken, (t.probed_mtime IS NOT NULL AND t.probed_mtime = t.mtime),
	h.id, h.rel, h.size, h.mtime,
	m.id, m.rel, m.kind, m.size, m.mtime, m.has_embedded_art, m.width, m.height, m.duration_ms,
	v.id
	FROM item_folders i
	LEFT JOIN files t ON t.id = COALESCE(i.folder_img_id, i.cover_image_id, i.cover_video_id, json_extract(i.main_ids, '$[0]'))
	LEFT JOIN files h ON i.cover_video_id IS NULL AND h.id = i.cover_image_id
	LEFT JOIN files m ON m.id = json_extract(i.main_ids, '$[0]')
	LEFT JOIN files v ON v.id = i.cover_video_id
	WHERE i.dir_id IN ` + idSet

func baseName(rel string) string { return rel[strings.LastIndexByte(rel, '/')+1:] }

// items loads the item folders among dirs with their reference rows.
func (d *Deps) items(dirs []index.FileRow) (map[int64]media.Item, map[int64]index.FileRow, error) {
	root := make(map[int64]string, len(dirs))
	ids := make([]int64, len(dirs))
	for i, f := range dirs {
		root[f.ID], ids[i] = f.Root, f.ID
	}
	items := make(map[int64]media.Item, len(dirs))
	refs := make(map[int64]index.FileRow, 2*len(dirs))
	var (
		dir                  int64
		fi, cv, ci           sql.NullInt64
		mains                string
		tID, tSize, tMTime   sql.NullInt64
		tRel, tKind, tBroken sql.NullString
		tArt, tProbed        sql.NullBool
		hID, hSize, hMTime   sql.NullInt64
		hRel                 sql.NullString
		mID, mSize, mMTime   sql.NullInt64
		mW, mH, mDur, vID    sql.NullInt64
		mRel, mKind          sql.NullString
		mArt                 sql.NullBool
	)
	dest := []any{&dir, &fi, &cv, &ci, &mains,
		&tID, &tRel, &tKind, &tSize, &tMTime, &tArt, &tBroken, &tProbed,
		&hID, &hRel, &hSize, &hMTime,
		&mID, &mRel, &mKind, &mSize, &mMTime, &mArt, &mW, &mH, &mDur,
		&vID}
	err := d.eachRow(itemQuery, ids, func(rows *sql.Rows) error {
		if err := rows.Scan(dest...); err != nil {
			return err
		}
		it := media.Item{FolderImg: fi.Int64, CoverVideo: cv.Int64, CoverImage: ci.Int64}
		if err := json.Unmarshal([]byte(mains), &it.Main); err != nil {
			return err
		}
		items[dir] = it
		r := root[dir]
		if hID.Valid {
			refs[hID.Int64] = index.FileRow{ID: hID.Int64, Root: r, Rel: hRel.String, Name: baseName(hRel.String),
				Kind: media.KindImage, Size: hSize.Int64, MTime: hMTime.Int64}
		}
		if tID.Valid {
			refs[tID.Int64] = index.FileRow{ID: tID.Int64, Root: r, Rel: tRel.String, Name: baseName(tRel.String),
				Kind: media.Kind(tKind.String), Size: tSize.Int64, MTime: tMTime.Int64,
				HasEmbeddedArt: tArt.Bool, Broken: tBroken.String, Probed: tProbed.Bool}
		}
		if mID.Valid {
			m, ok := refs[mID.Int64] // the tile may be the main file itself
			if !ok {
				// Full enough for its art URL (embedded-art hover or tile).
				m = index.FileRow{ID: mID.Int64, Root: r, Rel: mRel.String, Name: baseName(mRel.String),
					Kind: media.Kind(mKind.String), Size: mSize.Int64, MTime: mMTime.Int64, HasEmbeddedArt: mArt.Bool}
			}
			m.Width, m.Height, m.DurationMs = int(mW.Int64), int(mH.Int64), mDur.Int64
			refs[mID.Int64] = m
		}
		if _, ok := refs[vID.Int64]; vID.Valid && !ok {
			refs[vID.Int64] = index.FileRow{ID: vID.Int64, Root: r, Kind: media.KindVideo} // marks it present
		}
		return nil
	})
	return items, refs, err
}

// mosaics returns, for each of the plain (non-item) directories dirIDs, up to
// 4 ids of non-broken image/video children in name order.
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

const (
	maxParts = 4    // concurrent item queries per listing (SQLite WAL readers)
	minPart  = 2000 // fewest ids worth a query of their own
)

// split cuts ids into at most maxParts parts of at least minPart ids.
func split[T any](ids []T) [][]T {
	n := min(maxParts, runtime.GOMAXPROCS(0), (len(ids)+minPart-1)/minPart)
	if n <= 1 {
		return [][]T{ids}
	}
	size := (len(ids) + n - 1) / n
	var out [][]T
	for i := 0; i < len(ids); i += size {
		out = append(out, ids[i:min(i+size, len(ids))])
	}
	return out
}

// loadListing loads what entries of rows need, with the item query split
// across concurrent readers, and copies each item folder's first main file
// width, height and duration onto its row (for sorting and the entry).
// Child counts, tags and the user's progress (uid 0: none) are loaded
// alongside.
func (d *Deps) loadListing(rows []index.FileRow, uid int64) (*listing, error) {
	var dirs []index.FileRow
	for _, f := range rows {
		if f.IsDir {
			dirs = append(dirs, f)
		}
	}
	parts := split(dirs)
	type part struct {
		items map[int64]media.Item
		refs  map[int64]index.FileRow
		count map[int64]int
		err   error
	}
	res := make([]part, len(parts))
	l := &listing{}
	var tagErr, progErr, markErr, workErr, blockErr error
	var wg sync.WaitGroup
	for i, p := range parts {
		wg.Go(func() {
			res[i].items, res[i].refs, res[i].err = d.items(p)
			if res[i].err == nil {
				res[i].count, res[i].err = d.childCounts(p)
			}
		})
	}
	wg.Go(func() { l.tags, tagErr = d.allTags() })
	wg.Go(func() { l.prog, progErr = d.userProgress(uid) })
	wg.Go(func() { l.marks, markErr = d.userMarks(uid) })
	wg.Go(func() { l.block, blockErr = d.blocked(uid) })
	wg.Go(func() {
		if l.works, workErr = d.works(pairsOf(rows), len(rows) <= termsMax); workErr == nil {
			workErr = d.rankTags(l.works, uid)
		}
	})
	wg.Wait()
	if blockErr != nil {
		return nil, blockErr
	}
	if workErr != nil {
		return nil, workErr
	}
	if markErr != nil {
		return nil, markErr
	}
	if tagErr != nil {
		return nil, tagErr
	}
	if progErr != nil {
		return nil, progErr
	}
	l.items, l.refs, l.count = res[0].items, res[0].refs, res[0].count
	for i, p := range res {
		if p.err != nil {
			return nil, p.err
		}
		if i > 0 {
			maps.Copy(l.items, p.items)
			maps.Copy(l.refs, p.refs)
			maps.Copy(l.count, p.count)
		}
	}
	var plain, started []int64
	for i := range rows {
		f := &rows[i]
		if !f.IsDir {
			continue
		}
		if l.marks.below[pathKey(f.Root, f.Rel)] > 0 {
			started = append(started, f.ID)
		}
		it, ok := l.items[f.ID]
		if !ok {
			plain = append(plain, f.ID)
			continue
		}
		if len(it.Main) > 0 {
			if m, ok := l.refs[it.Main[0]]; ok {
				f.Width, f.Height, f.DurationMs = m.Width, m.Height, m.DurationMs
			}
		}
	}
	var err error
	if l.mos, err = d.mosaics(plain); err != nil {
		return nil, err
	}
	if l.total, err = d.mediaTotals(started); err != nil {
		return nil, err
	}
	if l.cover, err = d.coversFor(rows, l); err != nil {
		return nil, err
	}
	l.art, err = d.coverArt(rows, l)
	return l, err
}

// childCounts returns the number of direct, non-hidden children of each of
// dirs. Rows with no children are absent (count 0).
func (d *Deps) childCounts(dirs []index.FileRow) (map[int64]int, error) {
	out := make(map[int64]int, len(dirs))
	ids := make([]int64, len(dirs))
	for i, f := range dirs {
		ids[i] = f.ID
	}
	err := d.eachRow(`SELECT p.id, COUNT(c.id) FROM files p
		JOIN files c ON c.root=p.root AND c.parent_rel=p.rel
		WHERE p.id IN `+idSet+` AND c.name NOT LIKE '.%' GROUP BY p.id`, ids, func(rows *sql.Rows) error {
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

// allTags loads every tagged path's tags, A to Z. Tags are added by hand, so
// the table stays small enough to read whole for any listing.
func (d *Deps) allTags() (map[string][]string, error) {
	out := map[string][]string{}
	rows, err := d.Store.DB.Query(`SELECT ft.root, ft.rel, t.name FROM file_tags ft
		JOIN tags t ON t.id=ft.tag_id ORDER BY t.name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var root, rel, name string
		if err := rows.Scan(&root, &rel, &name); err != nil {
			return nil, err
		}
		k := pathKey(root, rel)
		out[k] = append(out[k], name)
	}
	return out, rows.Err()
}

// userProgress loads the user's saved positions (none for uid 0).
func (d *Deps) userProgress(uid int64) (map[string]Progress, error) {
	out := map[string]Progress{}
	if uid == 0 {
		return out, nil
	}
	rows, err := d.Store.DB.Query(`SELECT root, rel, position_ms, duration_ms FROM watch_progress WHERE user_id=?`, uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var root, rel string
		var p Progress
		if err := rows.Scan(&root, &rel, &p.PositionMs, &p.DurationMs); err != nil {
			return nil, err
		}
		out[pathKey(root, rel)] = p
	}
	return out, rows.Err()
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

// thumbURL is the /api/thumb (or, for embedded art, /api/art) URL of f,
// keyed by its cache key so a changed file gets a new URL.
func thumbURL(f index.FileRow, art bool, v string) string {
	b := make([]byte, 0, 48)
	if art {
		b = append(b, "/api/art/"...)
	} else {
		b = append(b, "/api/thumb/"...)
	}
	b = strconv.AppendInt(b, f.ID, 10)
	b = append(b, "?k="...)
	b = append(b, thumbs.Key(f.Root, f.Rel, f.Size, f.MTime)[:8]...)
	if v != "" {
		b = append(b, "&v="...)
		b = append(b, v...)
	}
	if r := thumbs.FrameRev(f); r != "" {
		b = append(b, "&r="...)
		b = append(b, r...)
	}
	return string(b)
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

// buildEntries sorts rows (from any roots and parents) and turns them into
// entries. Thumbnails are prioritised for the first visibleLimit rows; rows on
// an offline volume never queue work.
// uid is the viewer, for their progress (0: none).
func buildEntries(d Deps, uid int64, rows []index.FileRow, ord sortSpec) ([]Entry, error) {
	l, err := d.loadListing(rows, uid)
	if err != nil {
		return nil, err
	}
	sortRows(rows, ord.Key, ord.Desc, ord.DirsFirst, l)
	offline := d.offlineFunc()

	// Failure markers are only checked for the visible window (the first
	// visibleLimit entries): stat-ing all of a 10k-entry folder is too slow.
	// Past the window a previously failed thumb is still offered; fetching it
	// then yields the not-ready/failed response from the thumb endpoint.
	var cands []failCand
	for i, f := range rows {
		if i >= visibleLimit {
			break
		}
		if it, ok := l.items[f.ID]; f.IsDir && ok {
			src := media.TileSource(it, itemChildren(it, l.refs))
			if tf, ok := l.refs[src.FileID]; ok && src.Kind != "none" && tf.Broken == "" {
				cands = append(cands, failCand{tf, tileVariant(src.Embedded)})
			}
		} else if !f.IsDir && (f.Kind == media.KindImage || f.Kind == media.KindVideo) && f.Broken == "" {
			cands = append(cands, failCand{f, thumbs.V256})
		} else if c, ok := l.cover[f.ID]; ok {
			cands = append(cands, failCand{c, thumbs.V256})
		} else if f.Kind == media.KindAudio && f.HasEmbeddedArt && f.Broken == "" {
			cands = append(cands, failCand{f, thumbs.Art256})
		}
	}
	failed := d.failedSet(cands)

	// Missing visible thumbnails are queued by one worker (in row order)
	// while the remaining entries are built.
	wants := make(chan failCand, 2*visibleLimit)
	var wg sync.WaitGroup
	wg.Go(func() {
		for c := range wants {
			d.want(c.f, c.v)
		}
	})
	defer wg.Wait()
	defer close(wants)
	queue := func(f index.FileRow, v thumbs.Variant) { wants <- failCand{f, v} }

	entries := make([]Entry, 0, len(rows))
	for i, f := range rows {
		off := offline(f)
		e := Entry{
			ID: f.ID, Name: f.Name, Path: join(f.Root, f.Rel), Kind: string(f.Kind),
			Size: f.Size, MTime: f.MTime, Width: f.Width, Height: f.Height,
			DurationMs: f.DurationMs, Broken: f.Broken, Offline: off, Added: f.AddedAt,
		}
		k := pathKey(f.Root, f.Rel)
		e.Tags = l.tags[k]
		e.Favorite = l.marks.fav[k]
		e.Stars = l.marks.stars[k]
		e.Watched = l.marks.watched[k]
		e.Blocked = l.block.has(f.Root, f.Rel)
		if w := l.works[k]; w != nil {
			e.Work, e.Label = w, metadata.Display(f.Name, f.IsDir, w.Code, w.Title)
		}
		if f.IsDir {
			n := l.count[f.ID]
			e.Count = &n
			if t := l.total[f.ID]; t > 0 {
				e.WatchedCount, e.MediaCount = l.marks.below[k], t
				e.Watched = e.WatchedCount >= t
			}
		} else if p, ok := l.prog[k]; ok && (f.Kind == media.KindAudio || f.Kind == media.KindVideo) {
			e.Progress = &p
		}
		q := queue
		if i >= visibleLimit || off {
			q = nil
		}
		switch {
		case f.IsDir:
			if it, ok := l.items[f.ID]; ok {
				e.Item = itemInfo(it, l.refs, failed, q, off)
			} else if ids := l.mos[f.ID]; len(ids) > 0 {
				e.Mosaic = ids
			}
			if c, ok := l.cover[f.ID]; ok && usable(c, false, failed) {
				e.Cover = thumbURL(c, false, "")
				if q != nil {
					q(c, thumbs.V256)
				}
			}
		case f.Kind == media.KindImage || f.Kind == media.KindVideo:
			if usable(f, false, failed) {
				e.Thumb = thumbURL(f, false, "")
				if q != nil {
					q(f, thumbs.V256)
				}
			}
		case f.Kind == media.KindAudio && f.Broken == "":
			if f.HasEmbeddedArt && usable(f, true, failed) {
				e.Thumb = thumbURL(f, true, "")
				if q != nil {
					q(f, thumbs.Art256)
				}
			} else if c, ok := l.cover[f.ID]; ok && usable(c, false, failed) {
				e.Thumb = thumbURL(c, false, "")
				if q != nil {
					q(c, thumbs.V256)
				}
			}
		}
		l.art.apply(&e, f, l, q)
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
// depends on (see thumbs.NeedsProbe). The seek sheet is up to 100 seeks, so it
// is background work: it waits for the app to be idle and lets drives rest.
func (d *Deps) enqueueVariant(f index.FileRow, v thumbs.Variant) error {
	if thumbs.NeedsProbe(f, v) {
		return d.Q.Want("probe", f.ID, "")
	}
	if v == thumbs.Seek {
		return d.Q.Enqueue("thumb", f.ID, string(v), jobs.PrioBackground)
	}
	return d.Q.Want("thumb", f.ID, string(v))
}

// itemChildren builds the minimal child list TileSource/HoverSource consult.
func itemChildren(it media.Item, refs map[int64]index.FileRow) []media.Child {
	ids := [4]int64{it.FolderImg, it.CoverVideo, it.CoverImage}
	if len(it.Main) > 0 {
		ids[3] = it.Main[0]
	}
	children := make([]media.Child, 0, 4)
next:
	for _, id := range ids {
		f, ok := refs[id]
		if !ok {
			continue
		}
		for _, c := range children {
			if c.ID == id {
				continue next
			}
		}
		children = append(children, media.Child{ID: id, Name: f.Name, Kind: f.Kind, HasEmbeddedArt: f.HasEmbeddedArt})
	}
	return children
}

// itemInfo builds an item folder's tile, hover and main info. queue, when
// non-nil, receives the tile variant to prioritise; an offline item gets no
// hover (its file is unavailable).
func itemInfo(it media.Item, refs map[int64]index.FileRow, failed map[failKey]bool, queue func(index.FileRow, thumbs.Variant), offline bool) *ItemInfo {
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
	if src := media.TileSource(it, children); src.Kind != "none" {
		if f, ok := refs[src.FileID]; ok && usable(f, src.Embedded, failed) {
			info.Tile = thumbURL(f, src.Embedded, "")
			if queue != nil {
				queue(f, tileVariant(src.Embedded))
			}
		}
	}
	if offline {
		return info
	}
	switch src := media.HoverSource(it, children); src.Kind {
	case "video":
		if _, ok := refs[src.FileID]; ok { // the cover video's row must exist
			info.Hover = &HoverInfo{Kind: "video", URL: "/api/file/" + strconv.FormatInt(src.FileID, 10)}
		}
	case "image":
		if f, ok := refs[src.FileID]; ok {
			info.Hover = &HoverInfo{Kind: "image", URL: thumbURL(f, src.Embedded, "512")}
		}
	}
	return info
}
