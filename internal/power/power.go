// Package power lets drives sleep: a container cannot ask a disk for its
// state, but Linux counts the I/O of every device in /proc/diskstats, so a
// drive whose counters stand still is taken to be resting and background work
// leaves it alone. Where that cannot be told (not Linux, a network or FUSE
// file system, btrfs) the drive counts as awake.
package power

import (
	"bufio"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	every     = time.Minute        // how often the counters are read
	restAfter = 10 * time.Minute   // without movement for this long: resting
	ownSlack  = time.Minute        // movement this close to our own reads is ours
	forceAt   = 7 * 24 * time.Hour // a drive resting this long is scanned once all the same
)

type drive struct {
	count  uint64
	moved  time.Time // when someone else last used it
	own    int       // our own background reads running now
	ownEnd time.Time // when the last of them ended
	forced time.Time // when it was last scanned although resting
}

// Monitor knows which drives rest. A nil Monitor says none does.
type Monitor struct {
	stats, sys string // "/proc/diskstats" and "/sys"; tests replace them
	mounts     string // "/proc/self/mountinfo"
	device     func(path string) (major, minor uint32, ok bool)
	whole      func(dev string) string // the disk a "major:minor" belongs to
	now        func() time.Time

	mu      sync.Mutex
	off     bool
	drives  map[string]*drive // by "major:minor" of the whole disk
	sampled time.Time
}

// New makes a monitor of this machine's drives.
func New() *Monitor {
	m := &Monitor{stats: "/proc/diskstats", sys: "/sys", mounts: "/proc/self/mountinfo", device: device, now: time.Now,
		drives: map[string]*drive{}}
	m.whole = m.wholeDisk
	return m
}

// SetEnabled turns "let drives sleep" on or off.
func (m *Monitor) SetEnabled(on bool) {
	if m != nil {
		m.mu.Lock()
		m.off = !on
		m.mu.Unlock()
	}
}

// counts reads the reads and writes completed, by device.
func (m *Monitor) counts() map[string]uint64 {
	f, err := os.Open(m.stats)
	if err != nil {
		return nil
	}
	defer f.Close()
	out := map[string]uint64{}
	for sc := bufio.NewScanner(f); sc.Scan(); {
		p := strings.Fields(sc.Text())
		if len(p) < 8 {
			continue
		}
		reads, err1 := strconv.ParseUint(p[3], 10, 64)
		writes, err2 := strconv.ParseUint(p[7], 10, 64)
		if err1 == nil && err2 == nil {
			out[p[0]+":"+p[1]] = reads + writes
		}
	}
	return out
}

// drive is the record of a device; a new one counts as just used, so nothing
// is called resting before it has been watched long enough. Holds mu.
func (m *Monitor) drive(key string) *drive {
	d := m.drives[key]
	if d == nil {
		d = &drive{moved: m.now()}
		m.drives[key] = d
	}
	return d
}

// Sample reads the counters once and reports whether a resting drive woke.
func (m *Monitor) Sample() (woke bool) {
	counts := m.counts()
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	since := m.sampled.Add(-ownSlack)
	for key, n := range counts {
		_, seen := m.drives[key]
		d := m.drive(key)
		if seen && n != d.count && d.own == 0 && (d.ownEnd.IsZero() || d.ownEnd.Before(since)) {
			woke = woke || now.Sub(d.moved) >= restAfter
			d.moved = now
		}
		d.count = n
	}
	m.sampled = now
	return woke
}

// Run samples every minute until ctx ends, and calls woke when a drive has
// woken.
func (m *Monitor) Run(ctx context.Context, woke func()) {
	m.Sample()
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if m.Sample() {
				woke()
			}
		}
	}
}

// Disk is the "major:minor" of the whole disk that holds path, or "" when
// its I/O cannot be told.
func (m *Monitor) Disk(path string) string {
	if m == nil {
		return ""
	}
	major, minor, ok := m.device(path)
	if !ok || major == 0 { // 0: network, FUSE, btrfs and other unnamed devices
		return ""
	}
	key := strconv.FormatUint(uint64(major), 10) + ":" + strconv.FormatUint(uint64(minor), 10)
	return m.whole(key)
}

// wholeDisk looks up what a partition is part of in /sys: it counts with its
// disk, for reading another partition spins that up too.
func (m *Monitor) wholeDisk(key string) string {
	dir := filepath.Join(m.sys, "dev", "block", key)
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	if _, err := os.Stat(filepath.Join(dir, "partition")); err == nil {
		if b, err := os.ReadFile(filepath.Join(filepath.Dir(dir), "dev")); err == nil {
			return strings.TrimSpace(string(b))
		}
	}
	return key
}

// resting returns the record of a disk that rests, or nil. Holds mu.
func (m *Monitor) resting(key string) *drive {
	d := m.drives[key]
	if m.off || d == nil || m.now().Sub(d.moved) < restAfter {
		return nil
	}
	return d
}

// Asleep reports whether the disk (of Disk) rests.
func (m *Monitor) Asleep(disk string) bool {
	if m == nil || disk == "" {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.resting(disk) != nil
}

// Own marks a background read of the disk, so it does not count as someone
// using it; call the function returned when the read is over.
func (m *Monitor) Own(disk string) (done func()) {
	if m == nil || disk == "" {
		return func() {}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.drive(disk)
	d.own++
	return func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		d.own--
		d.ownEnd = m.now()
	}
}

// Due lists the resting disks not used or scanned for a week.
func (m *Monitor) Due() map[string]bool {
	out := map[string]bool{}
	if m == nil {
		return out
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for key := range m.drives {
		if d := m.resting(key); d != nil && m.now().Sub(d.moved) >= forceAt && m.now().Sub(d.forced) >= forceAt {
			out[key] = true
		}
	}
	return out
}

// Scanned notes that the disks of Due have been scanned.
func (m *Monitor) Scanned(disks map[string]bool) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for key := range disks {
		m.drive(key).forced = m.now()
	}
}
