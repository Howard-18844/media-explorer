// Package silence finds the long silences of a sound file, so a player can
// pass over them. A file is read whole once, one at a time and at low
// priority; what was found is kept as a small file in the cache.
package silence

import (
	"context"
	"encoding/json"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/davidho/media-explorer/internal/execx"
)

// Span is a silence: where it starts and ends, in milliseconds.
type Span = [2]int64

const (
	minSeconds = 2 // the shortest a player may ask to skip
	timeout    = time.Hour
	queueMax   = 8 // older wishes are dropped: the file that plays now matters
)

// Threshold is the level in dB under which sound counts as silence, for a
// work of loudness lufs (nil: not measured). Voice works are quiet on purpose,
// so it lies far down: whispers, breath and room tone stay.
func Threshold(lufs *float64) float64 {
	if lufs == nil {
		return -65
	}
	return math.Round(max(-80, min(-60, *lufs-40)))
}

// Parse reads what silencedetect and ametadata print. A silence that lasts to
// the end of the file has no end line; durationMs (0: unknown) closes it.
func Parse(out string, durationMs int64) []Span {
	spans := []Span{}
	start := int64(-1)
	add := func(end int64) {
		if start >= 0 && end-start >= minSeconds*1000 {
			spans = append(spans, Span{start, end})
		}
		start = -1
	}
	for _, line := range strings.Split(out, "\n") {
		key, val, _ := strings.Cut(strings.TrimSpace(line), "=")
		if key != "lavfi.silence_start" && key != "lavfi.silence_end" {
			continue
		}
		v, err := strconv.ParseFloat(val, 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			continue
		}
		ms := max(0, int64(math.Round(v*1000)))
		if key == "lavfi.silence_start" {
			start = ms
		} else {
			add(ms)
		}
	}
	add(durationMs)
	return spans
}

// Job asks for the silences of one file.
type Job struct {
	Cache      string  // where the answer is kept; names the file and its version
	Source     string  // the file to read; "": only look for a kept answer
	Noise      float64 // dB, see Threshold
	DurationMs int64
	// Reading is called before the file is read; it answers false when it
	// should not be now (its drive rests), else what to call afterwards.
	Reading func() (done func(), ok bool)
}

// Finder reads one file at a time.
type Finder struct {
	R execx.Runner

	mu     sync.Mutex
	queue  []Job
	now    string // the Cache of what is being read
	busy   bool
	failed map[string]time.Time
	stop   context.CancelFunc
	closed bool
}

// failedRest is how long a file that could not be read is left alone.
const failedRest = 10 * time.Minute

type kept struct {
	Spans []Span `json:"spans"`
}

// Get answers "ready" with the silences, "working" while they are looked for
// (or will be once the drive is awake), or "none" when the file cannot be read.
func (f *Finder) Get(j Job) (string, []Span) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if b, err := os.ReadFile(j.Cache); err == nil {
		var k kept
		if json.Unmarshal(b, &k) == nil && k.Spans != nil {
			return "ready", k.Spans
		}
	}
	if time.Now().Before(f.failed[j.Cache]) || f.closed {
		return "none", []Span{}
	}
	if j.Source == "" || f.now == j.Cache {
		return "working", []Span{}
	}
	for i, q := range f.queue {
		if q.Cache == j.Cache {
			f.queue = append(f.queue[:i], f.queue[i+1:]...)
			break
		}
	}
	f.queue = append(f.queue, j)
	if len(f.queue) > queueMax {
		f.queue = f.queue[1:]
	}
	if !f.busy {
		f.busy = true
		ctx, stop := context.WithCancel(context.Background())
		f.stop = stop
		go f.run(ctx)
	}
	return "working", []Span{}
}

// run works through the queue, the newest wish first, and ends when it is empty.
func (f *Finder) run(ctx context.Context) {
	for {
		f.mu.Lock()
		if len(f.queue) == 0 || f.closed {
			f.busy, f.now = false, ""
			f.stop()
			f.mu.Unlock()
			return
		}
		j := f.queue[len(f.queue)-1]
		f.queue = f.queue[:len(f.queue)-1]
		f.now = j.Cache
		f.mu.Unlock()
		err := f.find(ctx, j)
		f.mu.Lock()
		f.now = ""
		if err != nil && ctx.Err() == nil {
			if f.failed == nil {
				f.failed = map[string]time.Time{}
			}
			f.failed[j.Cache] = time.Now().Add(failedRest) // a drive may have been away
			slog.Warn("could not look for silences", "err", err)
		}
		f.mu.Unlock()
	}
}

func (f *Finder) find(ctx context.Context, j Job) error {
	if j.Reading != nil {
		done, ok := j.Reading()
		if !ok {
			return nil // asked again when somebody plays it
		}
		defer done()
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	// The log goes to stderr, so the marks are printed to stdout.
	out, err := f.R.Run(ctx, "ffmpeg", "-nostdin", "-hide_banner", "-v", "error", "-threads", "1", "-i", j.Source,
		"-map", "0:a:0", "-vn", "-sn", "-dn",
		"-af", "silencedetect=noise="+strconv.FormatFloat(j.Noise, 'f', -1, 64)+"dB:duration="+strconv.Itoa(minSeconds)+",ametadata=mode=print:file=-",
		"-f", "null", "-")
	if err != nil {
		return err
	}
	b, err := json.Marshal(kept{Parse(string(out), j.DurationMs)})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(j.Cache), 0o700); err != nil {
		return err
	}
	tmp := j.Cache + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, j.Cache)
}

// Close stops what is being read.
func (f *Finder) Close() {
	if f == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed, f.queue = true, nil
	if f.stop != nil {
		f.stop()
	}
}
