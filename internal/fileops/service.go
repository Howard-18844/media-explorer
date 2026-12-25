// Package fileops renames, moves and deletes files on the drives, and undoes
// it. Everything goes through one kind of step (step, below): it is written
// down first, done on the disk by one rename on the same drive that never
// replaces anything, and then carried into the database, all of it or nothing.
// A step cut off half way is finished or dropped by Recover. Each drive has a
// lock of its own, taken for one thing at a time, so long work lets others in
// between.
package fileops

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/events"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/pathsafe"
	"github.com/davidho/media-explorer/internal/volumes"
)

// Refusal is a reason not to do something, in words for the user.
type Refusal string

func (r Refusal) Error() string { return string(r) }

const errTaken = Refusal("Something there already has that name.")

const (
	unanswered = Refusal("The drive stopped answering. What was cut off is put right when it is back.")

	notThere  = Refusal("It is no longer there.")
	isOffline = Refusal("Its drive is not connected.")
)

// Kinds of change. A change taken back is of kind undo.
const (
	kindRename  = "rename"
	kindMove    = "move"
	kindDelete  = "delete"
	kindRestore = "restore"
	kindUndo    = "undo"
)

// keepOps is how long changes can be undone.
const keepOps = 180 * 24 * time.Hour

// Service changes files. Fill in the exported fields before use.
type Service struct {
	DB    *sql.DB
	Roots pathsafe.Roots
	Scan  *index.Scanner // its Moving lock is taken for each change
	Bus   *events.Bus    // nil: nobody is told
	// Watch, when set, is told to look away while a folder moves.
	Watch interface {
		Unwatch(path string)
		WatchTree(path string)
	}
	// Online reports whether a drive is connected; nil: all are.
	Online func(root, vol string) bool
	// Renamed, when set, is told about each indexed file under its new path.
	Renamed func(f index.FileRow, oldRel string)
	// Keep are folders of the app itself, never moved or deleted.
	Keep []string

	locks volumes.Locks // one change at a time on each drive
	wait  time.Duration // for another drive; 0: otherWait

	mu      sync.Mutex // guards what follows
	batch   int64      // the last number given out
	tasks   map[int64]*Task
	watches []string // folders to watch again
	walking bool     // somebody sees to them
	stopped bool
	// pending are the roots not yet put right since the start (nil: the start
	// did not leave that to the background); resolved are the kept folders and
	// roots with their links followed.
	pending  map[string]bool
	resolved map[string]string
	bg       sync.WaitGroup
	quit     context.Context // of what runs on after an answer
	cancel   context.CancelFunc

	up uploads // unfinished uploads (upload.go)

	// Test hooks; nil means the default.
	move   func(from, to string) error
	commit func(tx *sql.Tx) error
	purged func(rel string) error // before each entry is removed for good
}

// op is one step: from became to.
type op struct {
	id, batch, undoes int64
	kind, root        string
	from, to          string
	isDir             bool
	size, mtime       int64
	in, out           bool     // it goes to Delete, or comes from there
	what              identity // of what goes to Delete
}

func (s *Service) root(name string) (config.Root, bool) {
	for _, r := range s.Roots.List() {
		if r.Name == name {
			return r, true
		}
	}
	return config.Root{}, false
}

func (s *Service) online(root config.Root, rel string) bool {
	return s.Online == nil || s.Online(root.Name, volumes.VolumeOf(root, rel))
}

// top is the top folder of the drive that holds rel.
func top(root config.Root, rel string) string { return volumes.VolumeOf(root, rel) }

// isTop reports whether rel is a root or a drive itself.
func isTop(root config.Root, rel string) bool { return rel == "" || rel == top(root, rel) }

