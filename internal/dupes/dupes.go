// Package dupes finds files that are there more than once, on any drive. By
// size first, then a fingerprint of the start, middle and end, then one of the
// whole file; only equal whole files are called the same. The work goes
// through the job queue in short turns, so it stops within seconds when
// somebody uses the app, and goes on where it was after a restart.
package dupes

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/fileops"
	"github.com/davidho/media-explorer/internal/idle"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/jobs"
	"github.com/davidho/media-explorer/internal/pathsafe"
	"github.com/davidho/media-explorer/internal/volumes"
)

const (
	// Kind is the job kind; the argument is "<run>:<turn>".
	Kind = "dupes"

	piece     = 64 << 10 // read at the start, in the middle and at the end
	chunk     = 1 << 20
	turnTime  = 8 * time.Second
	turnFiles = 2000
	// prioNow is just above background work: it does not wait until nobody
	// uses the app, but still lets everything on screen go first.
	prioNow = jobs.PrioBackground + 10
)

var errChanged = errors.New("changed or not a plain file")

// Service searches and answers.
type Service struct {
	DB     *sql.DB
	Roots  pathsafe.Roots
	Online func(root, vol string) bool // nil: every drive is connected
	Q      *jobs.Queue
	Idle   *idle.Gate // nil: nothing waits
	Files  *fileops.Service

	turn time.Duration // 0: turnTime; tests shorten it
	del  sync.Mutex    // one deletion at a time, so two never take both copies
}

// Status is how the search is going.
type Status struct {
	State     string `json:"state"` // "" (never run), running, done, stopped, failed
	Stage     string `json:"stage"` // quick or full
	MinSize   int64  `json:"minSize"`
	Now       bool   `json:"now"`     // it does not wait until nobody uses the app
	Waiting   bool   `json:"waiting"` // it is waiting for that
	FilesDone int64  `json:"filesDone"`
	FilesAll  int64  `json:"filesAll"`
	BytesDone int64  `json:"bytesDone"`
	BytesAll  int64  `json:"bytesAll"`
	Skipped   int64  `json:"skipped"` // on drives not connected, or not readable
	StartedAt int64  `json:"startedAt"`
	EndedAt   int64  `json:"endedAt"`
	run       int64
}

// Status reads it.
func (s *Service) Status() (Status, error) {
	var st Status
	err := s.DB.QueryRow(`SELECT run, state, stage, min_size, now, files_done, files_all, bytes_done, bytes_all, skipped, started_at, ended_at FROM dupe_run`).
		Scan(&st.run, &st.State, &st.Stage, &st.MinSize, &st.Now, &st.FilesDone, &st.FilesAll, &st.BytesDone, &st.BytesAll, &st.Skipped, &st.StartedAt, &st.EndedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return st, nil
	}
	st.Waiting = st.State == "running" && !st.Now && s.Idle.Busy()
	return st, err
}

// Start searches among files of at least minSize bytes. What was read before
// and has not changed is not read again.
func (s *Service) Start(minSize int64, now bool) error {
	run := time.Now().UnixMilli()
	if _, err := s.DB.Exec(`DELETE FROM file_hashes WHERE NOT EXISTS(SELECT 1 FROM files f WHERE f.root=file_hashes.root AND f.rel=file_hashes.rel)`); err != nil {
		return err
	}
	if _, err := s.DB.Exec(`INSERT INTO dupe_run(id, run, state, min_size, now, started_at) VALUES(1,?,'running',?,?,?)
		ON CONFLICT(id) DO UPDATE SET run=excluded.run, state='running', min_size=excluded.min_size, now=excluded.now, started_at=excluded.started_at,
			ended_at=0, stage='', files_done=0, files_all=0, bytes_done=0, bytes_all=0, skipped=0`,
		run, max(1, minSize), now, run); err != nil {
		return err
	}
	return s.next(run, 0, now)
}

func (s *Service) next(run, turn int64, now bool) error {
	prio := jobs.PrioBackground
	if now {
		prio = prioNow
	}
	return s.Q.Enqueue(Kind, 0, fmt.Sprintf("%d:%d", run, turn), prio)
}

// Stop ends the search after its present turn; what it found stays.
func (s *Service) Stop() error {
	_, err := s.DB.Exec(`UPDATE dupe_run SET state='stopped', ended_at=? WHERE state='running'`, time.Now().UnixMilli())
	return err
}

// Handle does one turn of the search and queues the next.
func (s *Service) Handle(ctx context.Context, j jobs.Job) error {
	a, b, _ := strings.Cut(j.Arg, ":")
	run, _ := strconv.ParseInt(a, 10, 64)
	turn, _ := strconv.ParseInt(b, 10, 64)
	st, err := s.Status()
	if err != nil {
		return err
	}
	if st.State != "running" || st.run != run {
		return nil
	}
	more, err := s.work(ctx, st)
	if ctx.Err() != nil {
		return ctx.Err() // the queue takes it up again after the restart
	}
	if err != nil {
		slog.Error("dupes: search failed", "err", err)
		_, _ = s.DB.Exec(`UPDATE dupe_run SET state='failed', ended_at=? WHERE run=?`, time.Now().UnixMilli(), run)
		return nil
	}
	if !more {
		_, err := s.DB.Exec(`UPDATE dupe_run SET state='done', ended_at=? WHERE run=? AND state='running'`, time.Now().UnixMilli(), run)
		return err
	}
	return s.next(run, turn+1, st.Now)
}

