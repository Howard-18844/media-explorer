// Package index scans the media roots into SQLite and serves folder listings
// from that index.
package index

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/davidho/media-explorer/internal/events"
	"github.com/davidho/media-explorer/internal/execx"
	"github.com/davidho/media-explorer/internal/jobs"
	"github.com/davidho/media-explorer/internal/media"
	"github.com/davidho/media-explorer/internal/pathsafe"
	"github.com/davidho/media-explorer/internal/probe"
)

// FileRow is one indexed directory entry. MTime is Unix milliseconds.
type FileRow struct {
	ID                   int64
	Root, Rel, ParentRel string
	Name                 string
	IsDir                bool
	Kind                 media.Kind
	Size, MTime          int64
	Width, Height        int
	DurationMs           int64
	HasEmbeddedArt       bool
	Broken               string
	// Probed is true when the stored probe result belongs to the current
	// file version (probed_mtime = mtime).
	Probed bool
	// AddedAt is when the row was first indexed (Unix ms); rescans keep it.
	AddedAt int64
}

// Store reads and writes the files and item_folders tables.
type Store struct{ DB *sql.DB }

const fileCols = `id, root, rel, parent_rel, name, is_dir, kind, size, mtime,
	width, height, duration_ms, has_embedded_art, broken,
	(probed_mtime IS NOT NULL AND probed_mtime = mtime), added_at`

type scanner interface{ Scan(dest ...any) error }

func scanRow(s scanner) (FileRow, error) {
	var r FileRow
	var kind string
	var w, h, dur sql.NullInt64
	var broken sql.NullString
	err := s.Scan(&r.ID, &r.Root, &r.Rel, &r.ParentRel, &r.Name, &r.IsDir, &kind, &r.Size, &r.MTime,
		&w, &h, &dur, &r.HasEmbeddedArt, &broken, &r.Probed, &r.AddedAt)
	if err != nil {
		return FileRow{}, err
	}
	r.Kind = media.Kind(kind)
	r.Width, r.Height, r.DurationMs, r.Broken = int(w.Int64), int(h.Int64), dur.Int64, broken.String
	return r, nil
}

