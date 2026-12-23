package subs

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/davidho/media-explorer/internal/covers"
)

// SaveBeside writes body into dir as base.ext, numbered when that is taken: a
// file that is there is never touched.
func SaveBeside(dir, base, ext string, body []byte) (name string, err error) {
	defer func() { err = covers.DriveError(err) }()
	// Names are used inside the opened folder only, wherever a link points.
	in, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer in.Close()
	for i := 1; i < 1000; i++ {
		name = base + "." + ext
		if i > 1 {
			name = fmt.Sprintf("%s (%d).%s", base, i, ext)
		}
		f, err := in.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = f.Write(body)
		if err == nil {
			err = f.Sync()
		}
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			in.Remove(name) // ours, and only half there
			return "", err
		}
		return name, nil
	}
	return "", fs.ErrExist
}
