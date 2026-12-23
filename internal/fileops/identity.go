package fileops

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"io/fs"
)

// identity tells a thing the app put in Delete from another one that has its
// name later.
type identity struct {
	dev, ino    uint64 // 0: the system has no number for it
	size, mtime int64
	// What a folder held: its files and their bytes. files -1: not known.
	files int
	bytes int64
}

// identify reads it of name in d. What can't be read stays unknown, and an
// unknown thing is not taken for the app's later.
func identify(d *dir, name string, fi fs.FileInfo) identity {
	i := identity{size: fi.Size(), mtime: fi.ModTime().UnixMilli(), files: -1, bytes: -1}
	i.dev, i.ino = fileID(d, name, fi)
	if plain(fi) {
		v := &survey{h: sha256.New(), dev: device(fi)}
		if _, err := v.look(d, name, ""); err == nil {
			i.size, i.files, i.bytes = 0, v.files, v.bytes
		}
	}
	return i
}

// match reports whether name in d is still the thing want was read of. Many
// drives (FUSE, exFAT) give out new numbers after a reconnect, so those alone
// never say no: a file is known by its size and time, a folder by its own
// number or else by what it holds.
func match(want identity, isDir bool, d *dir, name string, fi fs.FileInfo) bool {
	if fi.IsDir() != isDir {
		return false
	}
	if !isDir {
		return fi.Size() == want.size && fi.ModTime().UnixMilli() == want.mtime
	}
	if dev, ino := fileID(d, name, fi); ino != 0 && dev == want.dev && ino == want.ino {
		return true
	}
	if want.files < 0 {
		return false
	}
	now := identify(d, name, fi)
	return now.files == want.files && now.bytes == want.bytes
}

// stored is what was noted about rel in a Delete folder. ok is false when
// there is no note.
func (s *Service) stored(root, rel string) (i identity, isDir, ok bool, err error) {
	var dev, ino int64
	err = s.DB.QueryRow(`SELECT is_dir, dev, ino, size, mtime, seen_files, seen_bytes FROM trash WHERE root=? AND rel=?`, root, rel).
		Scan(&isDir, &dev, &ino, &i.size, &i.mtime, &i.files, &i.bytes)
	if errors.Is(err, sql.ErrNoRows) {
		return i, false, false, nil
	}
	i.dev, i.ino = uint64(dev), uint64(ino)
	return i, isDir, err == nil, err
}
