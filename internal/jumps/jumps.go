// Package jumps knows where in a video one can jump to: the pictures that can
// be decoded by themselves (keyframes). Streams that copy the video can only
// start there. The list is read once per file version and kept.
package jumps

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/davidho/media-explorer/internal/index"
)

// Prober runs ffprobe with args and returns what it prints.
type Prober func(ctx context.Context, args ...string) ([]byte, error)

// Points are times in ms from the start of the file, in order.
type Points []int64

// slack covers times written to the nearest millisecond or two.
const slack = 2

// Before is the last point at or before ms; false when there is none.
func (p Points) Before(ms int64) (int64, bool) {
	i := sort.Search(len(p), func(i int) bool { return p[i] > ms+slack })
	if i == 0 {
		return 0, false
	}
	return p[i-1], true
}

// Store keeps the points of files.
type Store struct{ DB *sql.DB }

// Known is what has been read of a file.
type Known struct {
	Points  Points // nil: they can't be read
	Indexed bool   // the file has a list itself, so players can jump in it
}

// Get answers for the file version f; false when it was not read yet.
func (s Store) Get(f index.FileRow) (Known, bool, error) {
	var b []byte
	var k Known
	err := s.DB.QueryRow(`SELECT points, indexed FROM jump_points WHERE root=? AND rel=? AND size=? AND mtime=?`,
		f.Root, f.Rel, f.Size, f.MTime).Scan(&b, &k.Indexed)
	if errors.Is(err, sql.ErrNoRows) {
		return k, false, nil
	}
	if err != nil {
		return k, false, err
	}
	k.Points = unpack(b)
	return k, true, nil
}

func (s Store) Put(f index.FileRow, k Known) error {
	var b any
	if len(k.Points) > 0 {
		b = pack(k.Points)
	}
	_, err := s.DB.Exec(`INSERT INTO jump_points(root,rel,size,mtime,points,indexed,at) VALUES(?,?,?,?,?,?,?)
		ON CONFLICT(root,rel) DO UPDATE SET size=excluded.size, mtime=excluded.mtime, points=excluded.points, indexed=excluded.indexed, at=excluded.at`,
		f.Root, f.Rel, f.Size, f.MTime, b, k.Indexed, time.Now().UnixMilli())
	return err
}

func pack(p Points) []byte {
	b := make([]byte, 0, 2*len(p))
	last := int64(0)
	for _, v := range p {
		b = binary.AppendUvarint(b, uint64(max(0, v-last)))
		last = max(last, v)
	}
	return b
}

func unpack(b []byte) Points {
	var out Points
	last := int64(0)
	for len(b) > 0 {
		v, n := binary.Uvarint(b)
		if n <= 0 {
			return nil
		}
		b = b[n:]
		last += int64(v)
		out = append(out, last)
	}
	return out
}

// Fresh says whether the file at abs is still the version f describes.
func Fresh(f index.FileRow, abs string) bool {
	st, err := os.Stat(abs)
	return err == nil && st.Mode().IsRegular() && st.Size() == f.Size && st.ModTime().UnixMilli() == f.MTime
}

// ReadIndex reads the list the file has itself. It takes a few reads, however
// long the film. ErrNoIndex: it has none, only Scan can tell.
func ReadIndex(ctx context.Context, probe Prober, abs string) (Points, error) {
	f, err := os.Open(abs)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	var times []float64
	switch strings.ToLower(path.Ext(abs)) {
	case ".mkv", ".webm", ".mk3d":
		times, err = matroska(f, st.Size())
	case ".mp4", ".m4v", ".mov":
		times, err = mp4(f, st.Size())
	default:
		return nil, ErrNoIndex
	}
	if err != nil {
		return nil, err
	}
	start, err := startTime(ctx, probe, abs)
	if err != nil {
		return nil, err
	}
	return points(times, start), nil
}

// startTime is what the file calls its beginning. ffmpeg counts from there.
func startTime(ctx context.Context, probe Prober, abs string) (float64, error) {
	out, err := probe(ctx, "-v", "error", "-show_entries", "format=start_time", "-of", "csv=p=0", abs)
	if err != nil {
		return 0, err
	}
	v, _ := strconv.ParseFloat(strings.TrimSpace(string(out)), 64) // N/A: 0
	return v, nil
}

func points(times []float64, start float64) Points {
	out := make(Points, 0, len(times))
	for _, t := range times {
		out = append(out, max(0, int64(math.Round((t-start)*1000))))
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// Scan reads the whole file for its points.
func Scan(ctx context.Context, probe Prober, abs string) (Points, error) {
	out, err := probe(ctx, "-v", "error", "-select_streams", "v:0",
		"-show_entries", "packet=pts_time,dts_time,flags:format=start_time", "-of", "csv", abs)
	if err != nil {
		return nil, err
	}
	var times []float64
	start := 0.0
	for line := range strings.Lines(string(out)) {
		p := strings.Split(strings.TrimSpace(line), ",")
		switch {
		case p[0] == "format" && len(p) > 1:
			start, _ = strconv.ParseFloat(p[1], 64)
		case p[0] == "packet" && len(p) > 3 && strings.HasPrefix(p[3], "K"):
			t, err := strconv.ParseFloat(p[1], 64)
			if err != nil {
				if t, err = strconv.ParseFloat(p[2], 64); err != nil {
					continue
				}
			}
			times = append(times, t)
		}
	}
	return points(times, start), nil
}
