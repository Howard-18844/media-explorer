// Package metadata looks up the details (title, tags, voice actors or
// actresses, circle or studio) of ASMR works on DLsite and of JAV titles on
// r18.dev, and stores them for the folder or file they describe. Only a title
// or a code is ever sent out.
package metadata

import (
	"path"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// masks are the characters DLsite puts in place of a censored letter.
const masks = "○●〇◯◎"

const wildcard = '○'

var (
	asmrCodeRe = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(R[JEB]|VJ|BJ)(\d{8}|\d{6})(?:[^0-9]|$)`)
	bareCodeRe = regexp.MustCompile(`(?i)^R(\d{8}|\d{6})$`)
	// The bare form inside a longer name. Eight digits start with 0, unlike a date.
	looseCodeRe = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])R(0\d{7}|\d{6})(?:[^a-z0-9]|$)`)
	onlyCodeRe = regexp.MustCompile(`(?i)^[\[(【]?(R[JEB]?|VJ|BJ)(\d{8}|\d{6})[\])】]?$`)
	javCodeRe  = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])([a-z]{2,6})-(\d{3,5})([^0-9]|$)`)
	// Without a dash only below a folder that says what it holds.
	javLooseRe = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])([a-z]{3,5})(\d{3,5})(?:[^a-z0-9]|$)`)
	bracketsRe = regexp.MustCompile(`【[^】]*】|\[[^\]]*\]|\([^)]*\)|（[^）]*）|［[^］]*］`)
)

// notJAV are prefixes of names that only look like a JAV code.
var notJAV = map[string]bool{"img": true, "dsc": true, "dscn": true, "dscf": true, "vid": true, "mov": true, "mvi": true,
	"pxl": true, "wa": true, "scr": true, "cam": true, "gopr": true, "gx": true, "mp": true, "covid": true, "iso": true,
	"utf": true, "usb": true, "dvd": true, "ep": true, "vol": true, "cd": true, "part": true, "no": true, "track": true,
	"hd": true, "uhd": true, "fps": true, "hevc": true, "aac": true, "season": true, "page": true, "screen": true, "clip": true,
	"web": true, "webdl": true, "webrip": true, "dl": true, "rip": true, "hdtv": true, "pdtv": true, "bluray": true, "bdrip": true, "brrip": true,
	"dvdrip": true, "remux": true, "video": true, "movie": true, "film": true, "episode": true, "audio": true, "photo": true, "image": true,
	"trip": true, "blink": true, "area": true, "apollo": true, "agent": true, "room": true, "day": true, "take": true, "scene": true, "cut": true}

// pictureHeights are numbers that, followed by p or i, are a quality.
var pictureHeights = map[string]bool{"480": true, "576": true, "720": true, "1080": true, "1440": true, "2160": true, "4320": true}

// generic are names of folders inside a work: formats, sections, extras.
// They name no work, so they are never searched for.
var generic = map[string]bool{"mp3": true, "wav": true, "flac": true, "m4a": true, "aac": true, "ogg": true, "opus": true, "audio": true,
	"voice": true, "sound": true, "track": true, "tracks": true, "bonus": true, "extra": true, "extras": true, "omake": true, "disc": true,
	"hires": true, "main": true, "本編": true, "本篇": true, "音声": true, "音声ファイル": true, "ボイス": true, "トラック": true, "おまけ": true,
	"特典": true, "購入特典": true, "早期購入特典": true, "イラスト": true, "台本": true, "サンプル": true, "その他": true, "ハイレゾ": true,
	"高音質": true, "seなし": true, "seあり": true, "se無し": true, "se有り": true, "se有": true, "se無": true, "効果音なし": true, "効果音あり": true,
	"効果音無し": true, "効果音有り": true, "bgmなし": true, "bgmあり": true, "ループ": true, "フリートーク": true, "字幕": true, "分割版": true,
	"差分": true, "通常版": true, "mp3版": true, "wav版": true}

// ASMRCode finds a DLsite work number in a name ("RJ01394299"). A name that
// is nothing but the digits after an R counts as an RJ number.
func ASMRCode(name string) string {
	name = norm.NFKC.String(strings.TrimSpace(name))
	if m := bareCodeRe.FindStringSubmatch(name); m != nil {
		return "RJ" + m[1]
	}
	if m := asmrCodeRe.FindStringSubmatch(name); m != nil {
		p := strings.ToUpper(m[1])
		if p == "RE" { // the English shop's number for the same work
			p = "RJ"
		}
		return p + m[2]
	}
	return ""
}

// LooseASMRCode also takes the digits after an R from inside a longer name
// ("R123456 title"); it is for names that surely are about a sound work.
func LooseASMRCode(name string) string {
	if c := ASMRCode(name); c != "" {
		return c
	}
	if m := looseCodeRe.FindStringSubmatch(norm.NFKC.String(name)); m != nil {
		return "RJ" + m[1]
	}
	return ""
}

