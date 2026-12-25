package index

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/events"
	"github.com/davidho/media-explorer/internal/jobs"
	"github.com/davidho/media-explorer/internal/media"
	"github.com/davidho/media-explorer/internal/pathsafe"
	"github.com/davidho/media-explorer/internal/volumes"
)

// batchSize is the number of rows written per transaction.
const batchSize = 500

// Scanner walks media roots into the index and queues probe jobs.
type Scanner struct {
	Store      Store
	Roots      pathsafe.Roots
	Q          *jobs.Queue
	Bus        *events.Bus
	ShowHidden bool
	onUpload   atomic.Value // a func; not a typed atomic, as the Watcher copies the Scanner
	// Gate, when set, keeps offline volumes out of scans. nil means every
	// volume is online and normal roots behave as in Phase 1.
	Gate Gate
	// Moving, when set, is held for a drive while one of its folders is read
	// and written to the index. Whoever renames or moves files holds it too, so
	// a scan never sees a change half made.
	Moving *volumes.Locks

	// resting and reading are set by Watcher.ScanAll only: a folder on a
	// resting drive is left as it is in the index, and reading one is marked
	// as our own use of the drive.
	resting func(root config.Root, rel string) bool
	reading func(root config.Root, rel string) (done func())

	// pause, when set, is called between the folders of a full scan, which
	// holds nothing at that point. Only Watcher.ScanAll sets it.
	pause func(ctx context.Context) error

	// Test hooks; nil means the default.
	entryInfo     func(fs.DirEntry) (fs.FileInfo, error)
	beforeDeletes func()
}

// Gate reports and records whether a volume (a drive) is online. name is ""
// for a normal root and the label for a removable root's child.
type Gate interface {
	Online(root, name string) bool
	MarkOffline(root, name, reason string)
}

// guarded reports whether a missing or empty volume must keep its rows.
// Removable roots are always guarded; normal roots only when a Gate is set.
func (s *Scanner) guarded(root config.Root) bool {
	return s.Gate != nil || root.Removable
}

// online reports whether the volume holding rel may be scanned. The top of a
// removable root is not itself a volume.
func (s *Scanner) online(root config.Root, rel string) bool {
	if s.Gate == nil || (root.Removable && rel == "") {
		return true
	}
	return s.Gate.Online(root.Name, volumes.VolumeOf(root, rel))
}

// markOffline warns only on the online->offline transition; repeats while
// the volume is already offline log at Debug.
func (s *Scanner) markOffline(root config.Root, name, reason string) {
	level := slog.LevelWarn
	if s.Gate != nil && !s.Gate.Online(root.Name, name) {
		level = slog.LevelDebug
	}
	slog.Default().Log(context.Background(), level, "index: volume offline, keeping its rows",
		"root", root.Name, "volume", name, "reason", reason)
	if s.Gate != nil {
		s.Gate.MarkOffline(root.Name, name, reason)
	}
}

// OnUpload has f told of every unfinished upload a scan comes across. It must
// take no lock a scan may be under.
func (s *Scanner) OnUpload(f func(path string, fi fs.FileInfo)) { s.onUpload.Store(f) }

// isTrickplay reports whether a folder holds Jellyfin's seek-preview images
// ("Movie.trickplay"). They are never indexed, whatever ShowHidden says.
func isTrickplay(name string) bool {
	return strings.HasSuffix(strings.ToLower(name), ".trickplay")
}

// isNote reports whether a file is one Jellyfin, Emby or Kodi keep what they
// know in ("Movie.nfo"). They are left out unless ShowHidden.
func isNote(name string) bool {
	return strings.HasSuffix(strings.ToLower(name), ".nfo")
}

// isVolumeTop reports whether rel is the top folder of a volume.
func isVolumeTop(root config.Root, rel string) bool {
	if !root.Removable {
		return rel == ""
	}
	return rel != "" && !strings.Contains(rel, "/")
}

