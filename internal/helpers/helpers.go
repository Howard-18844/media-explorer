// Package helpers keeps copies of videos that browsers cannot play well as they
// are: the picture unchanged, the sound as AAC stereo, and a list of jump points.
// A copy plays directly, so nothing is converted while somebody watches. They are
// made for videos somebody opened lately or is in the middle of, only while the
// app is not used, and live in the data folder under a size limit.
package helpers

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/davidho/media-explorer/internal/execx"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/jobs"
	"github.com/davidho/media-explorer/internal/pathsafe"
	"github.com/davidho/media-explorer/internal/volumes"
)

// Job is the kind of a copying job; its target is the video.
const Job = "helper"

// prio is last of the background work: a copy only saves work later, and needs
// to know which videos have no jump points.
const prio = jobs.PrioBackground - 7

const (
	timeout   = 2 * time.Hour
	recent    = 30 * 24 * time.Hour // how long an opened video counts as likely to be played
	minFree   = 5 << 30             // never leave the disk with less
	defaultGB = 20
)

// Settings are those of the whole server.
type Settings struct {
	On      bool `json:"on"`
	LimitGB int  `json:"limitGB"`
}

// Maker makes, finds and throws away the copies.
type Maker struct {
	Store index.Store
	Roots pathsafe.Roots
	Live  index.Liveness // nil: every drive is there
	R     execx.Runner
	Q     *jobs.Queue
	// Resting says whether f is on a drive left to sleep; nil: none is.
	Resting func(f index.FileRow) bool
	Dir     string
	// Free is the space left on the disk of Dir; tests replace it.
	Free func(dir string) (int64, error)

	mu      sync.Mutex
	skipped map[int64]time.Time // videos passed over for a while, so the others get their turn
}

// later is how long a video whose copy failed or did not fit waits for another try.
const later = time.Hour

func (m *Maker) skip(id int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.skipped == nil {
		m.skipped = map[int64]time.Time{}
	}
	m.skipped[id] = time.Now()
}

// due says that f may be tried now and its drive is there.
func (m *Maker) due(f index.FileRow) bool {
	m.mu.Lock()
	at, ok := m.skipped[f.ID]
	m.mu.Unlock()
	return (!ok || time.Since(at) >= later) && m.reachable(f)
}

// forget: the room or the choices changed, so everything may be tried again.
func (m *Maker) forget() {
	m.mu.Lock()
	m.skipped = nil
	m.mu.Unlock()
}

// Start removes what a copy broken off by the last stop left behind.
func (m *Maker) Start() {
	left, _ := filepath.Glob(filepath.Join(m.Dir, "*.tmp"))
	for _, f := range left {
		os.Remove(f)
	}
}

// Settings reads them; on with 20 GB when nobody chose.
func (m *Maker) Settings() (Settings, error) {
	s := Settings{On: true, LimitGB: defaultGB}
	rows, err := m.Store.DB.Query(`SELECT key, value FROM stream_settings WHERE key IN ('helpers_on','helpers_limit_gb')`)
	if err != nil {
		return s, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return s, err
		}
		if k == "helpers_on" {
			s.On = v != "0"
		} else if n, err := strconv.Atoi(v); err == nil {
			s.LimitGB = n
		}
	}
	return s, rows.Err()
}

// SetSettings saves them and brings the copies in line.
func (m *Maker) SetSettings(ctx context.Context, s Settings) error {
	m.forget()
	on := "0"
	if s.On {
		on = "1"
	}
	for k, v := range map[string]string{"helpers_on": on, "helpers_limit_gb": strconv.Itoa(s.LimitGB)} {
		if _, err := m.Store.DB.Exec(`INSERT INTO stream_settings(key,value) VALUES(?,?)
			ON CONFLICT(key) DO UPDATE SET value=excluded.value`, k, v); err != nil {
			return err
		}
	}
	if _, err := m.shrink(int64(s.LimitGB)<<30, 1<<62); err != nil {
		return err
	}
	return m.Kick(ctx)
}

// Used is the space the copies take and how many there are.
func (m *Maker) Used() (bytes int64, count int, err error) {
	err = m.Store.DB.QueryRow(`SELECT COALESCE(SUM(bytes),0), COUNT(*) FROM helper_copies WHERE name<>''`).Scan(&bytes, &count)
	return
}

// Opened notes that somebody opened this video.
func (m *Maker) Opened(f index.FileRow) error {
	_, err := m.Store.DB.Exec(`INSERT INTO opened_files(root,rel,at) VALUES(?,?,?)
		ON CONFLICT(root,rel) DO UPDATE SET at=excluded.at`, f.Root, f.Rel, time.Now().UnixMilli())
	return err
}

// Find is the path of the copy of this version of the video; finding it counts as using it.
func (m *Maker) Find(f index.FileRow) (string, bool) {
	var name string
	err := m.Store.DB.QueryRow(`SELECT name FROM helper_copies WHERE root=? AND rel=? AND size=? AND mtime=? AND name<>''`,
		f.Root, f.Rel, f.Size, f.MTime).Scan(&name)
	if err != nil {
		return "", false
	}
	p := filepath.Join(m.Dir, filepath.Base(name))
	if _, err := os.Stat(p); err != nil {
		return "", false
	}
	if _, err := m.Store.DB.Exec(`UPDATE helper_copies SET used_at=? WHERE root=? AND rel=?`, time.Now().UnixMilli(), f.Root, f.Rel); err != nil {
		slog.Warn("helper copy", "err", err)
	}
	return p, true
}

