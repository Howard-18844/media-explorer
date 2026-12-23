package api

import (
	"bytes"
	"os"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
)

// Subtitle files are often not UTF-8: Big5 or GBK for Chinese, Shift-JIS, EUC-KR, or Windows-1252
// for Western languages. Many byte strings decode without error in several of these, so the
// candidates are scored by how much the result looks like real text in that language.

type charsetCand struct {
	name string
	enc  encoding.Encoding
}

var charsetCands = []charsetCand{
	{"big5", traditionalchinese.Big5},
	{"gbk", simplifiedchinese.GB18030},
	{"shift_jis", japanese.ShiftJIS},
	{"euc-kr", korean.EUCKR},
	{"cp1252", charmap.Windows1252},
}

// The most frequent Chinese characters, traditional and simplified. Text decoded with the wrong
// Chinese codec is full of rare characters and hardly any of these.
const commonHan = "的一是不了人我在有他這个们来你说到大上们為为那子就也時时得要會会可以麼么沒没麼說個們來過过還还嗎吗吧呢啊好看想知道去什麼怎樣样現现在對对出事情自己她他們這裡里後后天們很都"

// Frequent Korean syllables (random EUC-KR byte pairs decode to valid but mostly rare ones).
const commonHangul = "이다는의가에을를하고서한지있요니습것수도로나그사기아게어보시해다면야우리내네거해서요안녕오늘좋은날입반갑"

func scoreText(s string) int {
	score := 0
	prevHigh := false // the previous rune was a non-ASCII Latin-1/1252 character
	for _, r := range s {
		high := r >= 0xA0 && r <= 0x24F || r >= 0x2010 && r <= 0x2122
		switch {
		case r == utf8.RuneError:
			score -= 20
		case r >= 0x80 && r < 0xA0: // C1 controls: bytes that are not text in this codec
			score -= 10
		case strings.ContainsRune(commonHan, r), strings.ContainsRune(commonHangul, r):
			score += 8
		case r >= 0x3041 && r <= 0x30FF: // kana
			score += 4
		case r >= 0x4E00 && r <= 0x9FFF, r >= 0xAC00 && r <= 0xD7A3: // Han, Hangul
			score += 2
		case r >= 0xE000 && r <= 0xF8FF: // private use: a codec's unassigned area
			score -= 8
		case high && prevHigh:
			// Western text has accented letters between plain ones; runs of them are CJK bytes
			// read as Windows-1252.
			score -= 3
		case high:
			score++
		}
		prevHigh = high
	}
	return score
}

// toUTF8 returns subtitle bytes as UTF-8 text: unchanged when already UTF-8 (without a BOM),
// decoded from UTF-16 with a BOM, else decoded with ME_SUB_CHARSET when set, or with the
// best-scoring guess.
func toUTF8(b []byte) []byte {
	if bytes.HasPrefix(b, []byte("\xEF\xBB\xBF")) {
		b = b[3:]
	}
	if len(b) >= 2 && ((b[0] == 0xFF && b[1] == 0xFE) || (b[0] == 0xFE && b[1] == 0xFF)) {
		return utf16ToUTF8(b[2:], b[0] == 0xFE)
	}
	if utf8.Valid(b) {
		return b
	}
	if want := strings.ToLower(strings.TrimSpace(os.Getenv("ME_SUB_CHARSET"))); want != "" {
		for _, c := range charsetCands {
			if c.name == want || (want == "gb18030" || want == "gb2312") && c.name == "gbk" {
				if out, err := c.enc.NewDecoder().Bytes(b); err == nil {
					return out
				}
			}
		}
	}
	best, bestScore := []byte(nil), 0
	for i, c := range charsetCands {
		out, err := c.enc.NewDecoder().Bytes(b)
		if err != nil {
			continue
		}
		if sc := scoreText(string(out)) + layoutScore(c.name, b); best == nil || sc > bestScore || (sc == bestScore && i == len(charsetCands)-1 && sc <= 0) {
			best, bestScore = out, sc
		}
	}
	if best == nil || bestScore <= 0 {
		// Nothing looks like CJK text: a Western file. Windows-1252 decodes any byte.
		out, _ := charmap.Windows1252.NewDecoder().Bytes(b)
		return out
	}
	return best
}

// layoutScore looks at where the two-byte characters fall. Big5 keeps its common characters at
// lead bytes A4–C6 and GB2312's common ones are at B0–D7 with both bytes ≥ A1; text read with the
// wrong one lands in the rare areas (Big5 C9–F9, GBK's extensions with a low second byte).
func layoutScore(name string, b []byte) int {
	if name != "big5" && name != "gbk" {
		return 0
	}
	score := 0
	for i := 0; i+1 < len(b); i++ {
		lead, trail := b[i], b[i+1]
		if lead < 0x81 {
			continue
		}
		switch name {
		case "big5":
			if lead >= 0xC9 {
				score--
			}
		case "gbk":
			if trail < 0xA1 || lead >= 0xD8 {
				score--
			}
		}
		i++ // skip the trail byte
	}
	return score
}

func utf16ToUTF8(b []byte, bigEndian bool) []byte {
	u := make([]uint16, len(b)/2)
	for i := range u {
		if bigEndian {
			u[i] = uint16(b[2*i])<<8 | uint16(b[2*i+1])
		} else {
			u[i] = uint16(b[2*i+1])<<8 | uint16(b[2*i])
		}
	}
	return []byte(string(utf16.Decode(u)))
}

// knownCharset: an encoding a person may choose for a file.
func knownCharset(name string) bool {
	for _, c := range charsetCands {
		if c.name == name {
			return true
		}
	}
	return name == "utf-8"
}

// decodeSub reads b as the chosen encoding, or finds it out ("").
func decodeSub(b []byte, charset string) []byte {
	for _, c := range charsetCands {
		if c.name == charset {
			if out, err := c.enc.NewDecoder().Bytes(b); err == nil {
				return out
			}
		}
	}
	if charset == "utf-8" {
		return bytes.TrimPrefix(b, []byte("\xEF\xBB\xBF"))
	}
	return toUTF8(b)
}