// holdsKept reports whether abs is or holds another root or the app's data.
// No other drive is asked for this: one that hangs must not hold up a change
// here, so their links are followed once, when each is put right at the start.
func (s *Service) holdsKept(abs string) bool {
	a := plainPath(abs)
	if e, err := filepath.EvalSymlinks(abs); err == nil {
		a = plainPath(e)
	}
	holds := func(k string) bool {
		for _, at := range []string{a, plainPath(abs)} {
			if k == at || strings.HasPrefix(k, at+string(filepath.Separator)) {
				return true
			}
		}
		return false
	}
	keep := append([]string{}, s.Keep...)
	for _, r := range s.Roots.List() {
		keep = append(keep, r.Path)
	}
	for _, k := range keep {
		if holds(plainPath(k)) {
			return true
		}
		s.mu.Lock()
		real, known := s.resolved[k]
		background := s.pending != nil
		s.mu.Unlock()
		if !known && !background {
			if e, err := filepath.EvalSymlinks(k); err == nil {
				real, known = plainPath(e), true
			}
		}
		if known && holds(real) {
			return true
		}
	}
	return false
}

// plainPath spells p for comparing, without asking the disk.
func plainPath(p string) string {
	if a, err := filepath.Abs(p); err == nil {
		p = a
	}
	if runtime.GOOS == "windows" {
		p = strings.ToLower(p)
	}
	return p
}

// resolve notes where p leads.
func (s *Service) resolve(p string) {
	e, err := filepath.EvalSymlinks(p)
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.resolved == nil {
		s.resolved = map[string]string{}
	}
	s.resolved[p] = plainPath(e)
}

// relativeLink reports whether name in d is a link that would point elsewhere once
// moved to a folder at another depth.
func relativeLink(d *dir, name string, fi fs.FileInfo) bool {
	if fi.Mode()&fs.ModeSymlink == 0 {
		return false
	}
	to, err := d.Readlink(name)
	return err != nil || !filepath.IsAbs(to)
}

const (
	notRecovered = Refusal("The app is still putting right what was cut off on this drive. Try again in a moment.")
	otherSilent  = Refusal("The other drive does not answer, so nothing was changed.")
	otherWait    = 10 * time.Second
)

// hold locks the drive of ref for a change, unless it is not yet put right:
// that is asked first, since putting it right may hold the lock for long.
func (s *Service) hold(ref volumes.Ref) (unlock func(), err error) {
	if !s.Recovered(ref.Root.Name) {
		return nil, notRecovered
	}
	return s.lock(ref), nil
}

// Recovered reports whether changes on root may be made.
func (s *Service) Recovered(root string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.pending[root]
}

// lock keeps others away from the drives that hold refs.
func (s *Service) lock(refs ...volumes.Ref) (unlock func()) {
	return s.locks.Lock(s.Roots.List(), refs...)
}

// still keeps scans off a drive while something moves on it.
func (s *Service) still(root config.Root, rel string) (unlock func()) {
	if s.Scan == nil || s.Scan.Moving == nil {
		return func() {}
	}
	return s.Scan.Moving.Lock(s.Roots.List(), volumes.Ref{Root: root, Rel: rel})
}

