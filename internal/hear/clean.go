package hear

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/davidho/media-explorer/internal/subs"
)

// Line is one line heard, in ms.
type Line struct {
	Start int64  `json:"s"`
	End   int64  `json:"e"`
	Text  string `json:"t"`
}

// place moves the lines of a part, whose times are from its own start, to
// where they are in the file. Those that start after the part ends are heard
// again by the next one.
func place(lines []Line, start, length int64, last bool) []Line {
	out := []Line{}
	for _, l := range lines {
		if l.Start < 0 || !last && l.Start >= length {
			continue
		}
		if last {
			l.End = min(l.End, length+1000)
		}
		l.Start += start
		l.End += start
		out = append(out, l)
	}
	return out
}

// join puts the lines of the next part after those before, without the ones
// heard twice where the parts overlap.
func join(all, next []Line) []Line {
	for len(all) > 0 && len(next) > 0 {
		a, b := bare(all[len(all)-1].Text), bare(next[0].Text)
		if b != "" && next[0].Start < all[len(all)-1].End && (strings.Contains(a, b) || strings.Contains(b, a)) {
			if len(b) > len(a) {
				all[len(all)-1].Text = next[0].Text
			}
			all[len(all)-1].End = max(all[len(all)-1].End, next[0].End)
			next = next[1:]
			continue
		}
		break
	}
	return append(all, next...)
}

// bare is a text without spaces and punctuation, lower case.
func bare(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) || r == utf8.RuneError {
			return -1
		}
		return unicode.ToLower(r)
	}, s)
}

// madeUp are lines the model writes over silence, having learnt them from
// videos. A line is dropped only when it is nothing but one of them.
var madeUp = regexp.MustCompile(`^(?:` + strings.Join([]string{
	`(?:本日は|最後まで)*ご(?:視聴|清聴)(?:頂き|いただき)?(?:まして)?(?:本当に)?ありがとうございま(?:した|す)`,
	`(?:高評価と?)?チャンネル登録(?:と高評価)?(?:を?よろしく(?:お願い(?:いた)?します)?|を?お願い(?:いた)?します)`,
	`字幕(?:は|を|制作)?.{0,20}提供(?:しました|します)?`,
	`(?:thanks|thankyou)(?:so|very)?(?:much)?forwatching`,
	`subtitlesbytheamaraorgcommunity`,
	`시청해주셔서감사합니다`,
	`请不吝点赞订阅转发打赏支持明镜与点点栏目`,
	`字幕由amaraorg社区提供`,
	`請不吝點贊訂閱轉發打賞支持明鏡與點點欄目`,
	`字幕由amaraorg社區提供`,
}, "|") + `)$`)

// Clean drops made-up and empty lines and times out of order, and a line said
// four times or more in a row is kept once.
func Clean(lines []Line) []Line {
	var good []Line
	for _, l := range lines {
		l.Text = strings.TrimSpace(strings.ReplaceAll(l.Text, string(utf8.RuneError), ""))
		if b := bare(l.Text); b == "" || madeUp.MatchString(b) || l.Start < 0 || l.End <= l.Start {
			continue
		}
		good = append(good, l)
	}
	slices.SortStableFunc(good, func(a, b Line) int { return int(a.Start - b.Start) })
	var out []Line
	for i := 0; i < len(good); {
		j := i + 1
		for j < len(good) && bare(good[j].Text) == bare(good[i].Text) {
			j++
		}
		if j-i >= 4 {
			out = append(out, good[i])
		} else {
			out = append(out, good[i:j]...)
		}
		i = j
	}
	for i := range len(out) - 1 {
		if n := out[i+1].Start; out[i].End > n && n > out[i].Start {
			out[i].End = n
		}
	}
	return out
}

// SRT writes lines as a SubRip file.
func SRT(lines []Line) []byte {
	cues := make([]subs.Cue, len(lines))
	for i, l := range lines {
		cues[i] = subs.Cue{Start: l.Start, End: l.End, Text: l.Text}
	}
	// SubRip differs from WebVTT in its numbers and its commas.
	blocks := strings.Split(strings.TrimRight(string(subs.WriteVTT(cues)), "\n"), "\n\n")[1:]
	var b strings.Builder
	for i, block := range blocks {
		times, text, _ := strings.Cut(block, "\n")
		b.WriteString(strconv.Itoa(i+1) + "\n" + strings.ReplaceAll(times, ".", ",") + "\n" + unescape.Replace(text) + "\n\n")
	}
	return []byte(b.String())
}

var unescape = strings.NewReplacer("&lt;", "<", "&gt;", ">", "&amp;", "&")
