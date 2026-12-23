package pieces

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/bits"
	"strconv"
	"strings"
)

// Reading the fragmented MP4 that ffmpeg writes: just enough to see where a
// piece can be cut and what a browser has to be told about it.

// Offset is added to all times by ffmpeg, so none is ever below zero (sound
// starts a little before the picture). Players take it off again.
const Offset = 10 // seconds

const maxBox = 256 << 20

var errStream = errors.New("unexpected output of ffmpeg")

// readBox reads one whole box, header included.
func readBox(r io.Reader) (kind string, b []byte, err error) {
	var h [16]byte
	if _, err := io.ReadFull(r, h[:8]); err != nil {
		return "", nil, err // io.EOF between two boxes is the end
	}
	n, head := uint64(binary.BigEndian.Uint32(h[:])), 8
	if n == 1 {
		if _, err := io.ReadFull(r, h[8:]); err != nil {
			return "", nil, io.ErrUnexpectedEOF
		}
		n, head = binary.BigEndian.Uint64(h[8:]), 16
	}
	if n < uint64(head) || n > maxBox {
		return "", nil, errStream
	}
	b = make([]byte, n)
	copy(b, h[:head])
	if _, err := io.ReadFull(r, b[head:]); err != nil {
		return "", nil, io.ErrUnexpectedEOF
	}
	return string(h[4:8]), b, nil
}

// each calls f for every box in b.
func each(b []byte, f func(kind string, c []byte)) {
	for len(b) >= 8 {
		n := binary.BigEndian.Uint32(b)
		if n < 8 || uint64(n) > uint64(len(b)) {
			return
		}
		f(string(b[4:8]), b[8:n])
		b = b[n:]
	}
}

