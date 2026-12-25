package fileops

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash/crc32"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/volumes"
)

// An upload is written in pieces into a hidden file in the folder it is for,
// so that finishing it is a rename. What is known of the unfinished ones is
// kept in a small file in the app's data, with how much of it is safely on the
// drive: a piece counts once it is whole, its checksum fits and it is synced.
// Anything after that in the hidden file is cut off before going on. When the
// last piece came is the file's time of change.

const (
	// MaxPiece is the most one request may bring.
	MaxPiece = 16 << 20
	// uploadKeep is how long an upload waits for its next piece.
	uploadKeep = 24 * time.Hour
	// uploadLost is how long one is remembered whose file is not where it was:
	// its folder may have been renamed by another program, or another drive may
	// be under the name.
	uploadLost = 30 * 24 * time.Hour
	// strayKeep is how old a hidden file no upload names has to be to go.
	strayKeep    = 48 * time.Hour
	maxUpName    = 200 // characters
	uploadWrites = 3   // pieces written at once
)

const (
	ErrNoUpload   = Refusal("That upload is not known any more.")
	ErrDiskFull   = Refusal("The drive is full.")
	ErrNoSpace    = Refusal("There is not enough free space on that drive for this file.")
	ErrOffline    = isOffline
	ErrBusy       = notRecovered // try again in a moment
	errTooMany    = Refusal("Too many uploads are waiting. Finish or cancel some first.")
	errTooLong    = Refusal("That name is too long: at most 200 characters.")
	errNotAFolder = Refusal("Files can only be uploaded into a folder of a drive.")
	errPastEnd    = Refusal("More was sent than the file holds.")
	errNotAll     = Refusal("Not all of the file has arrived.")
	ErrTorn       = Refusal("The piece did not arrive whole.")
	errUploading  = Refusal("Something is being uploaded into it. Wait for it or cancel it first.")
)

// maxUploads is how many unfinished uploads there may be; a variable for tests.
var maxUploads = 1000

const (
	ErrTooBig  = Refusal("That drive can't hold a file this large. FAT32 drives stop at 4 GB.")
	ErrDamaged = Refusal("A piece arrived damaged.")
)

var partName = regexp.MustCompile(`^` + regexp.QuoteMeta(volumes.UploadPrefix) + `([0-9a-f]{32})$`)

// OffsetError says where the next piece has to start.
type OffsetError struct{ Offset int64 }

func (e *OffsetError) Error() string { return "offset" }

type upload struct {
	ID       string `json:"id"`
	User     int64  `json:"user"`
	Root     string `json:"root"`
	Dir      string `json:"dir"`
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	Modified int64  `json:"modified,omitempty"` // of the file, in ms
	Created  int64  `json:"created"`
	Offset   int64  `json:"offset,omitempty"` // checked and synced
	// Final is the name it is being given or has, noted before the rename, so
	// that finishing twice does no harm. Done is when it got it.
	Final string `json:"final,omitempty"`
	Done  int64  `json:"done,omitempty"`

	lock  sync.Mutex // held by whoever works on the hidden file
	abort func()     // ends the piece being written; guarded by uploads.mu
}

func (u *upload) part() string { return volumes.UploadPrefix + u.ID }

type uploads struct {
	// mu guards the fields and what is in m, and is never held while a drive is
	// asked for anything. saving keeps one write of the list at a time.
	mu      sync.Mutex
	saving  sync.Mutex
	loaded  bool   // the list was read, so what it does not name is nobody's
	file    string // "": in memory only
	m       map[string]*upload
	slots   chan struct{}
	sweeper sync.WaitGroup
}

// ready makes the maps; the caller holds mu.
func (l *uploads) ready() {
	if l.m == nil {
		l.m, l.slots = map[string]*upload{}, make(chan struct{}, uploadWrites)
	}
}

// save writes the list; the caller does not hold mu.
func (l *uploads) save() error {
	l.saving.Lock()
	defer l.saving.Unlock()
	l.mu.Lock()
	file := l.file
	list := make([]*upload, 0, len(l.m))
	for _, u := range l.m {
		list = append(list, u)
	}
	b, err := json.Marshal(list)
	l.mu.Unlock()
	if file == "" || err != nil {
		return err
	}
	tmp := file + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}