func readReason(err error) string {
	if errors.Is(err, fs.ErrNotExist) {
		return "missing"
	}
	return "io-error"
}

// visibleCount counts the non-hidden entries, as the volume Monitor does
// (whatever ShowHidden says), so both agree on what an empty top is.
func visibleCount(entries []fs.DirEntry) int {
	n := 0
	for _, ent := range entries {
		if !strings.HasPrefix(ent.Name(), ".") {
			n++
		}
	}
	return n
}

// volumeGone returns why the volume holding rel looks absent ("missing",
// "io-error" or "empty"), or "" when its top folder has visible entries.
func (s *Scanner) volumeGone(root config.Root, rel string) string {
	abs, err := s.Roots.Abs(root, volumes.VolumeOf(root, rel))
	if err != nil {
		return readReason(err)
	}
	entries, err := os.ReadDir(abs)
	if err != nil {
		return readReason(err)
	}
	if visibleCount(entries) == 0 {
		return "empty"
	}
	return ""
}

// ScanAll recursively scans every configured root. It returns an error only
// for database failures or context cancellation.
func (s *Scanner) ScanAll(ctx context.Context) error {
	for _, r := range s.Roots.List() {
		if err := s.ScanDir(ctx, r, "", true); err != nil {
			return err
		}
	}
	return nil
}