func find(b []byte, path ...string) []byte {
	for _, want := range path {
		var next []byte
		each(b, func(k string, c []byte) {
			if k == want && next == nil {
				next = c
			}
		})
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

func u64(b []byte, at int) uint64 { return uint64(u32(b, at))<<32 | uint64(u32(b, at+4)) }

// header is what the start of a stream says about it.
type header struct {
	lead   uint32 // the track pieces are cut by: the picture, or the sound of a song
	scale  float64
	codecs []string
	video  bool
}

func parseHeader(moov []byte) (header, error) {
	var h header
	if len(moov) < 8 {
		return h, errStream
	}
	each(moov[8:], func(k string, trak []byte) {
		if k != "trak" {
			return
		}
		tkhd, mdhd, hdlr := find(trak, "tkhd"), find(trak, "mdia", "mdhd"), find(trak, "mdia", "hdlr")
		if len(tkhd) < 24 || len(mdhd) < 24 || len(hdlr) < 12 {
			return
		}
		id, scale := u32(tkhd, 12), u32(mdhd, 12)
		if tkhd[0] == 1 {
			id = u32(tkhd, 20)
		}
		if mdhd[0] == 1 {
			scale = u32(mdhd, 20)
		}
		if stsd := find(trak, "mdia", "minf", "stbl", "stsd"); len(stsd) > 8 {
			each(stsd[8:], func(kind string, e []byte) { h.codecs = append(h.codecs, codec(kind, e)) })
		}
		video := string(hdlr[8:12]) == "vide"
		if h.lead == 0 || video && !h.video {
			h.lead, h.scale, h.video = id, float64(scale), video
		}
	})
	if h.lead == 0 || h.scale == 0 {
		return h, errStream
	}
	return h, nil
}

// mime is how the browser is asked whether it can play this.
func (h header) mime() string {
	kind := "audio/mp4"
	if h.video {
		kind = "video/mp4"
	}
	return kind + `; codecs="` + strings.Join(h.codecs, ", ") + `"`
}

// codec writes a track's format the way RFC 6381 and its companions do. An
// unknown one is named as it is; the browser then says no.
func codec(kind string, e []byte) string {
	var conf []byte
	sub := func(skip int, name string) []byte {
		if len(e) < skip {
			return nil
		}
		return find(e[skip:], name)
	}
	const video, audio = 78, 28 // fixed fields before the boxes inside
	switch kind {
	case "avc1", "avc3":
		if conf = sub(video, "avcC"); len(conf) >= 4 {
			return fmt.Sprintf("%s.%02X%02X%02X", kind, conf[1], conf[2], conf[3])
		}
	case "hvc1", "hev1":
		if conf = sub(video, "hvcC"); len(conf) >= 13 {
			space := []string{"", "A", "B", "C"}[conf[1]>>6]
			tier := "L"
			if conf[1]&0x20 != 0 {
				tier = "H"
			}
			s := fmt.Sprintf("%s.%s%d.%X.%s%d", kind, space, conf[1]&0x1F, bits.Reverse32(u32(conf, 2)), tier, conf[12])
			last := 11
			for last > 5 && conf[last] == 0 {
				last--
			}
			for i := 6; i <= last; i++ {
				s += fmt.Sprintf(".%X", conf[i])
			}
			return s
		}
	case "av01":
		if conf = sub(video, "av1C"); len(conf) >= 3 {
			tier, depth := "M", 8
			if conf[2]&0x80 != 0 {
				tier = "H"
			}
			if conf[2]&0x40 != 0 {
				depth = 10
				if conf[2]&0x20 != 0 {
					depth = 12
				}
			}
			return fmt.Sprintf("av01.%d.%02d%s.%02d", conf[1]>>5, conf[1]&0x1F, tier, depth)
		}
	case "vp09":
		if conf = sub(video, "vpcC"); len(conf) >= 7 {
			return fmt.Sprintf("vp09.%02d.%02d.%02d", conf[4], conf[5], conf[6]>>4)
		}
	case "mp4a":
		return mp4a(sub(audio, "esds"))
	case "Opus":
		return "opus"
	case "fLaC":
		return "flac"
	}
	return strings.TrimSpace(kind)
}

// mp4a finds the kind of sound in the nested descriptors of an esds box.
func mp4a(b []byte) string {
	if len(b) < 4 {
		return "mp4a"
	}
	b = b[4:]
	open := func(tag byte) []byte {
		for len(b) > 1 {
			t := b[0]
			n, i := 0, 1
			for ; i < len(b) && i <= 4; i++ {
				n = n<<7 | int(b[i]&0x7F)
				if b[i]&0x80 == 0 {
					i++
					break
				}
			}
			if i > len(b) {
				return nil
			}
			c := b[i:min(len(b), i+n)]
			if t == tag {
				return c
			}
			b = b[min(len(b), i+n):]
		}
		return nil
	}
	if b = open(3); len(b) < 3 {
		return "mp4a"
	}
	b = b[3:]
	if b = open(4); len(b) < 13 {
		return "mp4a"
	}
	object := b[0]
	if object != 0x40 {
		return fmt.Sprintf("mp4a.%02X", object)
	}
	b = b[13:]
	if b = open(5); len(b) < 1 {
		return "mp4a.40.2"
	}
	return fmt.Sprintf("mp4a.40.%d", b[0]>>3)
}

// fragment is where one moof box lies in time, by the track that leads.
type fragment struct {
	has        bool // it holds something of that track
	key        bool // and starts with a picture that can be decoded by itself
	start, end int64
}

func (h header) fragment(moof []byte) fragment {
	var f fragment
	each(moof[8:], func(k string, traf []byte) {
		tfhd := find(traf, "tfhd")
		if k != "traf" || f.has || len(tfhd) < 8 || u32(tfhd, 4) != h.lead {
			return
		}
		flags := u32(tfhd, 0) & 0xFFFFFF
		at := 8
		for _, o := range []struct {
			bit uint32
			n   int
		}{{1, 8}, {2, 4}} {
			if flags&o.bit != 0 {
				at += o.n
			}
		}
		var length, sample uint32 // the defaults
		if flags&8 != 0 {
			length = u32(tfhd, at)
			at += 4
		}
		if flags&16 != 0 {
			at += 4
		}
		if flags&32 != 0 {
			sample = u32(tfhd, at)
		}
		tfdt := find(traf, "tfdt")
		if len(tfdt) < 8 {
			return
		}
		base := uint64(u32(tfdt, 4))
		if tfdt[0] == 1 {
			base = u64(tfdt, 4)
		}
		var cts int32
		var total uint64
		each(traf, func(k string, t []byte) {
			if k != "trun" || len(t) < 8 {
				return
			}
			flags, n, at := u32(t, 0)&0xFFFFFF, int(u32(t, 4)), 8
			if flags&1 != 0 {
				at += 4
			}
			first := !f.has
			f.has = true
			if flags&4 != 0 {
				if first {
					sample = u32(t, at)
				}
				at += 4
			}
			size := 0
			for _, bit := range []uint32{0x100, 0x200, 0x400, 0x800} {
				if flags&bit != 0 {
					size += 4
				}
			}
			for i := 0; i < n && (i == 0 || flags&0x100 != 0) && at+size <= len(t); i++ {
				p := at
				if flags&0x100 != 0 {
					total += uint64(u32(t, p))
					p += 4
				}
				if i == 0 && first {
					if flags&0x200 != 0 {
						p += 4
					}
					if flags&0x400 != 0 {
						sample = u32(t, p)
						p += 4
					}
					if flags&0x800 != 0 {
						cts = int32(u32(t, p))
					}
				}
				at += size
			}
			if flags&0x100 == 0 {
				total += uint64(length) * uint64(n)
			}
		})
		const notSync = 0x10000
		f.key = f.has && sample&notSync == 0
		ms := func(v float64) int64 { return int64(v/h.scale*1000+0.5) - Offset*1000 }
		f.start = ms(float64(base) + float64(cts))
		f.end = ms(float64(base) + float64(cts) + float64(total))
	})
	return f
}

// Output are the last arguments of an ffmpeg run whose stream is to be cut.
// The input side needs -copyts -start_at_zero. The fragments are short so a
// viewer can start with a part of a piece.
func Output() []string {
	return []string{"-output_ts_offset", strconv.Itoa(Offset), "-avoid_negative_ts", "disabled",
		"-movflags", "frag_keyframe+empty_moov+delay_moov+default_base_moof+frag_discont+negative_cts_offsets",
		"-frag_duration", "500000", "-f", "mp4", "pipe:1"}
}

// Keyframes tells an encoder that starts at from (ms) to set a keyframe there
// and at every second even second. It counts from its first picture, so runs
// that start between two pictures may set them one picture later than others.
func Keyframes(from int64) string {
	left := (from+50)/2000*2000 + 2000 - from
	return "expr:if(n_forced,gte(t," + strconv.FormatFloat(float64(left-2)/1000, 'f', 3, 64) + "+(n_forced-1)*2),1)"
}