// JAVCode finds a JAV code in a name ("SSIS-001"). loose also accepts one
// without the dash ("ssis001"), and a number that may be a year; it is for
// names in a folder that says it holds JAV.
func JAVCode(name string, loose bool) string {
	name = norm.NFKC.String(name)
	for _, m := range javCodeRe.FindAllStringSubmatch(name, -1) {
		year := len(m[2]) == 4 && (strings.HasPrefix(m[2], "19") || strings.HasPrefix(m[2], "20"))
		height := pictureHeights[m[2]] && strings.ContainsAny(strings.ToLower(m[3]), "pi") && m[3] != ""
		if !notJAV[strings.ToLower(m[1])] && !height && (loose || !year) {
			return strings.ToUpper(m[1]) + "-" + m[2]
		}
	}
	if loose {
		if m := javLooseRe.FindStringSubmatch(name); m != nil && !notJAV[strings.ToLower(m[1])] {
			return strings.ToUpper(m[1]) + "-" + m[2]
		}
	}
	return ""
}

// Display is the name to show for a file or folder whose own name is only a
// code ("" when its name says more than that). A DLsite number gives way to
// the title; a JAV code stays in front of it, since people go by it.
func Display(name string, isDir bool, code, title string) string {
	if title == "" {
		return ""
	}
	if !isDir {
		name = strings.TrimSuffix(name, path.Ext(name))
	}
	name = strings.TrimSpace(name)
	if onlyCodeRe.MatchString(norm.NFKC.String(name)) {
		return title
	}
	if strings.EqualFold(name, code) {
		return code + " " + title
	}
	return ""
}

func isMask(r rune) bool { return strings.ContainsRune(masks, r) }

// Query is the text to search DLsite for, given a folder named by title. The
// site matches every word, so brackets (whose text the site may have masked)
// go, and of a title with masked letters only the longest clean stretch
// stays. "" means there is too little left to search for.
func Query(name string) string {
	name = norm.NFC.String(name)
	core := strings.TrimSpace(bracketsRe.ReplaceAllString(name, " "))
	if utf8.RuneCountInString(squash(core)) < 3 {
		core = strings.NewReplacer("【", " ", "】", " ", "[", " ", "]", " ", "(", " ", ")", " ", "（", " ", "）", " ").Replace(name)
	}
	best := ""
	for _, part := range strings.FieldsFunc(core, isMask) {
		// Characters Windows forbids in names are often swapped or dropped.
		part = strings.Join(strings.FieldsFunc(part, func(r rune) bool {
			return unicode.IsSpace(r) || strings.ContainsRune(`\/:*?"<>|_／：＊？”＜＞｜`, r)
		}), " ")
		if utf8.RuneCountInString(part) > utf8.RuneCountInString(best) {
			best = part
		}
	}
	if q := squash(best); utf8.RuneCountInString(q) < 3 || generic[q] || generic[strings.TrimFunc(q, unicode.IsDigit)] {
		return ""
	}
	return best
}

// squash reduces a name to what two spellings of a title share: letters and
// digits, width and case folded, with every mask as one wildcard.
func squash(s string) string {
	var b strings.Builder
	for _, r := range norm.NFKC.String(s) {
		switch {
		case isMask(r):
			b.WriteRune(wildcard)
		case unicode.IsLetter(r), unicode.IsDigit(r):
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

func sameRunes(a, b []rune) bool {
	if len(a) != len(b) {
		return false
	}
	clean := 0
	for i := range a {
		if a[i] == wildcard || b[i] == wildcard {
			continue
		}
		if a[i] != b[i] {
			return false
		}
		clean++
	}
	return clean >= 3
}

// matchKind grades how well a folder name fits a title.
type matchKind int

const (
	noMatch   matchKind = iota
	partMatch           // one is inside the other
	coreMatch           // the same apart from what is in brackets
	fullMatch
)

// minCore is how long a title without its brackets must be to say which work
// it is.
const minCore = 5

// minPart is how long a title must be to be recognised inside a longer name
// (or the other way round, for a name cut short).
const minPart = 10

// match compares a folder name with a work's title. A masked letter on either
// side stands for any letter.
func match(name, title string) matchKind {
	strip := func(s string) string { return bracketsRe.ReplaceAllString(s, "") }
	na, ta := []rune(squash(name)), []rune(squash(title))
	nb, tb := []rune(squash(strip(name))), []rune(squash(strip(title)))
	if sameRunes(na, ta) {
		return fullMatch
	}
	if len(nb) >= minCore && len(tb) >= minCore && (sameRunes(nb, tb) || sameRunes(na, tb) || sameRunes(nb, ta)) {
		return coreMatch
	}
	if contains(na, tb) || contains(ta, nb) {
		return partMatch
	}
	return noMatch
}

func contains(long, short []rune) bool {
	if len(short) < minPart || len(short) > len(long) {
		return false
	}
	for i := 0; i+len(short) <= len(long); i++ {
		if sameRunes(long[i:i+len(short)], short) {
			return true
		}
	}
	return false
}

// hit is one search result.
type hit struct{ code, title string }

// bestHit is the result that is the named work: of the best grade there is,
// the only one, or several under one title (editions of the same work). When
// different works fit equally well there is no telling, so it is no match.
func bestHit(name string, hits []hit) (hit, bool) {
	for _, want := range []matchKind{fullMatch, coreMatch, partMatch} {
		var got []hit
		for _, h := range hits {
			if match(name, h.title) == want {
				got = append(got, h)
			}
		}
		if len(got) == 0 {
			continue
		}
		for _, h := range got[1:] {
			if squash(h.title) != squash(got[0].title) {
				return hit{}, false
			}
		}
		return got[0], true
	}
	return hit{}, false
}
