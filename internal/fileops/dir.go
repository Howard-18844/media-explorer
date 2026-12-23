package fileops

import (
	"errors"
	"io/fs"
	"os"
	"strings"

	"github.com/davidho/media-explorer/internal/config"
)

const throughLink = Refusal("It is reached through a link, so it is left alone here.")

// dir is an open folder. What is done through it happens in that very folder,
// even if somebody puts a link in its place meanwhile.
type dir struct {
	*os.Root
	abs string
}

// plain reports whether fi is a real folder: no link, no mount point of
// Windows.
func plain(fi fs.FileInfo) bool {
	return fi.IsDir() && fi.Mode()&(fs.ModeSymlink|fs.ModeIrregular) == 0
}

// enter opens the folder name in d, which must be a real one.
func enter(d *os.Root, name string) (*os.Root, error) {
	fi, err := d.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !plain(fi) {
		return nil, throughLink
	}
	in, err := d.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	// It may have been swapped for a link between the two.
	if now, err := in.Stat("."); err != nil || !os.SameFile(fi, now) {
		in.Close()
		return nil, throughLink
	}
	return in, nil
}

// open is the folder rel, which must be a real one with no link on the way to
// it: a link may lead to another drive. The caller closes it.
func (s *Service) open(root config.Root, rel string) (*dir, error) {
	abs, err := s.Roots.Abs(root, rel)
	if err != nil {
		return nil, err
	}
	at, err := os.OpenRoot(root.Path)
	if err != nil {
		return nil, err
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == "" {
			continue
		}
		in, err := enter(at, seg)
		at.Close()
		if err != nil {
			return nil, err
		}
		at = in
	}
	return &dir{at, abs}, nil
}

func entriesOf(d *os.Root) ([]fs.DirEntry, error) {
	f, err := d.Open(".")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.ReadDir(-1)
}

// listed reports whether the folder has an entry spelled exactly name.
func listed(d *dir, name string) (bool, error) {
	entries, err := entriesOf(d.Root)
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

// free reports whether d has room for name. old is what will take the name
// (nil: something new): on a drive that ignores case it may be the very thing
// found there, under its other spelling; that one is named again.
func free(d *dir, name string, old fs.FileInfo) (ok, respell bool, err error) {
	fi, err := d.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return true, false, nil
	}
	if err != nil {
		return false, false, err
	}
	if old == nil || !os.SameFile(fi, old) {
		return false, false, nil
	}
	there, err := listed(d, name) // a second name of the same file (a hard link) is taken
	return !there, !there, err
}

// freeName is name, or name with a number, whatever d has room for. taken are
// names already promised to others.
func freeName(d *dir, name string, isDir bool, taken map[string]bool) (string, error) {
	try := name
	for n := 2; n < 10000; n++ {
		if !taken[strings.ToLower(try)] {
			ok, _, err := free(d, try, nil)
			if err != nil {
				return "", err
			}
			if ok {
				return try, nil
			}
		}
		try = numbered(name, isDir, n)
	}
	return "", errTaken
}

const noSafeMove = Refusal("This drive has no way to move a file without a risk of replacing another one, so nothing was changed.")

// calls are the steps moveCarefully puts a move together from.
type calls struct {
	link             func() error // a second name, at the new place
	mkdir            func() error // an empty folder at the new place
	rename           func() error
	dropOld, dropNew func() error // only an empty folder, or a name
	seeOld, seeNew   func() (fs.FileInfo, error)
}

// moveCarefully moves on a file system that can't promise by itself to replace
// nothing (NTFS through FUSE, some network drives). A file gets its new name
// beside the old one, which fails when it is taken, and then loses the old
// one. A folder takes the place of an empty one just made for it; the system
// refuses to replace one with something in it. Settle knows both half ways.
func moveCarefully(isDir bool, c calls) error {
	if isDir {
		if err := c.mkdir(); err != nil {
			if errors.Is(err, fs.ErrExist) {
				return errTaken
			}
			return err
		}
		if err := c.rename(); err != nil {
			// The empty one goes, if it still is, but only while the old
			// folder is there: a drive may say no after renaming, and then
			// the new one is the only one.
			switch _, serr := c.seeOld(); {
			case serr == nil:
				_ = c.dropNew()
			case errors.Is(serr, fs.ErrNotExist):
				if fi, nerr := c.seeNew(); nerr == nil && fi.IsDir() {
					return nil // renamed
				}
			}
			if errors.Is(err, fs.ErrExist) {
				return errTaken
			}
			return err
		}
		return nil
	}
	if err := c.link(); err != nil {
		switch {
		case errors.Is(err, fs.ErrExist):
			return errTaken
		case errors.Is(err, fs.ErrNotExist), otherDrive(err), readOnly(err), tooLong(err):
			return err
		}
		return noSafeMove
	}
	err := c.dropOld()
	if err == nil {
		return nil
	}
	// The new name may only go while the old one is surely the same file. When
	// that can't be told both stay, and settle sorts it out later.
	old, oerr := c.seeOld()
	now, nerr := c.seeNew()
	switch {
	case errors.Is(oerr, fs.ErrNotExist) && nerr == nil:
		return nil // the old name is gone all the same: it was moved
	case oerr == nil && nerr == nil && os.SameFile(old, now):
		_ = c.dropNew()
	}
	return err
}