// valid joins files f with their fingerprints h, if those are of the file as
// it is now.
const valid = `file_hashes h ON h.root=f.root AND h.rel=f.rel AND h.size=f.size AND h.mtime=f.mtime`

const (
	pendQuick = ` FROM files f JOIN (SELECT size FROM files WHERE is_dir=0 AND size>=?1 GROUP BY size HAVING COUNT(*)>1) s ON s.size=f.size
		LEFT JOIN ` + valid + ` WHERE f.is_dir=0 AND COALESCE(h.quick,'')='' AND COALESCE(h.failed,0)<>?2`
	pendFull = ` FROM files f JOIN ` + valid + `
		JOIN (SELECT h.size, h.quick FROM files f JOIN ` + valid + ` WHERE h.quick<>'' AND h.size>=?1 GROUP BY h.size, h.quick HAVING COUNT(*)>1) g
			ON g.size=h.size AND g.quick=h.quick
		WHERE f.is_dir=0 AND h.full='' AND h.failed<>?2`
)

type todo struct {
	root     config.Root
	rel      string
	size, mt int64
	done     int64 // bytes read before
	part     []byte
}

// pending lists files of a stage that wait, up to limit of them (0: all), on
// connected drives; away counts those that are not.
func (s *Service) pending(stage string, st Status, limit int) (list []todo, away int64, err error) {
	q := `SELECT f.root, f.rel, f.size, f.mtime, COALESCE(h.done,0), h.part` + pendQuick + ` ORDER BY f.root, f.rel`
	if stage == "full" { // what wastes most first
		q = `SELECT f.root, f.rel, f.size, f.mtime, h.done, h.part` + pendFull + ` ORDER BY h.part IS NULL, f.size DESC, h.quick, f.root, f.rel`
	}
	rows, err := s.DB.Query(q, st.MinSize, st.run)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	roots := map[string]config.Root{}
	for _, r := range s.Roots.List() {
		roots[r.Name] = r
	}
	for rows.Next() {
		var t todo
		var name string
		if err := rows.Scan(&name, &t.rel, &t.size, &t.mt, &t.done, &t.part); err != nil {
			return nil, 0, err
		}
		r, ok := roots[name]
		if !ok || !s.online(r, t.rel) {
			away++
			continue
		}
		t.root = r
		list = append(list, t)
		if limit > 0 && len(list) >= limit {
			break
		}
	}
	return list, away, rows.Err()
}

func (s *Service) online(root config.Root, rel string) bool {
	return s.Online == nil || s.Online(root.Name, volumes.VolumeOf(root, rel))
}

// work does one turn. more: there is something left to do.
func (s *Service) work(ctx context.Context, st Status) (more bool, err error) {
	end := s.turn
	if end == 0 {
		end = turnTime
	}
	t := &turnEnd{ctx: ctx, at: time.Now().Add(end)}
	if !st.Now {
		t.idle = s.Idle
	}
	if st.Stage == "" || st.Stage == "quick" {
		if st.Stage == "" {
			if err := s.enter("quick", &st); err != nil {
				return false, err
			}
		}
		list, _, err := s.pending("quick", st, turnFiles)
		if err != nil {
			return false, err
		}
		for i, f := range list {
			if i > 0 && t.over() {
				return true, ctx.Err()
			}
			if err := s.quick(f, st.run); err != nil {
				return false, err
			}
		}
		if len(list) == turnFiles {
			return true, nil
		}
		if err := s.enter("full", &st); err != nil {
			return false, err
		}
	}
	list, _, err := s.pending("full", st, turnFiles)
	if err != nil {
		return false, err
	}
	for i, f := range list {
		if i > 0 && t.over() {
			return true, ctx.Err()
		}
		whole, err := s.full(f, st.run, t)
		if err != nil || !whole {
			return true, err
		}
	}
	return len(list) == turnFiles, nil
}

// turnEnd says when a turn has to give way.
type turnEnd struct {
	ctx  context.Context
	at   time.Time
	idle *idle.Gate
}

func (t *turnEnd) over() bool { return t.ctx.Err() != nil || time.Now().After(t.at) || t.idle.Busy() }

// enter begins a stage and counts what is in it.
func (s *Service) enter(stage string, st *Status) error {
	list, away, err := s.pending(stage, *st, 0)
	if err != nil {
		return err
	}
	var bytes int64
	for _, f := range list {
		bytes += f.size - f.done
	}
	st.Stage = stage
	_, err = s.DB.Exec(`UPDATE dupe_run SET stage=?, files_done=0, files_all=?, bytes_done=0, bytes_all=?, skipped=skipped+? WHERE run=?`,
		stage, len(list), bytes, away, st.run)
	return err
}