// KeepUploads remembers unfinished uploads in file, takes up those noted there
// and removes, now and every hour, the ones nobody sends to any more. Calls
// after the first do nothing.
func (s *Service) KeepUploads(file string) {
	l := &s.up
	l.saving.Lock()
	defer l.saving.Unlock()
	l.mu.Lock()
	known := l.file != ""
	l.mu.Unlock()
	if known {
		return
	}
	b, err := os.ReadFile(file)
	var list []*upload
	if err == nil {
		err = json.Unmarshal(b, &list)
	}
	ok := err == nil || errors.Is(err, fs.ErrNotExist)
	if !ok {
		slog.Error("fileops: reading the unfinished uploads", "err", err)
	}
	l.mu.Lock()
	l.ready()
	l.file, l.loaded = file, ok
	for _, u := range list {
		l.m[u.ID] = u
	}
	l.mu.Unlock()
	if s.Scan != nil {
		s.Scan.OnUpload(s.stray)
	}
	s.sweepEveryHour()
}

// stray removes a hidden file a scan came across that no upload names: its
// folder was renamed, or the list was lost. It takes no drive's lock, as the
// scan may hold others.
func (s *Service) stray(path string, fi fs.FileInfo) {
	m := partName.FindStringSubmatch(fi.Name())
	if m == nil || !fi.Mode().IsRegular() || time.Since(fi.ModTime()) <= strayKeep {
		return
	}
	s.up.mu.Lock()
	ours := s.up.loaded && s.up.m[m[1]] == nil
	s.up.mu.Unlock()
	if !ours {
		return
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		slog.Warn("fileops: removing a left over upload", "err", err)
	}
}

// sweepEveryHour runs until Stop. It is not counted with the background work,
// which is work that ends by itself.
func (s *Service) sweepEveryHour() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return
	}
	if s.quit == nil {
		s.quit, s.cancel = context.WithCancel(context.Background())
	}
	quit := s.quit
	s.up.sweeper.Add(1)
	go func() {
		defer s.up.sweeper.Done()
		for wait := time.Minute; ; wait = time.Hour {
			select {
			case <-quit.Done():
				return
			case <-time.After(wait):
				s.SweepUploads(time.Now())
			}
		}
	}()
}

// folder opens the folder of an upload, which must be on a connected drive
// that is put right.
func (s *Service) folder(root config.Root, rel string) (*dir, error) {
	if !s.Recovered(root.Name) {
		return nil, ErrBusy
	}
	if !s.online(root, rel) {
		return nil, ErrOffline
	}
	if (root.Removable && rel == "") || volumes.InTrash(root, rel) || (rel != "" && reserved(root, rel)) {
		return nil, errNotAFolder
	}
	return s.open(root, rel)
}

// partFile is what is in d under the name of u's hidden file; it must be a
// plain file.
func partFile(d *dir, u *upload) (fs.FileInfo, error) {
	fi, err := d.Lstat(u.part())
	if err == nil && !fi.Mode().IsRegular() {
		err = throughLink
	}
	return fi, err
}

func checkUploadName(name string) error {
	if utf8.RuneCountInString(name) > maxUpName {
		return errTooLong
	}
	return checkName(name, "", false)
}