// step makes one change: from becomes to, both below root and on one drive.
// The folder of to must exist. The caller holds the drive's lock.
func (s *Service) step(root config.Root, o op) error {
	o.root = root.Name
	if isTop(root, o.from) || isTop(root, o.to) {
		return Refusal("A drive itself can't be renamed, moved or deleted.")
	}
	if top(root, o.from) != top(root, o.to) {
		return Refusal("It can only be moved within its own drive.")
	}
	if below(o.to, o.from) {
		return Refusal("A folder can't be moved into itself.")
	}
	if !s.online(root, o.from) {
		return isOffline
	}
	o.in, o.out = volumes.InTrash(root, o.to), volumes.InTrash(root, o.from)
	if (o.kind == kindDelete && !o.in) || (o.kind == kindRestore && !o.out) {
		return unanswered // the folder was just seen: the drive is failing
	}
	if o.out {
		var part bool
		if err := s.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM trash WHERE root=? AND purging=1 AND (rel=? OR substr(?,1,length(rel)+1)=rel||'/'))`,
			o.root, o.from, o.from).Scan(&part); err != nil {
			return err
		}
		if part {
			return Refusal("Part of it was removed for good, so it can't be put back as it was. What is left is in the Delete folder on its drive.")
		}
	}
	srcDir, err := s.open(root, parentOf(o.from))
	if err != nil {
		return err
	}
	defer srcDir.Close()
	dstDir, err := s.open(root, parentOf(o.to))
	if err != nil {
		return err
	}
	defer dstDir.Close()
	a, b := path.Base(o.from), path.Base(o.to)
	src, dst := filepath.Join(srcDir.abs, a), filepath.Join(dstDir.abs, b)
	fi, err := srcDir.Lstat(a)
	if err != nil {
		return err
	}
	if srcDir.abs != dstDir.abs && !o.in && !o.out && relativeLink(srcDir, a, fi) {
		return Refusal("It is a link that would stop working in another folder.")
	}
	if o.out { // put back, or a delete undone
		want, isDir, known, err := s.stored(o.root, o.from)
		if err != nil {
			return err
		}
		if known && !match(want, isDir, srcDir, a, fi) {
			return Refusal("It is not what this app put in Delete, so it is left where it is.")
		}
	}
	o.isDir, o.size, o.mtime = fi.IsDir(), fi.Size(), fi.ModTime().UnixMilli()
	if o.isDir {
		o.size = 0
		if s.holdsKept(src) {
			return Refusal("It holds a folder this app itself works from.")
		}
		if o.in {
			if held, err := holdsMount(src); err != nil {
				return err
			} else if held {
				return Refusal("Another drive is connected inside this folder, so it can't be deleted.")
			}
		}
	}

	if o.in && o.isDir {
		if err := s.dropUploads(root, o.from); err != nil {
			return err
		}
	}
	if o.in {
		o.what = identify(srcDir, a, fi)
	}

	moving := s.still(root, o.from)
	defer moving()
	ok, respell, err := free(dstDir, b, fi)
	if err != nil {
		return err
	}
	if !ok {
		return errTaken
	}
	if err := s.DB.QueryRow(`INSERT INTO file_ops(batch, kind, root, from_rel, to_rel, is_dir, size, mtime, undoes, state, at)
		VALUES(?,?,?,?,?,?,?,?,?,'started',?) RETURNING id`,
		o.batch, o.kind, o.root, o.from, o.to, o.isDir, o.size, o.mtime, o.undoes, time.Now().UnixMilli()).Scan(&o.id); err != nil {
		return err
	}
	if o.isDir {
		s.unwatch(src)
	}
	there := func() error { return moveIn(srcDir, a, dstDir, b) }
	back := func() error { return moveIn(dstDir, b, srcDir, a) }
	if s.move != nil {
		there, back = func() error { return s.move(src, dst) }, func() error { return s.move(dst, src) }
	} else if respell {
		there, back = func() error { return respellIn(dstDir, a, b) }, func() error { return respellIn(dstDir, b, a) }
	}
	err = there()
	for try := 0; err != nil && inUse(err) && try < 5; try++ {
		time.Sleep(200 * time.Millisecond) // a thumbnail being made, most likely
		if o.isDir {
			s.unwatch(src)
		}
		err = there()
	}
	if err != nil {
		s.watch(src, o.isDir)
		// A drive that is failing may have done it all the same: look.
		if serr := s.settle(root, o); serr != nil {
			return unanswered
		}
		var made bool
		if qerr := s.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM file_ops WHERE id=? AND state='done')`, o.id).Scan(&made); qerr == nil && made {
			return nil
		}
		return err
	}
	if err := errors.Join(syncDir(dstDir), syncDir(srcDir)); err != nil {
		slog.Error("fileops: the drive did not confirm a change", "op", o.id, "err", err)
		return unanswered // stays 'started': the drive says later which it was
	}
	if err := s.record(o); err != nil {
		// Nothing was stored, so the disk goes back too. If even that fails
		// the row stays 'started' for Recover.
		if berr := back(); berr != nil {
			slog.Error("fileops: could not put back after a failed change", "op", o.id, "err", berr)
			return err
		}
		s.watch(src, o.isDir)
		if errors.Join(syncDir(srcDir), syncDir(dstDir)) == nil {
			s.drop(o.id)
		}
		return err
	}
	if !o.in {
		s.watch(dst, o.isDir)
		if o.isDir {
			s.movedUploads(o.root, o.from, o.to)
		}
	}
	return nil
}

