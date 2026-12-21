// Package fileops renames, moves and deletes files on the drives, and undoes
// it. Everything goes through one kind of step (step, below): it is written
// down first, done on the disk by one rename on the same drive that never
// replaces anything, and then carried into the database, all of it or nothing.
// A step cut off half way is finished or dropped by Recover.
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
	"sort"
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

	mu    sync.Mutex // one change at a time
	batch int64      // the last one given out

	// Test hooks; nil means the default.
	move   func(from, to string) error
	commit func(tx *sql.Tx) error
}

// op is one step: from became to.
type op struct {
	id, batch, undoes int64
	kind, root        string
	from, to          string
	isDir             bool
	size, mtime       int64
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

// folder is the place on disk of the folder rel, which must be a real one with
// no link on the way to it: a link may lead to another drive.
func (s *Service) folder(root config.Root, rel string) (string, error) {
	abs, err := s.Roots.Abs(root, rel)
	if err != nil {
		return "", err
	}
	at := root.Path
	for _, seg := range strings.Split(rel, "/") {
		if seg == "" {
			continue
		}
		at = filepath.Join(at, seg)
		fi, err := os.Lstat(at)
		if err != nil {
			return "", err
		}
		if fi.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 || !fi.IsDir() {
			return "", Refusal("It is reached through a link, so it is left alone here.")
		}
	}
	return abs, nil
}

// listed reports whether the folder has an entry spelled exactly name.
func listed(dir, name string) (bool, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false, err
	}
	for _, e := range entries {
		if e.Name() == name {
			return true, nil
		}
	}
	return false, nil
}

// free reports whether dir has room for name. old is what will take the name
// (nil: something new): on a drive that ignores case it may be the very thing
// found there, under its other spelling; that one is named again.
func free(dir, name string, old fs.FileInfo) (ok, respell bool, err error) {
	fi, err := os.Lstat(filepath.Join(dir, name))
	if errors.Is(err, fs.ErrNotExist) {
		return true, false, nil
	}
	if err != nil {
		return false, false, err
	}
	if old == nil || !os.SameFile(fi, old) {
		return false, false, nil
	}
	there, err := listed(dir, name) // a second name of the same file (a hard link) is taken
	return !there, !there, err
}

// freeName is name, or name with a number, whatever dir has room for. taken
// are names already promised to others.
func freeName(dir, name string, isDir bool, taken map[string]bool) (string, error) {
	try := name
	for n := 2; n < 10000; n++ {
		if !taken[strings.ToLower(try)] {
			ok, _, err := free(dir, try, nil)
			if errors.Is(err, fs.ErrNotExist) || ok {
				return try, nil
			}
			if err != nil {
				return "", err
			}
		}
		try = numbered(name, isDir, n)
	}
	return "", errTaken
}

