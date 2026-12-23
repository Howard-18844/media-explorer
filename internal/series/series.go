// Package series tells whether a folder of folders is a series, and in which
// order its episodes go. It looks only at what the caller passes in.
package series

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/davidho/media-explorer/internal/media"
)

// Folder is a direct subfolder of the folder asked about.
type Folder struct {
	Name string
	Item bool   // an item folder or a looked-up work
	Term string // the series its work belongs to
}

// Episode is a subfolder that is part of the series.
type Episode struct {
	Index  int // into the folders passed in
	Number int // 0: its name has none
}

var (
	// Full-width digits and marks read as their plain forms.
	narrow = strings.NewReplacer("０", "0", "１", "1", "２", "2", "３", "3", "４", "4", "５", "5", "６", "6", "７", "7", "８", "8", "９", "9",
		"＃", "#", "（", "(", "）", ")", "　", " ", "．", ".")
	// Numbers that say nothing about the order: work codes, dates, formats.
	noise = regexp.MustCompile(`(?i)\b(?:rj|bj|vj)\d{4,}|(?:19|20)\d\d(?:[-./年]\d{1,2}(?:[-./月]\d{1,2}日?)?)?|` +
		`mp[34]|\d+(?:\.\d+)?\s*(?:khz|kbps|bit|fps|k\b)|\d{3,4}p\b|h\.?26[45]`)
	// A folder that holds a part of one thing, not an episode.
	part = regexp.MustCompile(`(?i)^(?:(?:disc|disk|cd|dvd|ディスク)[\s._-]*\d*|wav|mp3|flac|ogg|aac|m4a|mp4|hi-?res|ハイレゾ.*|` +
		`(?:se|効果音)\s*(?:なし|無し|あり|有り|抜き|カット).*|(?:no|without|with)[\s_-]*se|.*特典.*|.*おまけ.*|bonus.*|extras?|omake.*|` +
		`pv|trailer|sample|サンプル|cover|jacket|ジャケット|images?|画像|イラスト|scans?|subs?|subtitles?|字幕|台本|script)$`)

	// Markers that number a folder on their own.
	strong = []*regexp.Regexp{
		regexp.MustCompile(`第\s*([0-9一二三四五六七八九十]+)\s*[話巻章回夜弾作幕部集]`),
		regexp.MustCompile(`(?i)(?:^|[^a-z])(?:vol(?:ume)?|ep(?:isode)?|part|chapter)[\s._]*(\d{1,4})`),
		regexp.MustCompile(`#\s*(\d{1,4})`),
		regexp.MustCompile(`^\s*(\d{1,3})(?:$|[\s._\-)\]】])`),
	}
	// Markers that count only beside a folder with the same words before them.
	weak = []*regexp.Regexp{
		regexp.MustCompile(`([ⅠⅡⅢⅣⅤⅥⅦⅧⅨⅩⅪⅫ])`),
		regexp.MustCompile(`(?:^|[\s_\-(\[【])(II|III|IV|VI|VII|VIII|IX)(?:$|[\s_\-)\]】:：～〜~])`),
		regexp.MustCompile(`(?:^|[\s_\-(\[【])([上中下]|前|後)(?:[巻編])?(?:$|[\s_\-)\]】])`),
		regexp.MustCompile(`([上下]巻|[前中後]編)`),
		regexp.MustCompile(`(?:^|[^0-9.])(\d{1,3})(?:$|[\s\-～〜~:：(\[【「)\]】])`),
	}
	words = map[string]int{"上": 1, "中": 2, "下": 3, "前": 1, "後": 2, "上巻": 1, "下巻": 3, "前編": 1, "中編": 2, "後編": 3,
		"II": 2, "III": 3, "IV": 4, "VI": 6, "VII": 7, "VIII": 8, "IX": 9}
)

// value reads a matched number: digits, roman, kanji or 上中下.
func value(s string) int {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	if n, ok := words[s]; ok {
		return n
	}
	if r := []rune(s)[0]; r >= 'Ⅰ' && r <= 'Ⅻ' {
		return int(r-'Ⅰ') + 1
	}
	n := 0
	for _, r := range s {
		if r == '十' {
			n = max(n, 1) * 10
		} else {
			n += slices.Index([]rune("一二三四五六七八九"), r) + 1
		}
	}
	return n
}

// Number reads the episode number in a folder name. stem is "" for a marker
// that stands alone, else the words before a number that needs company.
// ok is false for a name without a number.
func Number(name string) (n int, stem string, ok bool) {
	s := strings.TrimSpace(noise.ReplaceAllString(narrow.Replace(name), " "))
	for _, re := range strong {
		if m := re.FindStringSubmatch(s); m != nil {
			return value(m[1]), "", true
		}
	}
	for _, re := range weak {
		if m := re.FindStringSubmatchIndex(s); m != nil {
			before := strings.ToLower(strings.Trim(s[:m[2]], " _-([【"))
			if before == "" {
				before = " " // nothing before it: company is another such name
			}
			return value(s[m[2]:m[3]]), before, true
		}
	}
	return 0, "", false
}

// IsPart reports a folder that holds a part of something (a disc, a format,
// the bonus): never an episode.
func IsPart(name string) bool {
	return strings.HasPrefix(name, ".") || part.MatchString(strings.TrimSpace(narrow.Replace(name)))
}

// Episodes orders the folders that can be episodes: by number, then name.
func Episodes(folders []Folder) []Episode {
	var out []Episode
	for i, f := range folders {
		if !IsPart(f.Name) {
			n, _, _ := Number(f.Name)
			out = append(out, Episode{i, n})
		}
	}
	slices.SortStableFunc(out, func(a, b Episode) int {
		if a.Number != b.Number {
			if a.Number == 0 || b.Number == 0 { // unnumbered ones go last
				return b.Number - a.Number
			}
			return a.Number - b.Number
		}
		x, y := folders[a.Index].Name, folders[b.Index].Name
		if media.NaturalLess(x, y) {
			return -1
		} else if media.NaturalLess(y, x) {
			return 1
		}
		return 0
	})
	return out
}

// Detect reports whether the folders make a series: two or more, at least 80 %
// of them, are items with numbers in their names, or their works name one
// series.
func Detect(folders []Folder) bool {
	eps := Episodes(folders)
	enough := func(n int) bool { return n >= 2 && n*5 >= len(eps)*4 }
	terms := map[string]int{}
	stems := map[string]int{}
	for _, e := range eps {
		f := folders[e.Index]
		if f.Term != "" {
			terms[strings.ToLower(f.Term)]++
		}
		if _, stem, ok := Number(f.Name); ok && stem != "" {
			stems[stem]++
		}
	}
	for _, n := range terms {
		if enough(n) {
			return true
		}
	}
	count := 0
	numbers := map[int]bool{}
	for _, e := range eps {
		f := folders[e.Index]
		n, stem, ok := Number(f.Name)
		if ok && f.Item && (stem == "" || stems[stem] > 1) {
			count++
			numbers[n] = true
		}
	}
	// The numbers must mostly differ: copies of one episode are not a series.
	return enough(count) && len(numbers) >= 2 && len(numbers)*5 >= count*4
}
