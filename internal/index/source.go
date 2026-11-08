package index

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/volumes"
)

// Liveness reports whether a volume is online (volumes.Monitor implements
// it). name is "" for a normal root and the label for a removable root's
// child.
type Liveness interface {
	Online(root, name string) bool
}

// ErrSourceUnavailable marks a source file that cannot be read right now; a
// failure seen on it says nothing about the file and must be retried.
var ErrSourceUnavailable = errors.New("source unavailable")

// openSource opens a source file; a test hook.
var openSource = func(name string) (io.ReadCloser, error) { return os.Open(name) }

// SourceReadable returns nil when a failure on the file at abs can be
// trusted as a verdict on the file: its volume is online (when live is
// non-nil) and the file opens and reads. Right after a drive is pulled, stat
// can still succeed from the kernel's cache while reads fail with EIO; such a
// failure must not be persisted as broken or marked as a thumbnail failure.
func SourceReadable(live Liveness, root config.Root, rel, abs string) error {
	if live != nil && !live.Online(root.Name, volumes.VolumeOf(root, rel)) {
		return fmt.Errorf("%w: volume offline", ErrSourceUnavailable)
	}
	f, err := openSource(abs)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrSourceUnavailable, err)
	}
	defer f.Close()
	var buf [512]byte
	if _, err := f.Read(buf[:]); err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("%w: %w", ErrSourceUnavailable, err)
	}
	return nil
}