// open opens the file as the index knows it, a plain one and no link.
func (s *Service) open(f todo) (*os.File, fs.FileInfo, error) {
	abs, err := s.Roots.Abs(f.root, f.rel)
	if err != nil {
		return nil, nil, err
	}
	li, err := os.Lstat(abs)
	if err != nil {
		return nil, nil, err
	}
	if !li.Mode().IsRegular() || li.Size() != f.size || li.ModTime().UnixMilli() != f.mt {
		return nil, nil, errChanged
	}
	h, err := os.Open(abs)
	if err != nil {
		return nil, nil, err
	}
	fi, err := h.Stat()
	if err == nil && !os.SameFile(fi, li) {
		err = errChanged
	}
	if err != nil {
		h.Close()
		return nil, nil, err
	}
	return h, fi, nil
}

func sum(h hash.Hash) string { return hex.EncodeToString(h.Sum(nil)) }

// quickSum is the fingerprint of start, middle and end; of a small file, of
// all of it.
func quickSum(r io.ReaderAt, size int64) (string, error) {
	h := sha256.New()
	at := []int64{0, size/2 - piece/2, size - piece}
	n := int64(piece)
	if size <= 3*piece {
		at, n = []int64{0}, size
	}
	for _, off := range at {
		if got, err := io.Copy(h, io.NewSectionReader(r, off, n)); err != nil {
			return "", err
		} else if got != n {
			return "", errChanged
		}
	}
	return sum(h), nil
}

const store = `INSERT INTO file_hashes(root, rel, size, mtime, quick, full, disk_id, part, done, failed) VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9,?10)
	ON CONFLICT(root, rel) DO UPDATE SET size=excluded.size, mtime=excluded.mtime, quick=excluded.quick, full=excluded.full,
		disk_id=excluded.disk_id, part=excluded.part, done=excluded.done, failed=excluded.failed`

// skip leaves a file out of this run. Only a database error is returned.
func (s *Service) skip(f todo, run int64, why error) error {
	slog.Debug("dupes: file left out", "root", f.root.Name, "err", why)
	if _, err := s.DB.Exec(store, f.root.Name, f.rel, f.size, f.mt, "", "", "", nil, 0, run); err != nil {
		return err
	}
	_, err := s.DB.Exec(`UPDATE dupe_run SET files_done=files_done+1, skipped=skipped+1 WHERE run=?`, run)
	return err
}

func (s *Service) quick(f todo, run int64) error {
	h, fi, err := s.open(f)
	if err != nil {
		return s.skip(f, run, err)
	}
	defer h.Close()
	q, err := quickSum(h, f.size)
	if err != nil {
		return s.skip(f, run, err)
	}
	full := ""
	if f.size <= 3*piece {
		full = q
	}
	if _, err := s.DB.Exec(store, f.root.Name, f.rel, f.size, f.mt, q, full, diskID(h, fi), nil, 0, 0); err != nil {
		return err
	}
	_, err = s.DB.Exec(`UPDATE dupe_run SET files_done=files_done+1 WHERE run=?`, run)
	return err
}

// full reads a whole file, or goes on where the last turn stopped. whole is
// false when the turn ended before the file did.
func (s *Service) full(f todo, run int64, t *turnEnd) (whole bool, err error) {
	h, _, err := s.open(f)
	if err != nil {
		return true, s.skip(f, run, err)
	}
	defer h.Close()
	d := sha256.New()
	at := f.done
	if at > 0 && d.(encoding.BinaryUnmarshaler).UnmarshalBinary(f.part) != nil {
		d, at = sha256.New(), 0
	}
	if _, err := h.Seek(at, io.SeekStart); err != nil {
		return true, s.skip(f, run, err)
	}
	from := at
	buf := make([]byte, chunk)
	for {
		// At least one piece each turn, so it always gets on.
		if at > from && t.over() {
			part, err := d.(encoding.BinaryMarshaler).MarshalBinary()
			if err != nil {
				return false, err
			}
			if _, err := s.DB.Exec(`UPDATE file_hashes SET part=?, done=? WHERE root=? AND rel=?`, part, at, f.root.Name, f.rel); err != nil {
				return false, err
			}
			_, err = s.DB.Exec(`UPDATE dupe_run SET bytes_done=bytes_done+? WHERE run=?`, at-from, run)
			return false, err
		}
		n, err := h.Read(buf)
		d.Write(buf[:n])
		at += int64(n)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return true, s.skip(f, run, err)
		}
	}
	fi, err := h.Stat()
	if err != nil || at != f.size || fi.Size() != f.size || fi.ModTime().UnixMilli() != f.mt {
		return true, s.skip(f, run, errChanged)
	}
	if _, err := s.DB.Exec(`UPDATE file_hashes SET full=?, part=NULL, done=0 WHERE root=? AND rel=? AND size=? AND mtime=?`,
		sum(d), f.root.Name, f.rel, f.size, f.mt); err != nil {
		return true, err
	}
	_, err = s.DB.Exec(`UPDATE dupe_run SET files_done=files_done+1, bytes_done=bytes_done+? WHERE run=?`, at-from, run)
	return true, err
}

// store of the index, for reading rows.
func (s *Service) index() index.Store { return index.Store{DB: s.DB} }
