// Package subs holds what the app knows about subtitles and lyrics beyond
// serving them: reading their lines, finding the file that belongs to a song or
// video, putting one beside it, and translating them in the background.
package subs

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Cue is one line (or a few that show together) and when it shows, in ms.
type Cue struct {
	Start, End int64
	Text       string
}

var (
	timeRe = regexp.MustCompile(`^(?:(\d+):)?(\d{1,2}):(\d{2})[.,](\d{1,3})$`)
	tagRe  = regexp.MustCompile(`<[^>]*>`)
	breaks = strings.NewReplacer("\r\n", "\n", "\r", "\n")
)

func parseTime(s string) (int64, bool) {
	m := timeRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0, false
	}
	n := func(s string) int64 { v, _ := strconv.ParseInt(s, 10, 64); return v }
	return ((n(m[1])*60+n(m[2]))*60+n(m[3]))*1000 + n((m[4] + "00")[:3]), true
}

// ParseVTT reads the cues of a WebVTT text as plain lines, by start time.
// Empty ones are left out.
func ParseVTT(src string) []Cue {
	lines := strings.Split(breaks.Replace(strings.TrimPrefix(src, "\ufeff")), "\n")
	var out []Cue
	for i := 0; i < len(lines); i++ {
		from, to, ok := strings.Cut(lines[i], "-->")
		if !ok {
			continue
		}
		start, ok1 := parseTime(from)
		var end int64
		var ok2 bool
		if f := strings.Fields(to); len(f) > 0 {
			end, ok2 = parseTime(f[0])
		}
		if !ok1 || !ok2 {
			continue
		}
		var body []string
		for i+1 < len(lines) && strings.TrimSpace(lines[i+1]) != "" {
			i++
			if t := strings.TrimSpace(html.UnescapeString(tagRe.ReplaceAllString(lines[i], ""))); t != "" {
				body = append(body, t)
			}
		}
		if len(body) > 0 {
			out = append(out, Cue{start, max(start, end), strings.Join(body, "\n")})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	return out
}

func stamp(ms int64) string {
	return fmt.Sprintf("%02d:%02d:%02d.%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}

var escape = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

// WriteVTT is cues as WebVTT. Empty lines, which would end a cue, are dropped.
func WriteVTT(cues []Cue) []byte {
	var b strings.Builder
	b.WriteString("WEBVTT\n")
	for _, c := range cues {
		fmt.Fprintf(&b, "\n%s --> %s\n%s\n", stamp(c.Start), stamp(c.End), escape.Replace(oneBlock(c.Text)))
	}
	return []byte(b.String())
}

func oneBlock(s string) string {
	var keep []string
	for l := range strings.SplitSeq(breaks.Replace(s), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			keep = append(keep, l)
		}
	}
	return strings.Join(keep, "\n")
}

// Doc names a text by its lines alone: another timing or format of it is the
// same text.
func Doc(cues []Cue) string {
	h := sha256.New()
	for _, c := range cues {
		fmt.Fprintf(h, "%d:%s", len(c.Text), c.Text)
	}
	return hex.EncodeToString(h.Sum(nil)[:16])
}

var (
	lrcRe   = regexp.MustCompile(`(?m)^\s*\[\d+:\d{2}(?:[.:]\d{1,3})?\]`)
	arrowRe = regexp.MustCompile(`(?m)^\s*(?:\d+:)?\d{1,2}:\d{2}[.,]\d{1,3}\s*-->`)
)

// Format tells by its content what a text is: "vtt", "ass", "srt", "lrc", or
// "txt" for lines without times.
func Format(text string) string {
	head := text[:min(len(text), 64<<10)]
	switch {
	case strings.HasPrefix(strings.TrimLeft(head, "\ufeff \r\n\t"), "WEBVTT"):
		return "vtt"
	case strings.Contains(head, "[Script Info]"), strings.Contains(head, "\nDialogue:"):
		return "ass"
	case arrowRe.MatchString(head):
		return "srt"
	case lrcRe.MatchString(head):
		return "lrc"
	}
	return "txt"
}

// MaxPlain is how many lines a text without times may have.
const MaxPlain = 5000

// Plain is a text without times: all its lines are cues at 0.
func Plain(text string) []Cue {
	var out []Cue
	for l := range strings.SplitSeq(breaks.Replace(text), "\n") {
		if l = strings.TrimSpace(l); l != "" && len(out) < MaxPlain {
			out = append(out, Cue{Text: l})
		}
	}
	return out
}

var anyTime = regexp.MustCompile(`(?:(\d{1,2}):)?(\d{1,3}):(\d{2})[.,:]\d`)

// LastTime is the latest time (ms) written in a subtitle or lyrics file of any
// text format, 0 when there is none. It needs no conversion.
func LastTime(raw []byte) int64 {
	n := func(b []byte) int64 { v, _ := strconv.ParseInt(string(b), 10, 64); return v }
	var last int64
	for _, m := range anyTime.FindAllSubmatch(raw, -1) {
		if s := n(m[3]); s < 60 {
			last = max(last, ((n(m[1])*60+n(m[2]))*60+s)*1000)
		}
	}
	return last
}
