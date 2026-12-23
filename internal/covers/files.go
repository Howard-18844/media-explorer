package covers

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"runtime"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"

	"github.com/davidho/media-explorer/internal/media"
)

var (
	// ErrType: neither a picture nor a clip that can be a cover.
	ErrType = errors.New("not a picture or a video that can be a cover")
	// ErrTooLarge: over the limit for its kind.
	ErrTooLarge = errors.New("too large")
	// ErrReadOnly: the drive or the folder can't be written to.
	ErrReadOnly = errors.New("read-only")
	// ErrFull: no room on the drive.
	ErrFull = errors.New("the drive is full")
)

// What a cover may weigh.
const (
	MaxPicture = 32 << 20
	MaxClip    = 512 << 20
)

// sniffLen is how much of a file TypeOf needs.
const sniffLen = 64

// TypeOf tells from its first bytes what a file is ("" for anything that
// can't be a cover): the extensions that fit, the usual one first.
func TypeOf(head []byte) ([]string, media.Kind) {
	has := func(at int, s string) bool { return len(head) >= at+len(s) && string(head[at:at+len(s)]) == s }
	switch {
	case has(0, "\xff\xd8\xff"):
		return []string{"jpg", "jpeg"}, media.KindImage
	case has(0, "\x89PNG\r\n\x1a\n"):
		return []string{"png"}, media.KindImage
	case has(0, "GIF87a"), has(0, "GIF89a"):
		return []string{"gif"}, media.KindImage
	case has(0, "RIFF") && has(8, "WEBP"):
		return []string{"webp"}, media.KindImage
	case has(4, "ftyp"):
		switch brand := string(head[8:min(12, len(head))]); {
		case brand == "qt  ":
			return []string{"mov", "mp4"}, media.KindVideo
		case strings.HasPrefix(brand, "isom"), strings.HasPrefix(brand, "iso"), strings.HasPrefix(brand, "mp4"),
			strings.HasPrefix(brand, "avc"), strings.HasPrefix(brand, "M4V"), strings.HasPrefix(brand, "MSNV"), strings.HasPrefix(brand, "dash"):
			return []string{"mp4", "m4v", "mov"}, media.KindVideo
		}
	case has(0, "\x1a\x45\xdf\xa3") && bytes.Contains(head, []byte("webm")):
		return []string{"webm"}, media.KindVideo
	}
	return nil, ""
}

// SaveIn streams a picture or clip into dir under its own name, numbered when
// that is taken: a file that is there is never touched. It is written under a
// hidden name first, so nobody meets half a file. naming is told the final
// name before the file appears under it.
func SaveIn(dir, name string, r io.Reader, naming func(string) error) (final string, err error) {
	defer func() { err = plainError(err) }()
	head := make([]byte, sniffLen)
	n, err := io.ReadFull(r, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return "", err
	}
	head = head[:n]
	exts, kind := TypeOf(head)
	if len(exts) == 0 {
		return "", ErrType
	}
	most := int64(MaxPicture)
	if kind == media.KindVideo {
		most = MaxClip
	}
	// Names are used inside the opened folder only, wherever a link points.
	in, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer in.Close()
	var b [8]byte
	rand.Read(b[:])
	tmp := ".me-cover-" + hex.EncodeToString(b[:]) + ".part"
	f, err := in.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return "", err
	}
	defer in.Remove(tmp) // gone once renamed
	size, err := io.Copy(f, io.LimitReader(io.MultiReader(bytes.NewReader(head), r), most+1))
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	if size > most {
		return "", ErrTooLarge
	}
	base, ext := fileName(name, exts)
	for i := 1; i < 1000; i++ {
		final = base + "." + ext
		if i > 1 {
			final = fmt.Sprintf("%s (%d).%s", base, i, ext)
		}
		// Renaming would replace a file: the name is taken with an empty one
		// of our own first, which only one of two uploads can manage.
		hold, err := in.OpenFile(final, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		hold.Close()
		if naming != nil {
			err = naming(final)
		}
		if err == nil {
			err = in.Rename(tmp, final)
		}
		if err != nil {
			in.Remove(final)
			return "", err
		}
		return final, nil
	}
	return "", fs.ErrExist
}

// fileName makes a name every drive takes out of one that was sent, with an
// extension that fits what the file is.
func fileName(name string, exts []string) (base, ext string) {
	name = path.Base(strings.ReplaceAll(name, `\`, "/"))
	ext = strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))
	base = name[:len(name)-len(path.Ext(name))]
	fits := false
	for _, e := range exts {
		fits = fits || e == ext
	}
	if !fits {
		ext = exts[0]
	}
	base = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == utf8.RuneError || strings.ContainsRune(`<>:"/|?*`, r) {
			return '_'
		}
		return r
	}, base)
	for len(base) > 180 { // bytes: file systems allow 255
		_, n := utf8.DecodeLastRuneInString(base)
		base = base[:len(base)-n]
	}
	base = strings.TrimRight(strings.TrimLeft(base, ". "), ". ")
	if base == "" {
		base = "cover"
	}
	first, _, _ := strings.Cut(strings.ToUpper(base), ".")
	switch first = strings.TrimSpace(first); {
	case first == "CON", first == "PRN", first == "AUX", first == "NUL",
		len(first) == 4 && (strings.HasPrefix(first, "COM") || strings.HasPrefix(first, "LPT")):
		base = "_" + base
	}
	return base, ext
}

// plainError sorts what a drive answers into the errors above.
func plainError(err error) error {
	if err == nil {
		return nil
	}
	var no syscall.Errno
	win := errors.As(err, &no) && runtime.GOOS == "windows"
	switch {
	case errors.Is(err, fs.ErrPermission), errors.Is(err, syscall.EROFS), win && no == 19: // write-protected
		return fmt.Errorf("%w: %w", ErrReadOnly, err)
	case errors.Is(err, syscall.ENOSPC), win && (no == 112 || no == 39):
		return fmt.Errorf("%w: %w", ErrFull, err)
	}
	return err
}

// DriveError sorts what a drive answers for others who write files (ErrReadOnly, ErrFull).
func DriveError(err error) error { return plainError(err) }