// BeginUpload starts an upload of size bytes into the folder rel, or takes up
// the one this account began for the very same file. free is what the drive
// has room for (0: unknown).
func (s *Service) BeginUpload(user int64, root config.Root, rel, name string, size, modified int64, free uint64) (id string, offset int64, err error) {
	if err := checkUploadName(name); err != nil {
		return "", 0, err
	}
	if size < 0 {
		return "", 0, errNotAll
	}
	if reserved(root, joinRel(rel, name)) {
		return "", 0, Refusal("“Delete” is where deleted files go. Rename it first.")
	}
	unlock := s.lock(volumes.Ref{Root: root, Rel: rel})
	defer unlock()
	d, err := s.folder(root, rel)
	if err != nil {
		return "", 0, err
	}
	defer d.Close()

	l := &s.up
	var same *upload
	l.mu.Lock()
	l.ready()
	unfinished := 0
	for _, u := range l.m {
		if u.Done != 0 {
			continue
		}
		unfinished++
		if modified > 0 && u.User == user && u.Root == root.Name && u.Dir == rel && u.Name == name && u.Size == size && u.Modified == modified {
			same = u
		}
	}
	l.mu.Unlock()
	if same != nil {
		if fi, err := partFile(d, same); err == nil {
			return same.ID, s.arrived(same, fi), nil
		}
	}
	if free > 0 && uint64(size) > free {
		return "", 0, ErrNoSpace
	}
	if unfinished >= maxUploads {
		return "", 0, errTooMany
	}
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", 0, err
	}
	u := &upload{ID: hex.EncodeToString(b), User: user, Root: root.Name, Dir: rel, Name: name, Size: size, Modified: modified, Created: time.Now().UnixMilli()}
	// Noted first: a file nobody knows of would stay for ever.
	l.mu.Lock()
	l.m[u.ID] = u
	l.mu.Unlock()
	if err := l.save(); err != nil {
		s.forgetUpload(u)
		return "", 0, err
	}
	f, err := d.OpenFile(u.part(), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err == nil {
		err = f.Close()
	}
	if err != nil {
		s.forgetUpload(u)
		return "", 0, err
	}
	return u.ID, 0, nil
}

// arrived is how much of u can be counted on, given its hidden file.
func (s *Service) arrived(u *upload, fi fs.FileInfo) int64 {
	s.up.mu.Lock()
	defer s.up.mu.Unlock()
	if fi.Size() < u.Offset {
		return 0 // not the file that was synced
	}
	return u.Offset
}

func (s *Service) keepOffset(u *upload, offset int64) error {
	s.up.mu.Lock()
	u.Offset = offset
	s.up.mu.Unlock()
	return s.up.save()
}

// lockDrive locks the drive u is on. Where on it u is may change until then, so
// it is to be asked (place) only afterwards.
func (s *Service) lockDrive(root config.Root, u *upload) (unlock func()) {
	rel, _, _ := s.place(u)
	return s.lock(volumes.Ref{Root: root, Rel: rel})
}

// find is the upload id of user. Another account's is not known to it.
func (s *Service) findUpload(user int64, id string) (*upload, config.Root, error) {
	l := &s.up
	l.mu.Lock()
	defer l.mu.Unlock()
	u := l.m[id]
	if u == nil || u.User != user {
		return nil, config.Root{}, ErrNoUpload
	}
	root, ok := s.root(u.Root)
	if !ok {
		return nil, root, ErrNoUpload
	}
	return u, root, nil
}

func (s *Service) place(u *upload) (dir, final string, done int64) {
	s.up.mu.Lock()
	defer s.up.mu.Unlock()
	return u.Dir, u.Final, u.Done
}

// UploadOffset is how much of an upload has arrived.
func (s *Service) UploadOffset(user int64, id string) (int64, error) {
	u, root, err := s.findUpload(user, id)
	if err != nil {
		return 0, err
	}
	defer s.lockDrive(root, u)()
	rel, _, done := s.place(u)
	if done != 0 {
		return u.Size, nil
	}
	d, err := s.folder(root, rel)
	if err != nil {
		return 0, gone(err)
	}
	defer d.Close()
	fi, err := partFile(d, u)
	if err != nil {
		return 0, gone(err)
	}
	return s.arrived(u, fi), nil
}

// gone: what is not there any more can't be gone on with.
func gone(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return ErrNoUpload
	}
	return err
}

// take stops the piece being written, if any, and locks u. abort ends the
// caller's own work when the next one comes.
func (s *Service) take(u *upload, abort func()) (release func()) {
	l := &s.up
	l.mu.Lock()
	if u.abort != nil {
		u.abort()
	}
	l.mu.Unlock()
	u.lock.Lock()
	l.mu.Lock()
	u.abort = abort
	l.mu.Unlock()
	return func() {
		l.mu.Lock()
		u.abort = nil
		l.mu.Unlock()
		u.lock.Unlock()
	}
}

