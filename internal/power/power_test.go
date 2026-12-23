package power

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/davidho/media-explorer/internal/config"
)

type fake struct {
	*Monitor
	t    *testing.T
	at   time.Time
	dir  string
	devs map[string][2]uint32
}

func newFake(t *testing.T) *fake {
	f := &fake{Monitor: New(), t: t, at: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), dir: t.TempDir(), devs: map[string][2]uint32{}}
	f.stats, f.sys, f.mounts = filepath.Join(f.dir, "diskstats"), filepath.Join(f.dir, "sys"), filepath.Join(f.dir, "mountinfo")
	f.now = func() time.Time { return f.at }
	f.device = func(p string) (uint32, uint32, bool) {
		d, ok := f.devs[filepath.ToSlash(p)]
		return d[0], d[1], ok
	}
	return f
}

// io writes diskstats with n reads on sda and moves the clock on a minute.
func (f *fake) minute(n int) bool {
	f.at = f.at.Add(time.Minute)
	line := fmt.Sprintf("   8       0 sda %d 0 0 0 0 0 0 0 0 0 0\n", n)
	if err := os.WriteFile(f.stats, []byte(line), 0o600); err != nil {
		f.t.Fatal(err)
	}
	return f.Sample()
}

func (f *fake) minutes(n, reads int) {
	for range n {
		f.minute(reads)
	}
}

func TestRestingAndWaking(t *testing.T) {
	f := newFake(t)
	if f.Asleep("8:0") {
		t.Fatal("never seen: awake")
	}
	f.minutes(10, 5)
	if f.Asleep("8:0") {
		t.Fatal("not watched for long enough")
	}
	f.minutes(1, 5)
	if !f.Asleep("8:0") {
		t.Fatal("still for 10 minutes: resting")
	}
	if !f.minute(9) || f.Asleep("8:0") {
		t.Fatal("someone read it: awake")
	}
	f.SetEnabled(false)
	f.minutes(11, 9)
	if f.Asleep("8:0") {
		t.Fatal("turned off: nothing rests")
	}
}

func TestOwnReadsDoNotWake(t *testing.T) {
	f := newFake(t)
	f.minutes(12, 1)
	done := f.Own("8:0")
	f.minute(2)
	f.minute(3)
	done()
	f.minute(4) // what was still on its way
	if !f.Asleep("8:0") {
		t.Fatal("our own reads woke it")
	}
	f.minutes(2, 4)
	f.minute(5)
	if f.Asleep("8:0") {
		t.Fatal("a later read is someone else's")
	}
}

func TestForcedAfterAWeek(t *testing.T) {
	f := newFake(t)
	f.minutes(2, 1)
	f.at = f.at.Add(6 * 24 * time.Hour)
	if len(f.Due()) != 0 {
		t.Fatal("six days")
	}
	f.at = f.at.Add(24 * time.Hour)
	due := f.Due()
	if !due["8:0"] {
		t.Fatal("a week of rest")
	}
	f.Scanned(due)
	if len(f.Due()) != 0 {
		t.Fatal("once")
	}
}

func TestDiskOfAndFilter(t *testing.T) {
	f := newFake(t)
	root := filepath.ToSlash(filepath.Join(f.dir, "media"))
	// The root is on a disk that cannot be told; "usb" holds a partition of sda.
	f.devs[root] = [2]uint32{0, 40}
	f.devs[root+"/usb one"] = [2]uint32{8, 1}
	f.whole = func(dev string) string { return strings.Replace(dev, "8:1", "8:0", 1) }
	os.WriteFile(f.mounts, []byte("36 35 8:1 / "+root+`/usb\040one rw - ext4 /dev/sda1 rw`+"\n"), 0o600)
	r := config.Root{Name: "M", Path: filepath.FromSlash(root)}
	if got := f.DiskOf(r, "usb one/a/b.mp3"); got != "8:0" {
		t.Fatalf("disk %q", got)
	}
	if got := f.DiskOf(r, "other"); got != "" {
		t.Fatalf("unknown disk %q", got)
	}
	f.minutes(12, 1)
	cond, args := f.Filter([]config.Root{r})
	if cond != "((root=? AND (rel=? OR (rel>=? AND rel<?))))" || len(args) != 4 || args[1] != "usb one" {
		t.Fatalf("%q %v", cond, args)
	}
}

func TestPartitionCountsWithItsDisk(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sysfs names hold a colon")
	}
	m := New()
	m.sys = t.TempDir()
	block := filepath.Join(m.sys, "devices", "sda")
	if err := os.MkdirAll(filepath.Join(block, "sda1"), 0o700); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(block, "dev"), []byte("8:0\n"), 0o600)
	os.WriteFile(filepath.Join(block, "sda1", "partition"), []byte("1"), 0o600)
	os.MkdirAll(filepath.Join(m.sys, "dev", "block"), 0o700)
	if err := os.Symlink(filepath.Join(block, "sda1"), filepath.Join(m.sys, "dev", "block", "8:1")); err != nil {
		t.Fatal(err)
	}
	if got := m.wholeDisk("8:1"); got != "8:0" {
		t.Fatalf("got %q", got)
	}
}