// Clear removes every copy, and forgets which videos could not be copied.
func (m *Maker) Clear() error {
	m.forget()
	if _, err := m.shrink(0, 1<<62); err != nil {
		return err
	}
	_, err := m.Store.DB.Exec(`DELETE FROM helper_copies WHERE name=''`)
	return err
}

// shrink removes copies used before before, the longest unused first, until they
// take no more than max. fits says whether that was reached.
func (m *Maker) shrink(max, before int64) (fits bool, err error) {
	for {
		used, _, err := m.Used()
		if err != nil || used <= max {
			return err == nil, err
		}
		var root, rel, name string
		err = m.Store.DB.QueryRow(`SELECT root, rel, name FROM helper_copies WHERE name<>'' AND used_at<?
			ORDER BY used_at LIMIT 1`, before).Scan(&root, &rel, &name)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		// Only ever a file inside Dir.
		if err := os.Remove(filepath.Join(m.Dir, filepath.Base(name))); err != nil && !errors.Is(err, os.ErrNotExist) {
			return false, err // being played, on Windows: try again another time
		}
		if _, err := m.Store.DB.Exec(`DELETE FROM helper_copies WHERE root=? AND rel=?`, root, rel); err != nil {
			return false, err
		}
	}
}

// wanted picks the videos that need a copy and have none for this version: the
// picture is one browsers show, and the sound is not or there are no jump points.
const wanted = `f.is_dir=0 AND f.kind='video' AND f.size<=?
	AND lower(COALESCE(json_extract(f.codecs,'$.video'),'')) IN ('h264','hevc','vp8','vp9','av1')
	AND (lower(COALESCE(json_extract(f.codecs,'$.audio'),'')) NOT IN ('','aac','mp3','opus','flac','vorbis')
		AND lower(json_extract(f.codecs,'$.audio')) NOT LIKE 'pcm\_%' ESCAPE '\'
		OR EXISTS(SELECT 1 FROM jump_points j WHERE j.root=f.root AND j.rel=f.rel AND j.size=f.size AND j.mtime=f.mtime AND j.indexed=0))
	AND NOT EXISTS(SELECT 1 FROM helper_copies h WHERE h.root=f.root AND h.rel=f.rel AND h.size=f.size AND h.mtime=f.mtime)
	AND ` + lately + `>?`

// lately is when the video was last opened or watched.
const lately = `MAX(COALESCE((SELECT o.at FROM opened_files o WHERE o.root=f.root AND o.rel=f.rel),0),
	COALESCE((SELECT MAX(p.updated_at) FROM watch_progress p WHERE p.root=f.root AND p.rel=f.rel),0))`

// Kick queues the copy that is wanted most, if any. One at a time: the queue
// stays short, and each job goes on to the next.
func (m *Maker) Kick(ctx context.Context) error {
	s, err := m.Settings()
	if err != nil || !s.On {
		return err
	}
	since := time.Now().Add(-recent).UnixMilli()
	rows, err := m.Store.Select(ctx, wanted, lately+" DESC", []any{int64(s.LimitGB) << 30, since}, 1, m.due)
	if err != nil || len(rows) == 0 {
		return err
	}
	return m.Q.Enqueue(Job, rows[0].ID, "", prio)
}

func (m *Maker) reachable(f index.FileRow) bool {
	if m.Resting != nil && m.Resting(f) {
		return false
	}
	if m.Live == nil {
		return true
	}
	root, _, err := m.Roots.Split(f.Root)
	return err == nil && m.Live.Online(root.Name, volumes.VolumeOf(root, f.Rel))
}

var errNoRoom = errors.New("no room for another helper copy")

// Handler makes one copy, then queues the next.
func (m *Maker) Handler() jobs.Handler {
	return func(ctx context.Context, j jobs.Job) error {
		err := m.one(ctx, j.TargetID)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// Neither a video that fails nor one too large may stand in front of the others.
		if err != nil {
			m.skip(j.TargetID)
			if !errors.Is(err, errNoRoom) {
				slog.Warn("helper copy", "video", j.TargetID, "err", err)
			}
		}
		// This job still counts as running, but the next one has another target.
		return m.Kick(ctx)
	}
}