// watched notes whether reading failed, apart from writing.
type watched struct {
	r   io.Reader
	err error
}

func (w *watched) Read(p []byte) (int, error) {
	n, err := w.r.Read(p)
	if err != nil && err != io.EOF {
		w.err = err
	}
	return n, err
}

// openPart opens u's hidden file, cut back to what can be counted on, and
// answers how much that is. The caller holds u.lock.
func (s *Service) openPart(root config.Root, u *upload) (*os.File, int64, error) {
	defer s.lockDrive(root, u)()
	rel, _, _ := s.place(u)
	d, err := s.folder(root, rel)
	if err != nil {
		return nil, 0, gone(err)
	}
	defer d.Close()
	before, err := partFile(d, u)
	if err != nil {
		return nil, 0, gone(err)
	}
	f, err := d.OpenFile(u.part(), os.O_WRONLY, 0)
	if err != nil {
		return nil, 0, gone(err)
	}
	have := s.arrived(u, before)
	now, err := f.Stat()
	if err == nil && !os.SameFile(before, now) {
		err = throughLink
	}
	if err == nil && before.Size() != have {
		err = f.Truncate(have)
	}
	if err == nil {
		_, err = f.Seek(have, io.SeekStart)
	}
	if err != nil {
		f.Close()
		return nil, 0, err
	}
	return f, have, nil
}

// WriteUpload adds one piece, which starts at offset and has the CRC-32 sum,
// and answers how much has arrived. A piece counts whole or not at all. abort
// must make body fail: a later piece for the same upload calls it.
func (s *Service) WriteUpload(ctx context.Context, user int64, id string, offset int64, sum uint32, body io.Reader, abort func()) (int64, error) {
	u, root, err := s.findUpload(user, id)
	if err != nil {
		return 0, err
	}
	defer s.take(u, abort)()
	select {
	case s.up.slots <- struct{}{}:
		defer func() { <-s.up.slots }()
	case <-ctx.Done():
		return 0, ErrTorn
	}
	if _, _, err := s.findUpload(user, id); err != nil {
		return 0, err // called off meanwhile
	}
	if _, _, done := s.place(u); done != 0 {
		return 0, &OffsetError{u.Size}
	}
	f, have, err := s.openPart(root, u)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	if offset != have {
		return have, &OffsetError{have}
	}
	in, check := &watched{r: body}, crc32.NewIEEE()
	n, err := io.Copy(io.MultiWriter(f, check), io.LimitReader(in, u.Size-have))
	if err == nil && in.err == nil {
		if extra, _ := in.Read(make([]byte, 1)); extra > 0 {
			err = errPastEnd
		}
	}
	switch {
	case err != nil:
	case in.err != nil:
		err = ErrTorn
	case check.Sum32() != sum:
		err = ErrDamaged
	default:
		if err = f.Sync(); err == nil {
			err = s.keepOffset(u, have+n)
		}
	}
	if err == nil {
		return have + n, nil
	}
	if terr := f.Truncate(have); terr != nil {
		slog.Warn("fileops: taking back a piece", "err", terr) // cut off next time
	}
	s.up.mu.Lock()
	u.Offset = have
	s.up.mu.Unlock()
	switch {
	case in.err != nil:
		return have, ErrTorn
	case diskFull(err):
		return have, ErrDiskFull
	case tooBig(err):
		return have, ErrTooBig
	}
	return have, err
}

func diskFull(err error) bool {
	// Windows says 112 (disk full) or 39 (handle disk full).
	return errors.Is(err, syscall.ENOSPC) || runtime.GOOS == "windows" && (errors.Is(err, syscall.Errno(112)) || errors.Is(err, syscall.Errno(39)))
}

// tooBig: the drive's format has no room for one file of that size.
func tooBig(err error) bool {
	return errors.Is(err, syscall.EFBIG) || runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(223))
}

