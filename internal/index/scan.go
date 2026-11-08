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

	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/events"
	"github.com/davidho/media-explorer/internal/jobs"
	"github.com/davidho/media-explorer/internal/media"
	"github.com/davidho/media-explorer/internal/pathsafe"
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
			&w, &h, &dur, &k.HasEmbeddedArt, &broken, &k.Probed, &k.probedMTime); err != nil {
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
		_, err := tx.Exec(`DELETE FROM files WHERE root=? AND rel=?`, root, rel)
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
	log := slog.Default()
	abs, err := s.Roots.Abs(root, rel)
	if err != nil {
		log.Warn("index: skipping directory", "root", root.Name, "rel", rel, "err", err)
		return nil
	}
	entries, err := os.ReadDir(abs)
	if err != nil {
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
		if !s.ShowHidden && strings.HasPrefix(name, ".") {
			continue
		}
		info, err := ent.Info() // lstat-based; err means it vanished mid-scan
		if err != nil {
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
	for name, k := range existing {
		if !seen[name] {
			deletes = append(deletes, deletion{k.Rel, k.IsDir})
			dirChanged = true
		}
	}
	if err := s.enqueueProbes(probeIDs); err != nil {
		return err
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
		if err := s.inTx(func(tx *sql.Tx) error {
			stmt, err := tx.Prepare(`INSERT INTO files(root,rel,parent_rel,name,is_dir,kind,size,mtime)
				VALUES(?,?,?,?,?,?,?,?)
				ON CONFLICT(root,rel) DO UPDATE SET name=excluded.name, is_dir=excluded.is_dir,
					kind=excluded.kind, size=excluded.size, mtime=excluded.mtime
				RETURNING id`)
			if err != nil {
				return err
			}
			defer stmt.Close()
			for j, p := range work[i:end] {
				if err := stmt.QueryRow(root.Name, p.rel, rel, p.name, p.isDir, string(p.kind), p.size, p.mtime).Scan(&ids[j]); err != nil {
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

	if recursive {
		for _, sub := range subdirs {
			if err := s.ScanDir(ctx, root, sub, true); err != nil {
				return err
			}
		}
	}
	return nil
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
func (s *Scanner) removeVanishedDir(root config.Root, rel string) error {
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
	children := make([]media.Child, 0, len(kids))
	for _, k := range kids {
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