// holdsKept reports whether abs is or holds another root or the app's data.
func (s *Service) holdsKept(abs string) bool {
	keep := append([]string{}, s.Keep...)
	for _, r := range s.Roots.List() {
		keep = append(keep, r.Path)
	}
	norm := func(p string) string {
		if e, err := filepath.EvalSymlinks(p); err == nil {
			p = e
		}
		if a, err := filepath.Abs(p); err == nil {
			p = a
		}
		if runtime.GOOS == "windows" {
			p = strings.ToLower(p)
		}
		return p
	}
	a := norm(abs)
	for _, k := range keep {
		if k = norm(k); k == a || strings.HasPrefix(k, a+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// relativeLink reports whether p is a link that would point elsewhere once
// moved to a folder at another depth.
func relativeLink(p string, fi fs.FileInfo) bool {
	if fi.Mode()&fs.ModeSymlink == 0 {
		return false
	}
	to, err := os.Readlink(p)
	return err != nil || !filepath.IsAbs(to)
}

// step makes one change: from becomes to, both below root and on one drive.
// The folder of to must exist. The caller holds s.mu.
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
	srcDir, err := s.folder(root, parentOf(o.from))
	if err != nil {
		return err
	}
	dstDir, err := s.folder(root, parentOf(o.to))
	if err != nil {
		return err
	}
	src, dst := filepath.Join(srcDir, path.Base(o.from)), filepath.Join(dstDir, path.Base(o.to))
	fi, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if srcDir != dstDir && !volumes.InTrash(root, o.from) && !volumes.InTrash(root, o.to) && relativeLink(src, fi) {
		return Refusal("It is a link that would stop working in another folder.")
	}
	o.isDir, o.size, o.mtime = fi.IsDir(), fi.Size(), fi.ModTime().UnixMilli()
	if o.isDir {
		o.size = 0
		if s.holdsKept(src) {
			return Refusal("It holds a folder this app itself works from.")
		}
	}

	if s.Scan != nil && s.Scan.Moving != nil {
		s.Scan.Moving.Lock()
		defer s.Scan.Moving.Unlock()
	}
	ok, respell, err := free(dstDir, path.Base(o.to), fi)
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
	if o.isDir && s.Watch != nil {
		s.Watch.Unwatch(src)
	}
	move := s.move
	if move == nil {
		move = moveFile
		if respell {
			move = os.Rename
		}
	}
	err = move(src, dst)
	for try := 0; err != nil && inUse(err) && try < 5; try++ {
		time.Sleep(200 * time.Millisecond) // a thumbnail being made, most likely
		err = move(src, dst)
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
		if berr := move(dst, src); berr != nil {
			slog.Error("fileops: could not put back after a failed change", "op", o.id, "err", berr)
			return err
		}
		s.watch(src, o.isDir)
		if errors.Join(syncDir(srcDir), syncDir(dstDir)) == nil {
			s.drop(o.id)
		}
		return err
	}
	if !volumes.InTrash(root, o.to) {
		s.watch(dst, o.isDir)
	}
	return nil
}

func (s *Service) watch(abs string, isDir bool) {
	if isDir && s.Watch != nil {
		s.Watch.WatchTree(abs)
	}
}

func (s *Service) drop(id int64) {
	if _, err := s.DB.Exec(`DELETE FROM file_ops WHERE id=?`, id); err != nil {
		slog.Error("fileops: could not drop a change that was not made", "op", id, "err", err)
	}
}

// record carries o into the database, all of it or nothing.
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
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.DB.Exec(`DELETE FROM file_ops WHERE state<>'started' AND at<?`, time.Now().Add(-keepOps).UnixMilli()); err != nil {
		slog.Warn("fileops: forgetting old changes", "err", err)
	}
	if err := s.recover(""); err != nil {
		slog.Error("fileops: recovering a change that was cut off", "err", err)
	}
}

// recover works on one root ("": all). An error means a change is still open.
func (s *Service) recover(rootName string) error {
	list, err := s.ops(`state='started' AND (?='' OR root=?) ORDER BY id`, rootName, rootName)
	if err != nil {
		return err
	}
	var first error
	for _, o := range list {
		root, ok := s.root(o.root)
		if !ok || !s.online(root, o.from) {
			continue
		}
		if err := s.recoverOne(root, o); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func (s *Service) recoverOne(root config.Root, o op) error {
	if s.Scan != nil && s.Scan.Moving != nil {
		s.Scan.Moving.Lock()
		defer s.Scan.Moving.Unlock()
	}
	return s.settle(root, o)
}

// settle asks the disk whether an open change was made, and finishes or drops
// it. An error means there is no telling yet, and it stays open.
func (s *Service) settle(root config.Root, o op) error {
	// look: the entry spelled exactly so (nil: none).
	look := func(rel string) (fs.FileInfo, error) {
		dir, err := s.folder(root, parentOf(rel))
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		there, err := listed(dir, path.Base(rel))
		if err != nil || !there {
			return nil, err
		}
		return os.Lstat(filepath.Join(dir, path.Base(rel)))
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
		_, err := s.DB.Exec(`DELETE FROM file_ops WHERE id=?`, o.id)
		return err
	}
	slog.Info("fileops: finishing a change that was cut off", "op", o.id, "kind", o.kind)
	return s.record(o)
}

// begin takes the lock for one press of a button and gives it a number.
func (s *Service) begin() (batch int64, end func()) {
	s.mu.Lock()
	s.batch = max(s.batch+1, time.Now().UnixMilli())
	return s.batch, s.mu.Unlock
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

	touched map[string]map[string]bool // root -> folders to look at again
	deep    []op                       // put back: looked at with everything below
	renamed []op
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

// finish has the changed folders looked at again and open pages told. The
// caller no longer holds s.mu.
func (s *Service) finish(ctx context.Context, r *Result) *Result {
	if s.Renamed != nil {
		for _, o := range r.renamed {
			s.tellRenamed(ctx, o)
		}
	}
	for name, rels := range r.touched {
		root, ok := s.root(name)
		if !ok {
			continue
		}
		list := make([]string, 0, len(rels))
		for rel := range rels {
			list = append(list, rel)
		}
		sort.Strings(list)
		for _, rel := range list {
			if s.Scan != nil {
				if err := s.Scan.ScanDir(ctx, root, rel, false); err != nil {
					slog.Warn("fileops: scan after a change", "root", name, "err", err)
				}
			}
			if s.Bus != nil {
				s.Bus.Publish(events.Event{Type: "dir", Data: client(name, rel)})
			}
		}
	}
	for _, o := range r.deep {
		if root, ok := s.root(o.root); ok && o.isDir && s.Scan != nil {
			if err := s.Scan.ScanDir(ctx, root, o.to, true); err != nil {
				slog.Warn("fileops: scan after a change", "root", o.root, "err", err)
			}
		}
	}
	return r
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