// Lasting reports whether trying again would fail the same way: the drive or
// folder can't be written, or the name is too long for it.
func Lasting(err error) bool {
	return readOnly(err) || tooLong(err) || errors.Is(err, fs.ErrPermission)
}

// Uploaded is where a finished upload is: the folder rel of root, and the
// path as pages write it.
type Uploaded struct {
	Root config.Root
	Dir  string
	Path string
}

// FinishUpload gives the file its name, or that name with a number when it is
// taken. Nothing is replaced.
func (s *Service) FinishUpload(user int64, id string) (Uploaded, error) {
	u, root, err := s.findUpload(user, id)
	if err != nil {
		return Uploaded{}, err
	}
	defer s.take(u, nil)()
	if _, _, err := s.findUpload(user, id); err != nil {
		return Uploaded{}, err
	}
	defer s.lockDrive(root, u)()
	rel, final, done := s.place(u)
	answer := func(name string) Uploaded { return Uploaded{root, rel, client(root.Name, joinRel(rel, name))} }
	if done != 0 {
		return answer(final), nil
	}
	d, err := s.folder(root, rel)
	if err != nil {
		return Uploaded{}, gone(err)
	}
	defer d.Close()
	fi, err := partFile(d, u)
	if err != nil {
		// Renamed just before the server stopped.
		if errors.Is(err, fs.ErrNotExist) && final != "" {
			if now, err := d.Lstat(final); err == nil && now.Mode().IsRegular() && now.Size() == u.Size {
				s.uploaded(u, final)
				return answer(final), nil
			}
		}
		return Uploaded{}, gone(err)
	}
	if have := s.arrived(u, fi); have != u.Size {
		return Uploaded{}, &OffsetError{have}
	}
	if fi.Size() != u.Size { // something was left behind by a piece that failed
		f, err := d.OpenFile(u.part(), os.O_WRONLY, 0)
		if err == nil {
			err = errors.Join(f.Truncate(u.Size), f.Close())
		}
		if err != nil {
			return Uploaded{}, err
		}
	}
	// Neither matters enough to fail: some drives keep no modes or times.
	_ = d.Chmod(u.part(), 0o644)
	still := s.still(root, rel)
	defer still()
	taken := map[string]bool{}
	for {
		name, err := freeName(d, u.Name, false, taken)
		if err != nil {
			return Uploaded{}, err
		}
		if reserved(root, joinRel(rel, name)) {
			return Uploaded{}, errTaken
		}
		s.up.mu.Lock()
		u.Final = name
		s.up.mu.Unlock()
		err = s.up.save()
		if err != nil {
			return Uploaded{}, err
		}
		rename := func() error { return moveIn(d, u.part(), d, name) }
		if s.move != nil {
			rename = func() error { return s.move(filepath.Join(d.abs, u.part()), filepath.Join(d.abs, name)) }
		}
		err = rename()
		for try := 0; err != nil && inUse(err) && try < 5; try++ {
			time.Sleep(200 * time.Millisecond) // a virus scanner, most likely
			err = rename()
		}
		if errors.Is(err, errTaken) {
			taken[lower(name)] = true
			continue
		}
		if err != nil {
			return Uploaded{}, err
		}
		// Only now: until it has its name, its time of change says when the
		// last piece came.
		if u.Modified > 0 {
			at := time.UnixMilli(u.Modified)
			_ = d.Chtimes(name, at, at)
		}
		if err := syncDir(d); err != nil {
			slog.Warn("fileops: the drive did not confirm an upload", "err", err)
		}
		s.uploaded(u, name)
		return answer(name), nil
	}
}

func (s *Service) uploaded(u *upload, name string) {
	s.up.mu.Lock()
	u.Final, u.Done = name, time.Now().UnixMilli()
	s.up.mu.Unlock()
	if err := s.up.save(); err != nil {
		slog.Warn("fileops: noting a finished upload", "err", err)
	}
}

