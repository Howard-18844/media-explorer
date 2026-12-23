package index

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/davidho/media-explorer/internal/config"
)

// A folder on a resting drive is not read, and keeps what is known of it.
func TestScanLeavesRestingDriveAlone(t *testing.T) {
	e := setup(t)
	e.write(t, "usb/a.mp3", "a")
	e.scan(t)
	if err := os.Remove(filepath.Join(e.dir, "usb", "a.mp3")); err != nil {
		t.Fatal(err)
	}
	e.sc.resting = func(_ config.Root, rel string) bool { return strings.HasPrefix(rel, "usb") }
	e.scan(t)
	if e.count(t, `SELECT count(*) FROM files WHERE rel='usb/a.mp3'`) != 1 {
		t.Fatal("the row of a file on a resting drive must stay")
	}
	e.sc.resting = nil
	e.scan(t)
	if e.count(t, `SELECT count(*) FROM files WHERE rel='usb/a.mp3'`) != 0 {
		t.Fatal("awake again: the file is gone")
	}
}

// The mark of our own reading is not held while a scan waits between folders.
func TestScanReadMarkEndsBeforePause(t *testing.T) {
	e := setup(t)
	e.write(t, "a/b/c.mp3", "c")
	held, pauses := 0, 0
	e.sc.reading = func(config.Root, string) func() {
		held++
		return func() { held-- }
	}
	e.sc.pause = func(context.Context) error {
		pauses++
		if held != 0 {
			t.Errorf("%d reads still marked while waiting", held)
		}
		return nil
	}
	e.scan(t)
	if pauses == 0 || held != 0 {
		t.Fatalf("pauses %d, held %d", pauses, held)
	}
}
