package jumps

import (
	"errors"
	"io"
	"math"
)

// ErrNoIndex says the file holds no list of its jump points.
var ErrNoIndex = errors.New("no index")

var errFormat = errors.New("unexpected file format")

// The parts of a Matroska (MKV, WebM) file that lead to its jump points.
const (
	idEBML      = 0x1A45DFA3
	idSegment   = 0x18538067
	idSeekHead  = 0x114D9B74
	idSeek      = 0x4DBB
	idSeekID    = 0x53AB
	idSeekPos   = 0x53AC
	idInfo      = 0x1549A966
	idScale     = 0x2AD7B1
	idTracks    = 0x1654AE6B
	idTrack     = 0xAE
	idTrackNo   = 0xD7
	idTrackType = 0x83
	idCluster   = 0x1F43B675
	idCues      = 0x1C53BB6B
	idCuePoint  = 0xBB
	idCueTime   = 0xB3
	idCueTracks = 0xB7
	idCueTrack  = 0xF7
)

// maxPart bounds what is read into memory at once; an index of a day-long
// film is a few megabytes.
const maxPart = 64 << 20

type element struct {
	id        uint64
	off, size int64 // of the content; size -1: unknown (a live recording)
}

// readVint reads a variable-length number; keep leaves its length marker in,
// as ids are written.
func readVint(b []byte, keep bool) (v uint64, n int, ok bool) {
	if len(b) == 0 || b[0] == 0 {
		return 0, 0, false
	}
	n = 1
	for m := byte(0x80); b[0]&m == 0; m >>= 1 {
		n++
	}
	if len(b) < n {
		return 0, 0, false
	}
	v = uint64(b[0])
	if !keep {
		v &= 1<<(8-n) - 1
	}
	all := v == 1<<(8-n)-1
	for _, c := range b[1:n] {
		all = all && c == 0xFF
		v = v<<8 | uint64(c)
	}
	if !keep && all {
		return math.MaxUint64, n, true // unknown size
	}
	return v, n, true
}

func parseElement(b []byte, at int64) (element, bool) {
	id, n, ok := readVint(b, true)
	if !ok || n > 4 {
		return element{}, false
	}
	size, m, ok := readVint(b[n:], false)
	if !ok {
		return element{}, false
	}
	e := element{id: id, off: at + int64(n+m), size: -1}
	if size != math.MaxUint64 {
		if size > math.MaxInt64/2 {
			return element{}, false
		}
		e.size = int64(size)
	}
	return e, true
}

func elementAt(r io.ReaderAt, at int64) (element, error) {
	var b [12]byte
	n, err := r.ReadAt(b[:], at)
	if n == 0 {
		return element{}, err
	}
	e, ok := parseElement(b[:n], at)
	if !ok {
		return e, errFormat
	}
	return e, nil
}

func content(r io.ReaderAt, e element) ([]byte, error) {
	if e.size < 0 || e.size > maxPart {
		return nil, errFormat
	}
	b := make([]byte, e.size)
	if _, err := io.ReadFull(io.NewSectionReader(r, e.off, e.size), b); err != nil {
		return nil, err
	}
	return b, nil
}

// each calls f for every element in b; f returning false stops.
func each(b []byte, f func(id uint64, c []byte) bool) {
	for len(b) > 0 {
		e, ok := parseElement(b, 0)
		if !ok || e.size < 0 || e.off+e.size > int64(len(b)) {
			return
		}
		if !f(e.id, b[e.off:e.off+e.size]) {
			return
		}
		b = b[e.off+e.size:]
	}
}

func number(b []byte) uint64 {
	var v uint64
	for _, c := range b {
		v = v<<8 | uint64(c)
	}
	return v
}

// matroska returns the times (seconds, as written in the file) of the first
// video track's entries in the file's index.
func matroska(r io.ReaderAt, size int64) ([]float64, error) {
	head, err := elementAt(r, 0)
	if err != nil || head.id != idEBML || head.size < 0 {
		return nil, errFormat
	}
	seg, err := elementAt(r, head.off+head.size)
	if err != nil || seg.id != idSegment {
		return nil, errFormat
	}
	end := size
	if seg.size >= 0 {
		end = min(end, seg.off+seg.size)
	}
	parts := map[uint64]element{}
	seek := func(e element) {
		b, err := content(r, e)
		if err != nil {
			return
		}
		each(b, func(id uint64, c []byte) bool {
			var what, pos uint64
			if id == idSeek {
				each(c, func(id uint64, c []byte) bool {
					switch id {
					case idSeekID:
						what = number(c)
					case idSeekPos:
						pos = number(c)
					}
					return true
				})
			}
			if _, have := parts[what]; what != 0 && !have && pos < uint64(end) {
				if t, err := elementAt(r, seg.off+int64(pos)); err == nil && t.id == what {
					parts[what] = t
				}
			}
			return true
		})
	}
	// What comes before the first pictures; the list there says where the rest is.
	for at, i := seg.off, 0; at < end && i < 64; i++ {
		e, err := elementAt(r, at)
		if err != nil || e.id == idCluster || e.size < 0 {
			break
		}
		if e.id == idSeekHead {
			seek(e)
		} else {
			parts[e.id] = e
		}
		at = e.off + e.size
	}
	if more, ok := parts[idSeekHead]; ok {
		seek(more)
	}
	cues, ok := parts[idCues]
	if !ok {
		return nil, ErrNoIndex
	}
	scale := uint64(1_000_000)
	if e, ok := parts[idInfo]; ok {
		if b, err := content(r, e); err == nil {
			each(b, func(id uint64, c []byte) bool {
				if id == idScale && number(c) > 0 {
					scale = number(c)
				}
				return true
			})
		}
	}
	tracks, ok := parts[idTracks]
	if !ok {
		return nil, errFormat
	}
	b, err := content(r, tracks)
	if err != nil {
		return nil, err
	}
	var video uint64
	each(b, func(id uint64, c []byte) bool {
		var no, kind uint64
		if id == idTrack {
			each(c, func(id uint64, c []byte) bool {
				switch id {
				case idTrackNo:
					no = number(c)
				case idTrackType:
					kind = number(c)
				}
				return true
			})
		}
		if kind == 1 {
			video = no
		}
		return video == 0
	})
	if video == 0 {
		return nil, errFormat
	}
	if b, err = content(r, cues); err != nil {
		return nil, err
	}
	var out []float64
	each(b, func(id uint64, c []byte) bool {
		if id != idCuePoint {
			return true
		}
		var t uint64
		mine := false
		each(c, func(id uint64, c []byte) bool {
			switch id {
			case idCueTime:
				t = number(c)
			case idCueTracks:
				each(c, func(id uint64, c []byte) bool {
					mine = mine || id == idCueTrack && number(c) == video
					return true
				})
			}
			return true
		})
		if mine {
			out = append(out, float64(t)*float64(scale)/1e9)
		}
		return true
	})
	if len(out) == 0 {
		return nil, ErrNoIndex
	}
	return out, nil
}
