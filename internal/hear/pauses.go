package hear

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// The voice detector takes the pauses out before whisper listens, and
// whisper-cli puts a line that touches a pause anywhere in it, sometimes
// minutes early. It does say what it took out, and when each word came in the
// shortened sound; from these the lines get their real times.

// spoken is a stretch of voice: when it is in the sound, and when in what
// whisper heard. Milliseconds, as all here.
type spoken struct{ from, to, heardFrom, heardTo int64 }

// word is a piece of a line, with its time in what whisper heard.
type word struct {
	text     string
	from, to int64
}

const (
	pauseMs = 1000 // a shorter pause does not part a line
	nearMs  = 600  // how far off the times of words are, about
	leastMs = 200  // no line is shorter
)

var spokenRE = regexp.MustCompile(`vad_segment_info: orig_start: ([\d.]+), orig_end: ([\d.]+), vad_start: ([\d.]+), vad_end: ([\d.]+)`)

// spokenLog collects the stretches from what whisper-cli says.
type spokenLog struct {
	rest []byte
	all  []spoken
}

func (l *spokenLog) Write(p []byte) (int, error) {
	l.rest = append(l.rest, p...)
	for {
		i := bytes.IndexByte(l.rest, '\n')
		if i < 0 {
			break
		}
		if m := spokenRE.FindSubmatch(l.rest[:i]); m != nil {
			var v [4]int64
			for k := range v {
				f, _ := strconv.ParseFloat(string(m[k+1]), 64)
				v[k] = int64(f*1000 + 0.5)
			}
			l.all = append(l.all, spoken{v[0], v[1], v[2], v[3]})
		}
		l.rest = l.rest[i+1:]
	}
	if len(l.rest) > 64<<10 { // no line is this long
		l.rest = nil
	}
	return len(p), nil
}

// real is when a moment of what whisper heard is in the sound.
func real(at int64, all []spoken) int64 {
	for i, s := range all {
		if at <= s.heardTo {
			return s.from + min(max(at-s.heardFrom, 0), s.to-s.from)
		}
		if i+1 < len(all) && at < all[i+1].heardFrom { // in the join
			if at-s.heardTo < all[i+1].heardFrom-at {
				return s.to
			}
			return all[i+1].from
		}
	}
	return all[len(all)-1].to
}

// retime gives a line its real times, in parts when it runs over a pause.
func retime(l Line, words []word, all []spoken) []Line {
	said := ""
	for _, w := range words {
		said += w.text
	}
	if len(words) == 0 || len(all) == 0 {
		return []Line{l}
	}
	first, last := words[0].from, words[len(words)-1].to
	start, end := int64(-1), int64(-1)
	var out []Line
	done, bytesDone := 0, 0 // words and bytes of l.Text in the lines before
	for i := 0; i+1 < len(all); i++ {
		before, after := all[i], all[i+1]
		if after.from-before.to < pauseMs {
			continue
		}
		join := (before.heardTo + after.heardFrom) / 2
		if join+nearMs < first {
			continue
		}
		if join-nearMs > last {
			break
		}
		// The whole line near one join: it is on the side where most of it is.
		if (first+last)/2 >= join && first > join-nearMs {
			start = after.from
			continue
		}
		if (first+last)/2 < join && last < join+nearMs {
			end = before.to
			break
		}
		at := cutAt(words, done, join)
		if at < 0 || said != l.Text {
			continue
		}
		n := bytesDone
		for _, w := range words[done:at] {
			n += len(w.text)
		}
		if !utf8.RuneStart(l.Text[n]) {
			continue
		}
		if start < 0 {
			start = real(words[done].from, all)
		}
		out = append(out, Line{start, max(before.to, start+leastMs), l.Text[bytesDone:n]})
		start, done, bytesDone = after.from, at, n
	}
	if start < 0 {
		start = real(words[done].from, all)
	}
	if end < 0 {
		end = real(last, all)
	}
	return append(out, Line{start, max(end, start+leastMs), l.Text[bytesDone:]})
}

// cutAt is the word a new line begins with at a join, best after a full stop
// or a comma; -1 when none is near.
func cutAt(words []word, done int, join int64) int {
	best, at := int64(nearMs), -1
	for k := done + 1; k < len(words); k++ {
		far := words[k].from - join
		if far < 0 {
			far = -far
		}
		if far > 2*nearMs {
			continue
		}
		if stops(words[k-1].text) {
			far -= 400
		}
		if stops(words[k].text) {
			far += nearMs
		}
		if far < best {
			best, at = far, k
		}
	}
	return at
}

func stops(s string) bool {
	s = strings.TrimSpace(s)
	r, _ := utf8.DecodeLastRuneInString(s)
	return s != "" && strings.ContainsRune("、。！？…，,.!?♪", r)
}

// rawWord is a token as whisper-cli writes it. One can be half a character;
// raw bytes keep it, where a string would turn it into something else.
type rawWord struct {
	Text    halfText `json:"text"`
	Offsets struct {
		From int64 `json:"from"`
		To   int64 `json:"to"`
	} `json:"offsets"`
}

type halfText string

func (h *halfText) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSuffix(bytes.TrimPrefix(b, []byte{'"'}), []byte{'"'})
	var out []byte
	for i := 0; i < len(b); i++ {
		if b[i] != '\\' || i+1 == len(b) {
			out = append(out, b[i])
			continue
		}
		i++
		switch b[i] {
		case 'n':
			out = append(out, '\n')
		case 't':
			out = append(out, '\t')
		case 'r':
			out = append(out, '\r')
		case 'u':
			if i+4 < len(b) {
				n, _ := strconv.ParseUint(string(b[i+1:i+5]), 16, 16)
				out = utf8.AppendRune(out, rune(n))
				i += 4
			}
		default:
			out = append(out, b[i])
		}
	}
	*h = halfText(out)
	return nil
}

// wordsOf leaves out whisper's marks, such as [_BEG_].
func wordsOf(raw []rawWord) []word {
	var out []word
	for _, r := range raw {
		if t := string(r.Text); t != "" && !strings.HasPrefix(t, "[_") {
			out = append(out, word{t, r.Offsets.From, r.Offsets.To})
		}
	}
	return out
}