func (s *Service) drop(id int64) {
	if _, err := s.DB.Exec(`DELETE FROM file_ops WHERE id=?`, id); err != nil {
		slog.Error("fileops: could not drop a change that was not made", "op", id, "err", err)
	}
}

// record carries o into the database, all of it or nothing. The disk is not
// asked anything meanwhile.
func (s *Service) record(o op) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := s.apply(tx, o); err != nil {
		return err
	}
	if s.commit != nil {
		return s.commit(tx)
	}
	return tx.Commit()
}

const opCols = `id, batch, undoes, kind, root, from_rel, to_rel, is_dir, size, mtime`

func (s *Service) ops(where string, args ...any) ([]op, error) {
	rows, err := s.DB.Query(`SELECT `+opCols+` FROM file_ops WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []op
	for rows.Next() {
		var o op
		if err := rows.Scan(&o.id, &o.batch, &o.undoes, &o.kind, &o.root, &o.from, &o.to, &o.isDir, &o.size, &o.mtime); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// Recover puts right every change that was cut off, on the drives that are
// connected, and forgets old ones. Call it before the drives are scanned.
func (s *Service) Recover() {
	s.forgetOld()
	for _, r := range s.Roots.List() {
		s.recoverRoot(r)
	}
}

// RecoverInBackground is Recover without the wait: each root on its own, so a
// drive that hangs holds up only itself. Changes on a root are refused until
// it is through, which its channel tells. Don't scan it before that.
func (s *Service) RecoverInBackground() map[string]<-chan struct{} {
	s.forgetOld()
	for _, k := range s.Keep {
		s.resolve(k)
	}
	roots := s.Roots.List()
	s.mu.Lock()
	s.pending = map[string]bool{}
	for _, r := range roots {
		s.pending[r.Name] = true
	}
	s.mu.Unlock()
	out := map[string]<-chan struct{}{}
	for _, r := range roots {
		done := make(chan struct{})
		out[r.Name] = done
		go func() {
			defer close(done)
			s.recoverRoot(r)
			s.mu.Lock()
			defer s.mu.Unlock()
			delete(s.pending, r.Name)
		}()
	}
	return out
}

func (s *Service) forgetOld() {
	if _, err := s.DB.Exec(`DELETE FROM file_ops WHERE state<>'started' AND at<?`, time.Now().Add(-keepOps).UnixMilli()); err != nil {
		slog.Warn("fileops: forgetting old changes", "err", err)
	}
}

func (s *Service) recoverRoot(r config.Root) {
	s.resolve(r.Path)
	list, err := s.ops(`state='started' AND root=? ORDER BY id`, r.Name)
	if err != nil {
		slog.Error("fileops: recovering a change that was cut off", "err", err)
		return
	}
	seen := map[string]bool{}
	var rels []string
	for _, o := range list {
		rels = append(rels, o.from)
	}
	part, err := s.purging(r.Name)
	if err != nil {
		slog.Error("fileops: looking for removals that were cut off", "err", err)
	}
	for _, rel := range append(rels, part...) {
		if vol := top(r, rel); !seen[vol] {
			seen[vol] = true
			s.RecoverDrive(r, vol)
		}
	}
}

// RecoverDrive does it for one drive, such as one that is back.
func (s *Service) RecoverDrive(root config.Root, vol string) {
	s.resolve(root.Path) // it may have been away at the start
	defer s.lock(volumes.Ref{Root: root, Rel: vol})()
	if err := errors.Join(s.recover(root, vol), s.clearPurged(root, vol)); err != nil {
		slog.Error("fileops: recovering a change that was cut off", "err", err)
	}
}

// recover works on one drive, whose lock the caller holds. An error means a
// change on it is still open; what is open elsewhere does not matter.
func (s *Service) recover(root config.Root, vol string) error {
	if !s.online(root, vol) {
		return nil
	}
	list, err := s.ops(`state='started' AND root=? ORDER BY id`, root.Name)
	if err != nil {
		return err
	}
	var first error
	for _, o := range list {
		if top(root, o.from) != vol {
			continue
		}
		if err := s.recoverOne(root, o); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func (s *Service) recoverOne(root config.Root, o op) error {
	defer s.still(root, o.from)()
	return s.settle(root, o)
}

// settle asks the disk whether an open change was made, and finishes or drops
// it. An error means there is no telling yet, and it stays open.
func (s *Service) settle(root config.Root, o op) error {
	// look: the entry spelled exactly so (nil: none).
	look := func(rel string) (fs.FileInfo, error) {
		d, err := s.open(root, parentOf(rel))
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		defer d.Close()
		there, err := listed(d, path.Base(rel))
		if err != nil || !there {
			return nil, err
		}
		return d.Lstat(path.Base(rel))
	}
	from, err := look(o.from)
	if err != nil {
		return err
	}
	to, err := look(o.to)
	if err != nil {
		return err
	}
	if from == nil && to == nil {
		// A drive that is away leaves an empty folder behind.
		if entries, err := os.ReadDir(filepath.Join(root.Path, top(root, o.from))); err != nil || len(entries) == 0 {
			return isOffline
		}
	}
	same := func(fi fs.FileInfo) bool {
		return fi != nil && fi.IsDir() == o.isDir && fi.ModTime().UnixMilli() == o.mtime && (o.isDir || fi.Size() == o.size)
	}
	// The new place was empty before, so something there means it was done,
	// unless the old one still holds what was to be moved.
	if to == nil || (from != nil && (same(from) || !same(to))) {
		slog.Info("fileops: a change that was cut off had not been made", "op", o.id, "kind", o.kind)
		if from != nil && to != nil {
			if err := s.dropHalf(root, o, from, to); err != nil {
				return err
			}
		}
		_, err := s.DB.Exec(`DELETE FROM file_ops WHERE id=?`, o.id)
		return err
	}
	slog.Info("fileops: finishing a change that was cut off", "op", o.id, "kind", o.kind)
	o.in = o.kind == kindDelete || volumes.InTrash(root, o.to)
	o.out = o.kind == kindRestore || volumes.InTrash(root, o.from)
	o.what = identity{files: -1, bytes: -1} // unknown, unless it is read below
	if o.in && same(to) {
		d, err := s.open(root, parentOf(o.to))
		if err != nil {
			return err
		}
		o.what = identify(d, path.Base(o.to), to)
		d.Close()
	}
	return s.record(o)
}

// dropHalf removes what moveCarefully had made at the new place when it was
// cut off: a second name of the same file.
func (s *Service) dropHalf(root config.Root, o op, from, to fs.FileInfo) error {
	if o.isDir || to.IsDir() || !os.SameFile(from, to) || links(to) < 2 {
		return nil // an empty folder does no harm, anything else is somebody else's
	}
	d, err := s.open(root, parentOf(o.to))
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Remove(path.Base(o.to))
}

// number gives one press of a button its number.
func (s *Service) number() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.batch = max(s.batch+1, time.Now().UnixMilli())
	return s.batch
}

// Change is one thing that was renamed, moved, deleted or put back. To is ""
// when it went to Delete, From "" when it came from there.
type Change struct {
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
	Dir  bool   `json:"dir,omitempty"`
}

// Failure is one that was left as it is, and why.
type Failure struct {
	Path  string `json:"path"`
	Name  string `json:"name"`
	Error string `json:"error"`
}

// Result says what became of a request. Batch undoes all of it (0: nothing
// was done).
type Result struct {
	Batch  int64     `json:"batch,omitempty"`
	Done   []Change  `json:"done"`
	Failed []Failure `json:"failed"`
	Note   string    `json:"note,omitempty"`

	// Ask are works whose other copy holds less. They go only after the user
	// has seen both.
	Ask []Smaller `json:"ask,omitempty"`

	touched map[string]map[string]bool // root -> folders to look at again
	deep    []op                       // put back: looked at with everything below
	renamed []op
}

// Smaller compares a work that is to go with the best copy that stays.
type Smaller struct {
	Path      string `json:"path"`
	Name      string `json:"name"`
	Files     int    `json:"files"`
	Bytes     int64  `json:"bytes"`
	Keep      string `json:"keep"`
	KeepFiles int    `json:"keepFiles"`
	KeepBytes int64  `json:"keepBytes"`
}

func newResult() *Result {
	return &Result{Done: []Change{}, Failed: []Failure{}, touched: map[string]map[string]bool{}}
}

// client is the path as pages write it: the root's name first.
func client(root, rel string) string {
	if rel == "" {
		return root
	}
	return root + "/" + rel
}

func (r *Result) fail(p string, err error) {
	r.Failed = append(r.Failed, Failure{Path: p, Name: path.Base(p), Error: Explain(err)})
}

// did notes a step that worked.
func (r *Result) did(root config.Root, o op) {
	r.Batch = o.batch
	in, out := volumes.InTrash(root, o.to), volumes.InTrash(root, o.from)
	c := Change{Dir: o.isDir}
	if !out {
		c.From = client(root.Name, o.from)
		r.touch(root.Name, parentOf(o.from))
	}
	if !in {
		c.To = client(root.Name, o.to)
		r.touch(root.Name, parentOf(o.to))
	}
	r.Done = append(r.Done, c)
	switch {
	case out && !in:
		o.root = root.Name
		r.deep = append(r.deep, o)
	case !in && !out:
		o.root = root.Name
		r.renamed = append(r.renamed, o)
	}
}

func (r *Result) touch(root, rel string) {
	if r.touched[root] == nil {
		r.touched[root] = map[string]bool{}
	}
	r.touched[root][rel] = true
}

// tellRenamed calls Renamed for the files of a renamed file or folder, so
// their pictures need not be made again. Past a few thousand they are.
func (s *Service) tellRenamed(ctx context.Context, o op) {
	st := index.Store{DB: s.DB}
	list, err := st.Select(ctx, `f.root=? AND (f.rel=? OR (f.rel>=? AND f.rel<?)) AND f.is_dir=0 AND f.kind IN ('image','video','audio')`,
		"", treeArgs(o.root, o.to), 5000, nil)
	if err != nil {
		slog.Warn("fileops: listing renamed files", "err", err)
		return
	}
	for _, f := range list {
		s.Renamed(f, o.from+strings.TrimPrefix(f.Rel, o.to))
	}
}

// Explain puts an error into words for the user, without paths.
func Explain(err error) string {
	var r Refusal
	switch {
	case errors.As(err, &r):
		return string(r)
	case errors.Is(err, fs.ErrNotExist):
		return string(notThere)
	case readOnly(err):
		return "The drive is read-only for the server, so nothing was changed."
	case inUse(err):
		return "Another program is using it. Close what plays it and try again."
	case otherDrive(err):
		return "It can only be moved within its own drive."
	case tooLong(err):
		return "That name is too long for this drive."
	case errors.Is(err, pathsafe.ErrOutsideRoot), errors.Is(err, pathsafe.ErrUnknownRoot):
		return "That place is outside the folders this app looks after."
	case errors.Is(err, fs.ErrPermission):
		return "The server is not allowed to change this folder, or something in it is open in another program."
	}
	slog.Error("fileops: change failed", "err", err)
	return "The drive refused, so nothing was changed."
}