// emptyRoots lists the roots of which nothing has been indexed yet.
func (s *Scanner) emptyRoots() []config.Root {
	var out []config.Root
	for _, r := range s.Roots.List() {
		var some bool
		if err := s.Store.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM files WHERE root=?)`, r.Name).Scan(&some); err == nil && !some {
			out = append(out, r)
		}
	}
	return out
}

type known struct {
	FileRow
	probedMTime sql.NullInt64
}

type pending struct {
	name, rel string
	isDir     bool
	kind      media.Kind
	size      int64
	mtime     int64
	old       *known // nil when new
	changed   bool   // counts as a change for events
	probe     bool
}

func joinRel(parent, name string) string {
	if parent == "" {
		return name
	}
	return parent + "/" + name
}

func eventData(root config.Root, rel string) string {
	if rel == "" {
		return root.Name
	}
	return root.Name + "/" + rel
}

func isMedia(k media.Kind) bool {
	return k == media.KindImage || k == media.KindVideo || k == media.KindAudio
}

func (s *Scanner) loadKnown(root, parentRel string) (map[string]*known, error) {
	rows, err := s.Store.DB.Query(`SELECT `+fileCols+`, probed_mtime FROM files WHERE root=? AND parent_rel=?`, root, parentRel)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]*known{}
	for rows.Next() {
		var k known
		var kind string
		var w, h, dur sql.NullInt64
		var broken sql.NullString
		if err := rows.Scan(&k.ID, &k.Root, &k.Rel, &k.ParentRel, &k.Name, &k.IsDir, &kind, &k.Size, &k.MTime,
			&w, &h, &dur, &k.HasEmbeddedArt, &broken, &k.Probed, &k.AddedAt, &k.probedMTime); err != nil {
			return nil, err
		}
		k.Kind = media.Kind(kind)
		k.Broken = broken.String
		out[k.Name] = &k
	}
	return out, rows.Err()
}

// deleteEntry removes the row for rel and, for a directory, every descendant.
// Descendants are matched with a byte-wise range ('/' is followed by '0'), which
// is case-sensitive, needs no escaping and can use the UNIQUE(root,rel) index.
func deleteEntry(tx *sql.Tx, root, rel string, isDir bool) error {
	if !isDir {
		// Another file of that name may come: it is not the cover put here.
		if _, err := tx.Exec(`DELETE FROM cover_files WHERE root=? AND rel=?`, root, rel); err != nil {
			return err
		}
		_, err := tx.Exec(`DELETE FROM files WHERE root=? AND rel=?`, root, rel)
		return err
	}
	if _, err := tx.Exec(`DELETE FROM cover_files WHERE root=? AND rel >= ? AND rel < ?`, root, rel+"/", rel+"0"); err != nil {
		return err
	}
	_, err := tx.Exec(`DELETE FROM files WHERE root=? AND (rel=? OR (rel >= ? AND rel < ?))`,
		root, rel, rel+"/", rel+"0")
	return err
}

type deletion struct {
	rel   string
	isDir bool
}

// ScanDir indexes the immediate children of rel (descending into
// subdirectories only when recursive is set).
func (s *Scanner) ScanDir(ctx context.Context, root config.Root, rel string, recursive bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !s.online(root, rel) || volumes.InTrash(root, rel) {
		return nil
	}
	if s.resting != nil && s.resting(root, rel) {
		return nil
	}
	unlock := s.hold(root, rel)
	defer unlock()
	// Our own reading of this folder is over before its subfolders are gone
	// into: pause may wait there for days, and use of the drive must count.
	read := func() {}
	if s.reading != nil {
		read = sync.OnceFunc(s.reading(root, rel))
		defer read()
	}
	log := slog.Default()
	guard := s.guarded(root)
	volTop := guard && isVolumeTop(root, rel)
	abs, err := s.Roots.Abs(root, rel)
	if err != nil {
		if volTop {
			s.markOffline(root, volumes.VolumeOf(root, rel), readReason(err))
			return nil
		}
		log.Warn("index: skipping directory", "root", root.Name, "rel", rel, "err", err)
		return nil
	}
	entries, err := os.ReadDir(abs)
	if err != nil {
		if volTop {
			s.markOffline(root, volumes.VolumeOf(root, rel), readReason(err))
			return nil
		}
		if errors.Is(err, fs.ErrNotExist) && rel != "" {
			return s.removeVanishedDir(root, rel)
		}
		log.Warn("index: cannot read directory", "path", abs, "err", err)
		return nil
	}
	existing, err := s.loadKnown(root.Name, rel)
	if err != nil {
		return err
	}

	seen := map[string]bool{}
	var work []pending
	var subdirs []string
	dirChanged := false
	var deletes []deletion // rels whose subtree must go
	var probeIDs []int64

	for _, ent := range entries {
		name := ent.Name()
		if f, _ := s.onUpload.Load().(func(string, fs.FileInfo)); f != nil && volumes.IsUpload(name) {
			if fi, err := ent.Info(); err == nil {
				f(filepath.Join(abs, name), fi)
			}
		}
		if (!s.ShowHidden && strings.HasPrefix(name, ".")) || (ent.IsDir() && isTrickplay(name)) ||
			(!s.ShowHidden && !ent.IsDir() && isNote(name)) || volumes.IsUpload(name) || volumes.InTrash(root, joinRel(rel, name)) {
			continue
		}
		info, err := s.info(ent) // lstat-based
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				seen[name] = true // unreadable (e.g. drive pulled): keep its row
			}
			continue
		}
		childRel := joinRel(rel, name)
		isDir := info.IsDir()
		if info.Mode()&fs.ModeSymlink != 0 {
			if _, err := s.Roots.Abs(root, childRel); err != nil {
				continue // escapes the root or dangling
			}
			st, err := os.Stat(filepath.Join(abs, name))
			if err != nil || st.IsDir() || !st.Mode().IsRegular() {
				continue // symlinked directories are never followed
			}
			info = st
		} else if !isDir && !info.Mode().IsRegular() {
			continue
		}
		seen[name] = true

		p := pending{name: name, rel: childRel, isDir: isDir, mtime: info.ModTime().UnixMilli()}
		if isDir {
			p.kind = media.KindDir
			subdirs = append(subdirs, childRel)
		} else {
			p.kind = media.KindOf(name)
			p.size = info.Size()
		}
		old := existing[name]
		if old != nil && old.IsDir != isDir {
			// Type flipped (dir <-> file): drop the old subtree, insert fresh.
			deletes = append(deletes, deletion{childRel, true})
			dirChanged = true
			old = nil
		}
		p.old = old
		switch {
		case old == nil:
			p.changed = true
			p.probe = isMedia(p.kind)
		case old.Size == p.size && old.MTime == p.mtime:
			// Unchanged: leave the row alone.
			if isMedia(p.kind) && (!old.probedMTime.Valid || (old.Broken != "" && old.probedMTime.Int64 != p.mtime)) {
				probeIDs = append(probeIDs, old.ID)
			}
			continue
		default:
			// A directory's own size/mtime shifts whenever its contents do;
			// that is not a change to *this* listing.
			p.changed = !isDir
			p.probe = isMedia(p.kind)
		}
		work = append(work, p)
	}
	if volTop && visibleCount(entries) == 0 && len(existing) > 0 {
		// An empty volume top is an unmounted drive, not deleted files.
		s.markOffline(root, volumes.VolumeOf(root, rel), "empty")
		return nil
	}
	for name, k := range existing {
		if !seen[name] {
			if guard && root.Removable && rel == "" && k.IsDir && !strings.HasPrefix(name, ".") {
				// A label gone from a removable root is an unplugged drive.
				s.markOffline(root, name, "missing")
				continue
			}
			deletes = append(deletes, deletion{k.Rel, k.IsDir})
			dirChanged = true
		}
	}
	if err := s.enqueueProbes(probeIDs); err != nil {
		return err
	}
	if len(deletes) > 0 && guard && !(root.Removable && rel == "") {
		// The drive may have gone while this folder was being read.
		if s.beforeDeletes != nil {
			s.beforeDeletes()
		}
		if reason := s.volumeGone(root, rel); reason != "" {
			s.markOffline(root, volumes.VolumeOf(root, rel), reason)
			return nil
		}
	}

	// Writes, in transactions of at most batchSize rows.
	for i := 0; i < len(deletes); i += batchSize {
		if err := ctx.Err(); err != nil {
			return err
		}
		end := min(i+batchSize, len(deletes))
		if err := s.inTx(func(tx *sql.Tx) error {
			for _, d := range deletes[i:end] {
				if err := deleteEntry(tx, root.Name, d.rel, d.isDir); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	for i := 0; i < len(work); i += batchSize {
		if err := ctx.Err(); err != nil {
			return err
		}
		end := min(i+batchSize, len(work))
		ids := make([]int64, end-i)
		now := time.Now().UnixMilli()
		if err := s.inTx(func(tx *sql.Tx) error {
			stmt, err := tx.Prepare(`INSERT INTO files(root,rel,parent_rel,name,is_dir,kind,size,mtime,added_at)
				VALUES(?,?,?,?,?,?,?,?,?)
				ON CONFLICT(root,rel) DO UPDATE SET name=excluded.name, is_dir=excluded.is_dir,
					kind=excluded.kind, size=excluded.size, mtime=excluded.mtime
				RETURNING id`)
			if err != nil {
				return err
			}
			defer stmt.Close()
			for j, p := range work[i:end] {
				if err := stmt.QueryRow(root.Name, p.rel, rel, p.name, p.isDir, string(p.kind), p.size, p.mtime, now).Scan(&ids[j]); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return err
		}
		var batchProbe []int64
		for j, p := range work[i:end] {
			if p.changed {
				dirChanged = true
			}
			if p.probe {
				batchProbe = append(batchProbe, ids[j])
			}
		}
		if err := s.enqueueProbes(batchProbe); err != nil {
			return err
		}
	}
	if rel != "" {
		if err := s.updateItemFolder(root.Name, rel); err != nil {
			return err
		}
	}
	if dirChanged && s.Bus != nil {
		s.Bus.Publish(events.Event{Type: "dir", Data: eventData(root, rel)})
	}

	read()
	if recursive {
		unlock()
		for _, sub := range subdirs {
			if s.pause != nil {
				if err := s.pause(ctx); err != nil {
					return err
				}
			}
			if err := s.ScanDir(ctx, root, sub, true); err != nil {
				return err
			}
		}
	}
	return nil
}

// hold takes Moving and returns what lets go of it (at most once).
func (s *Scanner) hold(root config.Root, rel string) func() {
	if s.Moving == nil {
		return func() {}
	}
	return s.Moving.Lock(s.Roots.List(), volumes.Ref{Root: root, Rel: rel})
}

func (s *Scanner) info(ent fs.DirEntry) (fs.FileInfo, error) {
	if s.entryInfo != nil {
		return s.entryInfo(ent)
	}
	return ent.Info()
}

func (s *Scanner) enqueueProbes(ids []int64) error {
	if s.Q == nil {
		return nil
	}
	for _, id := range ids {
		if err := s.Q.Enqueue("probe", id, "", jobs.PrioBackground); err != nil {
			return err
		}
	}
	return nil
}

func (s *Scanner) inTx(fn func(tx *sql.Tx) error) error {
	tx, err := s.Store.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// removeVanishedDir handles a rescan of a directory that no longer exists.
// When its whole volume looks gone, the rows are kept and the volume is
// marked offline instead.
func (s *Scanner) removeVanishedDir(root config.Root, rel string) error {
	if s.guarded(root) {
		if reason := s.volumeGone(root, rel); reason != "" {
			s.markOffline(root, volumes.VolumeOf(root, rel), reason)
			return nil
		}
	}
	if err := s.inTx(func(tx *sql.Tx) error { return deleteEntry(tx, root.Name, rel, true) }); err != nil {
		return err
	}
	if s.Bus != nil {
		parent := ""
		if i := strings.LastIndexByte(rel, '/'); i >= 0 {
			parent = rel[:i]
		}
		s.Bus.Publish(events.Event{Type: "dir", Data: eventData(root, parent)})
	}
	return nil
}

// updateItemFolder recomputes the item_folders row for the directory at rel.
func (s *Scanner) updateItemFolder(root, rel string) error {
	dir, err := s.Store.Lookup(root, rel)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	kids, err := s.Store.Children(root, rel)
	if err != nil {
		return err
	}
	art := map[string]bool{} // put here to be its cover: a clip is not something to play
	rows, err := s.Store.DB.Query(`SELECT a.rel FROM files f JOIN cover_files a ON a.root=f.root AND a.rel=f.rel WHERE f.root=? AND f.parent_rel=?`, root, rel)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var a string
		if err := rows.Scan(&a); err != nil {
			return err
		}
		art[a] = true
	}
	if err := rows.Close(); err != nil {
		return err
	}
	children := make([]media.Child, 0, len(kids))
	for _, k := range kids {
		if art[k.Rel] && k.Kind == media.KindVideo && !media.IsCover(k.Name) {
			continue
		}
		children = append(children, media.Child{ID: k.ID, Name: k.Name, Kind: k.Kind, HasEmbeddedArt: k.HasEmbeddedArt})
	}
	it, ok := media.DetectItem(children)
	if !ok {
		_, err := s.Store.DB.Exec(`DELETE FROM item_folders WHERE dir_id=?`, dir.ID)
		return err
	}
	mains, err := json.Marshal(it.Main)
	if err != nil {
		return err
	}
	nz := func(v int64) any {
		if v == 0 {
			return nil
		}
		return v
	}
	_, err = s.Store.DB.Exec(`INSERT INTO item_folders(dir_id,folder_img_id,cover_video_id,cover_image_id,main_ids)
		VALUES(?,?,?,?,?)
		ON CONFLICT(dir_id) DO UPDATE SET folder_img_id=excluded.folder_img_id,
			cover_video_id=excluded.cover_video_id, cover_image_id=excluded.cover_image_id,
			main_ids=excluded.main_ids`,
		dir.ID, nz(it.FolderImg), nz(it.CoverVideo), nz(it.CoverImage), string(mains))
	return err
}