// Children lists the entries directly inside parentRel ("" for the root
// itself), ordered by name.
func (s Store) Children(root, parentRel string) ([]FileRow, error) {
	rows, err := s.DB.Query(`SELECT `+fileCols+` FROM files WHERE root=? AND parent_rel=? ORDER BY name`, root, parentRel)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FileRow
	for rows.Next() {
		r, err := scanRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Select returns the rows of files (aliased f) matching where, in order,
// keeping only those keep accepts (nil keeps all), and stopping once limit
// rows are kept (limit <= 0: no limit). where and order are SQL fragments
// written by the caller; values go in args.
func (s Store) Select(ctx context.Context, where, order string, args []any, limit int, keep func(FileRow) bool) ([]FileRow, error) {
	q := `SELECT ` + fileCols + ` FROM files f WHERE ` + where
	if order != "" {
		q += ` ORDER BY ` + order
	}
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FileRow
	for rows.Next() {
		r, err := scanRow(rows)
		if err != nil {
			return nil, err
		}
		if keep != nil && !keep(r) {
			continue
		}
		out = append(out, r)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, rows.Err()
}

// Get returns the row with the given id (sql.ErrNoRows when absent).
func (s Store) Get(id int64) (FileRow, error) {
	return scanRow(s.DB.QueryRow(`SELECT `+fileCols+` FROM files WHERE id=?`, id))
}

// Lookup returns the row for (root, rel) (sql.ErrNoRows when absent).
func (s Store) Lookup(root, rel string) (FileRow, error) {
	return scanRow(s.DB.QueryRow(`SELECT `+fileCols+` FROM files WHERE root=? AND rel=?`, root, rel))
}

// Item returns the item-folder detection result for a directory.
func (s Store) Item(dirID int64) (media.Item, bool, error) {
	var it media.Item
	var fi, cv, ci sql.NullInt64
	var mains string
	err := s.DB.QueryRow(`SELECT folder_img_id, cover_video_id, cover_image_id, main_ids
		FROM item_folders WHERE dir_id=?`, dirID).Scan(&fi, &cv, &ci, &mains)
	if errors.Is(err, sql.ErrNoRows) {
		return media.Item{}, false, nil
	}
	if err != nil {
		return media.Item{}, false, err
	}
	it.FolderImg, it.CoverVideo, it.CoverImage = fi.Int64, cv.Int64, ci.Int64
	if err := json.Unmarshal([]byte(mains), &it.Main); err != nil {
		return media.Item{}, false, err
	}
	return it, true, nil
}

// SetProbe stores a probe result and records mtime as the probed mtime.
func (s Store) SetProbe(id int64, p probe.Result, mtime int64) error {
	codecs, err := json.Marshal(map[string]string{"video": p.VideoCodec, "audio": p.AudioCodec})
	if err != nil {
		return err
	}
	_, err = s.DB.Exec(`UPDATE files SET width=?, height=?, duration_ms=?, codecs=?,
		has_embedded_art=?, broken=?, text_subs=?, probed_mtime=? WHERE id=?`,
		p.Width, p.Height, p.DurationMs, string(codecs), p.HasEmbeddedArt,
		sql.NullString{String: p.Broken, Valid: p.Broken != ""},
		sql.NullInt64{Int64: int64(p.TextSubs), Valid: p.Broken == ""}, mtime, id)
	return err
}

// probeEventWindow is the minimum gap between two "dir" events for the same
// parent caused by probe results.
var probeEventWindow = 500 * time.Millisecond

// dirCoalescer publishes a "dir" event per directory at most once per window,
// on the trailing edge, so a burst of probes in one folder costs open
// listings a single reload that already sees every result of the burst.
type dirCoalescer struct {
	bus     *events.Bus
	window  time.Duration
	mu      sync.Mutex
	pending map[string]bool
}

func (c *dirCoalescer) notify(data string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pending[data] {
		return
	}
	c.pending[data] = true
	time.AfterFunc(c.window, func() {
		c.mu.Lock()
		delete(c.pending, data)
		c.mu.Unlock()
		c.bus.Publish(events.Event{Type: "dir", Data: data})
	})
}

// ProbeHandler returns the queue handler for "probe" jobs. After a result is
// persisted it publishes (coalesced) a "dir" event for the file's parent on
// bus, when non-nil, so open listings pick up the new metadata. onProbed, when
// non-nil, receives the updated row together with the priority the probe job
// ran at (so follow-up work can inherit it). live, when non-nil, must report
// the file's volume online before a broken result is persisted.
func ProbeHandler(store Store, roots pathsafe.Roots, live Liveness, r execx.Runner, bus *events.Bus, onProbed func(FileRow, int)) jobs.Handler {
	var dirs *dirCoalescer
	if bus != nil {
		dirs = &dirCoalescer{bus: bus, window: probeEventWindow, pending: map[string]bool{}}
	}
	return func(ctx context.Context, j jobs.Job) error {
		row, err := store.Get(j.TargetID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil // file was deleted since the job was queued
		}
		if err != nil {
			return err
		}
		root, _, err := roots.Split(row.Root)
		if err != nil {
			return err
		}
		abs, err := roots.Abs(root, row.Rel)
		if err != nil {
			return err
		}
		// An unreadable source (drive unplugged, file gone) says nothing
		// about the file: fail for a retry instead of recording it broken.
		if _, err := os.Stat(abs); err != nil {
			return fmt.Errorf("probe %s/%s: source unavailable: %w", row.Root, row.Rel, err)
		}
		res := probe.Probe(ctx, r, abs)
		if res.Canceled {
			if err := ctx.Err(); err != nil {
				return err
			}
			return context.Canceled
		}
		if res.Broken != "" {
			// Vanished, drive pulled or reads failing while probing: retry
			// rather than record the file broken for good.
			if err := SourceReadable(live, root, row.Rel, abs); err != nil {
				return fmt.Errorf("probe %s/%s: %w", row.Root, row.Rel, err)
			}
		}
		if err := store.SetProbe(row.ID, res, row.MTime); err != nil {
			return err
		}
		if dirs != nil {
			dirs.notify(eventData(root, row.ParentRel))
		}
		if onProbed != nil {
			updated, err := store.Get(row.ID)
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			onProbed(updated, j.Priority)
		}
		return nil
	}
}