// CancelUpload calls an upload off and removes what arrived of it.
func (s *Service) CancelUpload(user int64, id string) error {
	u, root, err := s.findUpload(user, id)
	if err != nil {
		return err
	}
	defer s.take(u, nil)()
	defer s.lockDrive(root, u)()
	rel, _, done := s.place(u)
	if done == 0 {
		d, err := s.folder(root, rel)
		switch {
		case err == nil:
			defer d.Close()
			if err := d.Remove(u.part()); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err // kept, so the hourly look finds it
			}
		case !errors.Is(err, fs.ErrNotExist):
			return err
		}
	}
	s.forgetUpload(u)
	return nil
}

func (s *Service) forgetUpload(u *upload) {
	s.up.mu.Lock()
	delete(s.up.m, u.ID)
	s.up.mu.Unlock()
	if err := s.up.save(); err != nil {
		slog.Warn("fileops: forgetting an upload", "err", err)
	}
}

func (s *Service) allUploads() []*upload {
	s.up.mu.Lock()
	defer s.up.mu.Unlock()
	out := make([]*upload, 0, len(s.up.m))
	for _, u := range s.up.m {
		out = append(out, u)
	}
	return out
}

// SweepUploads removes what has had no piece for a day. Nothing is judged on a
// drive that is not connected, and one whose file is not found is remembered
// for a month.
func (s *Service) SweepUploads(now time.Time) {
	older := func(ms int64, than time.Duration) bool { return now.Sub(time.UnixMilli(ms)) > than }
	for _, u := range s.allUploads() {
		if !u.lock.TryLock() {
			continue
		}
		func() {
			defer u.lock.Unlock()
			if _, _, done := s.place(u); done != 0 {
				if older(done, uploadKeep) {
					s.forgetUpload(u)
				}
				return
			}
			root, ok := s.root(u.Root)
			if !ok {
				return
			}
			defer s.lockDrive(root, u)()
			rel, _, _ := s.place(u)
			if !s.Recovered(root.Name) || !s.online(root, rel) {
				return
			}
			d, err := s.open(root, rel)
			if err == nil {
				defer d.Close()
				var fi fs.FileInfo
				if fi, err = partFile(d, u); err == nil {
					if now.Sub(fi.ModTime()) <= uploadKeep {
						return
					}
					if err := d.Remove(u.part()); err != nil {
						slog.Warn("fileops: removing an unfinished upload", "err", err)
						return
					}
					s.forgetUpload(u)
					return
				}
			}
			if errors.Is(err, fs.ErrNotExist) && older(u.Created, uploadLost) {
				s.forgetUpload(u)
			}
		}()
	}
}

// under are the unfinished uploads into the folder rel of root or below it.
func (s *Service) under(root, rel string) []*upload {
	var out []*upload
	for _, u := range s.allUploads() {
		if dir, _, done := s.place(u); done == 0 && u.Root == root && (dir == rel || strings.HasPrefix(dir, rel+"/")) {
			out = append(out, u)
		}
	}
	return out
}

// dropUploads calls off the uploads into a folder that is about to go to
// Delete, so that no half file goes there with it. The caller holds the
// drive's lock. The
// folder is not to go while a piece is being written into it.
func (s *Service) dropUploads(root config.Root, rel string) error {
	for _, u := range s.under(root.Name, rel) {
		if !u.lock.TryLock() {
			return errUploading
		}
		dir, _, _ := s.place(u)
		if d, err := s.open(root, dir); err == nil {
			err = d.Remove(u.part())
			d.Close()
			if err == nil || errors.Is(err, fs.ErrNotExist) {
				s.forgetUpload(u)
			}
		}
		u.lock.Unlock()
	}
	return nil
}

// movedUploads has uploads follow a folder that was renamed or moved.
func (s *Service) movedUploads(root, from, to string) {
	list := s.under(root, from)
	if len(list) == 0 {
		return
	}
	s.up.mu.Lock()
	for _, u := range list {
		u.Dir = to + strings.TrimPrefix(u.Dir, from)
	}
	s.up.mu.Unlock()
	if err := s.up.save(); err != nil {
		slog.Warn("fileops: following a moved folder", "err", err)
	}
}

// UploadsFile is where the list of unfinished uploads is kept.
func UploadsFile(dataDir string) string { return filepath.Join(dataDir, "uploads.json") }
