package idle

import (
	"os"
	"strconv"
	"strings"
	"sync"
)

// Others measures how much of the computer other programs use. The app itself
// runs at a lower priority ("nice"), which Linux counts apart from the rest.
type Others struct {
	Read func() ([]byte, error) // nil: /proc/stat, also inside a container that of the whole computer

	mu        sync.Mutex
	used, all uint64
}

// Share is the part of all processor time (0 to 1) others used since it was
// last asked; 0 the first time, and where it can't be told.
func (o *Others) Share() float64 {
	read := o.Read
	if read == nil {
		read = func() ([]byte, error) { return os.ReadFile("/proc/stat") }
	}
	b, err := read()
	if err != nil {
		return 0
	}
	line, _, _ := strings.Cut(string(b), "\n")
	f := strings.Fields(line)
	if len(f) < 9 || f[0] != "cpu" {
		return 0
	}
	var used, all uint64
	for i, s := range f[1:9] { // user nice system idle iowait irq softirq steal
		n, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			return 0
		}
		if all += n; i == 0 {
			used = n
		}
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	u, a, first := used-o.used, all-o.all, o.all == 0
	back := used < o.used || all <= o.all
	o.used, o.all = used, all
	if first || back {
		return 0
	}
	return float64(u) / float64(a)
}
