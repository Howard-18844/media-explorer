package volumes

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/davidho/media-explorer/internal/config"
)

// Deleted files go to a folder at the top of their own drive: TrashDir, or
// TrashAlt where the user has a TrashDir of their own. The app's own one holds
// the file TrashMark; without it the folder is the user's, and media like any
// other.
const (
	TrashDir  = "Delete"
	TrashAlt  = "Delete (Media Explorer)"
	TrashMark = ".media-explorer-delete"
)

// TrashName reports whether a folder of that name could be the app's. Any
// spelling of its case counts: on many drives they are the same folder.
func TrashName(name string) bool {
	return strings.EqualFold(name, TrashDir) || strings.EqualFold(name, TrashAlt)
}

// IsTrash reports whether dir is a Delete folder of the app.
func IsTrash(dir string) bool {
	if !TrashName(filepath.Base(dir)) {
		return false
	}
	fi, err := os.Lstat(filepath.Join(dir, TrashMark))
	return err == nil && fi.Mode().IsRegular()
}

// InTrash reports whether rel is a Delete folder of the app or something in
// one, be it the one of this root's drive, of another root inside this one, or
// one that this root itself is inside of. It is never indexed, so listings,
// search and libraries don't know it. The disk is asked only for paths with
// such a name in them.
func InTrash(root config.Root, rel string) bool {
	at := filepath.Join(root.Path, filepath.FromSlash(rel))
	if a, err := filepath.Abs(at); err == nil {
		at = a
	}
	for {
		if IsTrash(at) { // the name is looked at first
			return true
		}
		up := filepath.Dir(at)
		if up == at {
			return false
		}
		at = up
	}
}

// Ref is a place on a drive.
type Ref struct {
	Root config.Root
	Rel  string
}

// Locks holds one lock for each drive, so that a drive that hangs keeps
// nobody waiting who works on another.
type Locks struct {
	mu sync.Mutex
	m  map[string]chan struct{} // taken while it holds its one value
}

// Lock takes the locks of the drives that hold refs, and returns what lets go
// of them (at most once). roots are all roots: one inside another shares its
// lock.
func (l *Locks) Lock(roots []config.Root, refs ...Ref) (unlock func()) {
	var keys []string
	for _, r := range refs {
		keys = append(keys, driveKey(roots, r))
	}
	slices.Sort(keys) // everybody in the same order
	var list []chan struct{}
	for _, k := range slices.Compact(keys) {
		m := l.of(k)
		m <- struct{}{}
		list = append(list, m)
	}
	return release(list)
}

// LockBeside takes the lock of own's drive, and then those of others. It waits
// for own as long as it takes, and for each other drive no longer than wait:
// one that does not answer keeps nobody waiting who works elsewhere. Own is
// taken first, so no third drive is held while it is waited for, and the limit
// on the others is what keeps two callers from waiting on each other for ever.
// The two are let go of apart. ok is false when another drive stayed taken;
// then nothing is held.
func (l *Locks) LockBeside(roots []config.Root, wait time.Duration, own Ref, others ...Ref) (unlockOwn, unlockOthers func(), ok bool) {
	mine := driveKey(roots, own)
	var keys []string
	for _, r := range others {
		if k := driveKey(roots, r); k != mine {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	m := l.of(mine)
	m <- struct{}{}
	unlockOwn = release([]chan struct{}{m})
	t := time.NewTimer(wait) // for all of them together
	defer t.Stop()
	var rest []chan struct{}
	for _, k := range slices.Compact(keys) {
		m := l.of(k)
		select {
		case m <- struct{}{}:
			rest = append(rest, m)
		case <-t.C:
			release(rest)()
			unlockOwn()
			return nil, nil, false
		}
	}
	return unlockOwn, release(rest), true
}

func (l *Locks) of(key string) chan struct{} {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.m == nil {
		l.m = map[string]chan struct{}{}
	}
	if l.m[key] == nil {
		l.m[key] = make(chan struct{}, 1)
	}
	return l.m[key]
}

func release(list []chan struct{}) func() {
	return sync.OnceFunc(func() {
		for _, m := range list {
			<-m
		}
	})
}

// driveKey is the top of the drive that holds r, or of the outermost root
// around it.
func driveKey(roots []config.Root, r Ref) string {
	norm := func(p string) string {
		p = filepath.Clean(p)
		if runtime.GOOS == "windows" {
			p = strings.ToLower(p)
		}
		return p
	}
	key := norm(volPath(r.Root, VolumeOf(r.Root, r.Rel)))
	for again := true; again; {
		again = false
		for _, o := range roots {
			base := norm(o.Path)
			rest, ok := strings.CutPrefix(key, strings.TrimSuffix(base, string(filepath.Separator))+string(filepath.Separator))
			if !ok {
				continue
			}
			up := base
			if o.Removable {
				first, _, _ := strings.Cut(rest, string(filepath.Separator))
				up = filepath.Join(base, first)
			}
			if up != key {
				key, again = up, true
			}
		}
	}
	return key
}
