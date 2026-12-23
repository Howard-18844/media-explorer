package jumps

import (
	"encoding/binary"
	"io"
)

type box struct {
	kind string
	b    []byte
}

func boxesOf(b []byte) []box {
	var out []box
	for len(b) >= 8 {
		n, h := uint64(binary.BigEndian.Uint32(b)), uint64(8)
		if n == 1 && len(b) >= 16 {
			n, h = binary.BigEndian.Uint64(b[8:]), 16
		} else if n == 0 {
			n = uint64(len(b))
		}
		if n < h || n > uint64(len(b)) {
			break
		}
		out = append(out, box{string(b[4:8]), b[h:n]})
		b = b[n:]
	}
	return out
}

// inside follows a path of boxes and returns the content of the last.
func inside(b []byte, path ...string) []byte {
	for _, want := range path {
		var next []byte
		for _, x := range boxesOf(b) {
			if x.kind == want {
				next = x.b
				break
			}
		}
		if next == nil {
			return nil
		}
		b = next
	}
	return b
}

func u32(b []byte, at int) uint32 {
	if at < 0 || at+4 > len(b) {
		return 0
	}
	return binary.BigEndian.Uint32(b[at:])
}

// table is a counted list of entries of n bytes, after skip bytes.
func table(b []byte, n int) [][]byte {
	if len(b) < 8 {
		return nil
	}
	count := int(u32(b, 4))
	b = b[8:]
	count = min(count, len(b)/n)
	out := make([][]byte, count)
	for i := range out {
		out[i] = b[i*n : (i+1)*n]
	}
	return out
}

// mp4 returns the times (seconds) of the first video track's pictures that
// can be decoded by themselves.
func mp4(r io.ReaderAt, size int64) ([]float64, error) {
	var moov []byte
	for at := int64(0); at+8 <= size; {
		var h [16]byte
		if n, err := r.ReadAt(h[:], at); n < 8 {
			return nil, err
		}
		n, head := int64(binary.BigEndian.Uint32(h[:])), int64(8)
		if n == 1 {
			n, head = int64(binary.BigEndian.Uint64(h[8:])), 16
		} else if n == 0 {
			n = size - at
		}
		if n < head {
			return nil, errFormat
		}
		if string(h[4:8]) == "moov" {
			if n > 4*maxPart {
				return nil, errFormat
			}
			moov = make([]byte, n-head)
			if _, err := io.ReadFull(io.NewSectionReader(r, at+head, n-head), moov); err != nil {
				return nil, err
			}
			break
		}
		at += n
	}
	for _, t := range boxesOf(moov) {
		if t.kind != "trak" {
			continue
		}
		hdlr := inside(t.b, "mdia", "hdlr")
		if len(hdlr) < 12 || string(hdlr[8:12]) != "vide" {
			continue
		}
		return syncTimes(t.b)
	}
	return nil, errFormat
}

func syncTimes(trak []byte) ([]float64, error) {
	mdhd := inside(trak, "mdia", "mdhd")
	at := 12
	if len(mdhd) > 0 && mdhd[0] == 1 {
		at = 20
	}
	scale := float64(u32(mdhd, at))
	stbl := inside(trak, "mdia", "minf", "stbl")
	sync := table(inside(stbl, "stss"), 4)
	if scale == 0 || len(sync) == 0 {
		return nil, ErrNoIndex // every picture is one, or it comes in fragments
	}
	// The picture shown first may not be at 0: the edit list says what is.
	var shift int64
	if elst := inside(trak, "edts", "elst"); len(elst) > 0 && u32(elst, 4) == 1 {
		if elst[0] == 1 && len(elst) >= 24 {
			shift = int64(binary.BigEndian.Uint64(elst[16:]))
		} else if elst[0] == 0 {
			shift = int64(int32(u32(elst, 12)))
		}
	}
	stts := table(inside(stbl, "stts"), 8)
	ctts := table(inside(stbl, "ctts"), 8)
	var out []float64
	var first, dts int64 // of the run of samples of one length that is looked at
	ti := 0
	var cfirst int64
	ci := 0
	for _, s := range sync {
		n := int64(u32(s, 0)) - 1
		for ti < len(stts) && n >= first+int64(u32(stts[ti], 0)) {
			first += int64(u32(stts[ti], 0))
			dts += int64(u32(stts[ti], 0)) * int64(u32(stts[ti], 4))
			ti++
		}
		if ti == len(stts) {
			break
		}
		for ci < len(ctts) && n >= cfirst+int64(u32(ctts[ci], 0)) {
			cfirst += int64(u32(ctts[ci], 0))
			ci++
		}
		t := dts + (n-first)*int64(u32(stts[ti], 4)) - shift
		if ci < len(ctts) {
			t += int64(int32(u32(ctts[ci], 4)))
		}
		out = append(out, float64(t)/scale)
	}
	return out, nil
}