func (m *Maker) one(ctx context.Context, id int64) error {
	s, err := m.Settings()
	if err != nil || !s.On {
		return err
	}
	f, err := m.Store.Get(id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // deleted since queued
	}
	if err != nil {
		return err
	}
	var done int
	if err := m.Store.DB.QueryRow(`SELECT COUNT(*) FROM helper_copies WHERE root=? AND rel=? AND size=? AND mtime=?`,
		f.Root, f.Rel, f.Size, f.MTime).Scan(&done); err != nil || done > 0 {
		return err
	}
	var used int64
	if err := m.Store.DB.QueryRow(`SELECT `+lately+` FROM files f WHERE f.id=?`, id).Scan(&used); err != nil {
		return err
	}
	root, _, err := m.Roots.Split(f.Root)
	if err != nil {
		return err
	}
	abs, err := m.Roots.Abs(root, f.Rel)
	if err != nil {
		return err
	}
	if err := index.SourceReadable(m.Live, root, f.Rel, abs); err != nil {
		return err
	}
	if err := os.MkdirAll(m.Dir, 0o700); err != nil {
		return err
	}
	// Room first. Only copies of videos opened before this one make way, or two
	// would push each other out for ever. A copy is about as large as its video.
	if fits, err := m.shrink(int64(s.LimitGB)<<30-f.Size, used); err != nil {
		return err
	} else if !fits {
		return errNoRoom
	}
	if free, err := m.Free(m.Dir); err != nil {
		return err
	} else if free-f.Size < minFree {
		return errNoRoom
	}
	name, size, err := m.make(ctx, f, abs)
	if err != nil {
		return err
	}
	if st, err := os.Stat(abs); err != nil || st.Size() != f.Size || st.ModTime().UnixMilli() != f.MTime {
		if name != "" {
			os.Remove(filepath.Join(m.Dir, name))
		}
		return nil // changed meanwhile: the next scan tells
	}
	// A copy of an older version goes before its row is replaced.
	var old string
	if m.Store.DB.QueryRow(`SELECT name FROM helper_copies WHERE root=? AND rel=?`, f.Root, f.Rel).Scan(&old) == nil && old != "" && old != name {
		os.Remove(filepath.Join(m.Dir, filepath.Base(old)))
	}
	_, err = m.Store.DB.Exec(`INSERT INTO helper_copies(root,rel,size,mtime,name,bytes,made_at,used_at) VALUES(?,?,?,?,?,?,?,?)
		ON CONFLICT(root,rel) DO UPDATE SET size=excluded.size, mtime=excluded.mtime, name=excluded.name,
		bytes=excluded.bytes, made_at=excluded.made_at, used_at=excluded.used_at`,
		f.Root, f.Rel, f.Size, f.MTime, name, size, time.Now().UnixMilli(), used)
	return err
}

// make writes the copy: MP4, or MKV where MP4 cannot hold the picture. name is
// "" when neither works for this file.
func (m *Maker) make(ctx context.Context, f index.FileRow, abs string) (name string, size int64, err error) {
	sum := sha256.Sum256(fmt.Appendf(nil, "%s|%s|%d|%d", f.Root, f.Rel, f.Size, f.MTime))
	base := hex.EncodeToString(sum[:12])
	tmp := filepath.Join(m.Dir, base+".tmp")
	defer os.Remove(tmp) // gone already when it was renamed
	var video string
	if err := m.Store.DB.QueryRow(`SELECT lower(COALESCE(json_extract(codecs,'$.video'),'')) FROM files WHERE id=?`, f.ID).Scan(&video); err != nil {
		return "", 0, err
	}
	mp4 := []string{"-movflags", "+faststart", "-f", "mp4"}
	if video == "hevc" {
		mp4 = append([]string{"-tag:v", "hvc1"}, mp4...) // Apple plays no other
	}
	stopped := ctx.Err
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for _, out := range []struct {
		ext  string
		args []string
	}{{".mp4", mp4}, {".mkv", []string{"-f", "matroska"}}} {
		args := []string{"-nostdin", "-v", "error", "-y", "-i", abs,
			// V: the moving picture only, not cover art.
			"-map", "0:V:0", "-map", "0:a:0?", "-c:v", "copy", "-c:a", "aac", "-b:a", "256k", "-ac", "2", "-sn", "-dn"}
		_, err := m.R.Run(ctx, "ffmpeg", append(append(args, out.args...), tmp)...)
		if err != nil {
			var exit *execx.ExitError
			// One that takes too long would take as long again: it counts as failed.
			if stopped() == nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
				break
			}
			if ctx.Err() != nil || !errors.As(err, &exit) || exit.Signaled || exit.Code < 0 {
				return "", 0, err // stopped, or ffmpeg itself is the trouble
			}
			slog.Warn("helper copy", "file", f.Name, "err", err)
			continue
		}
		st, err := os.Stat(tmp)
		if err != nil {
			return "", 0, err
		}
		if err := os.Rename(tmp, filepath.Join(m.Dir, base+out.ext)); err != nil {
			return "", 0, err
		}
		return base + out.ext, st.Size(), nil
	}
	// A full disk or a drive pulled out fails like a bad file does.
	root, _, err := m.Roots.Split(f.Root)
	if err != nil {
		return "", 0, err
	}
	if err := index.SourceReadable(m.Live, root, f.Rel, abs); err != nil {
		return "", 0, err
	}
	if free, err := m.Free(m.Dir); err != nil || free < minFree {
		return "", 0, errNoRoom
	}
	return "", 0, nil
}

// ContentType is that of a copy.
func ContentType(path string) string {
	if strings.HasSuffix(path, ".mkv") {
		return "video/x-matroska"
	}
	return "video/mp4"
}
