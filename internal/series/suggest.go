package series

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/davidho/media-explorer/internal/media"
)

// Work is a folder that may belong to a series, wherever it lies.
type Work struct {
	Root, Parent, Name string
	Title              string // of the looked-up work, "" when there is none
	Code, Maker        string
	Term               string // the series its shop names
	Released           string
	Taken              bool // in a series somebody made
}

// Why a group is taken for a series, the surest first.
const (
	ByTerm    = "term"    // the shop says so
	ByNumbers = "numbers" // the same words with different numbers
	ByTitles  = "titles"  // one circle, the same words with different subtitles
)

// Group is a possible series: places in the works passed in, in order.
type Group struct {
	Key     string // stays the same as works come and go
	Name    string
	Why     string
	Members []int
}

var (
	bracketed = regexp.MustCompile(`【[^】]*】|\[[^\]]*\]|\([^)]*\)|『|』|"`)
	// A number that stands in brackets; not a digit, or copies named "x (2)" count.
	boxed    = regexp.MustCompile(`[(\[【]\s*([上中下][巻編]?|[前中後]編|[ⅠⅡⅢⅣⅤⅥⅦⅧⅨⅩ])\s*[)\]】]`)
	product  = regexp.MustCompile(`(?i)\b[a-z]{2,6}[-_]?\d{3,}\b`)
	marker   = regexp.MustCompile(`(?i)^(?:vol|ep|part|no)`)
	subtitle = regexp.MustCompile(`[~～〜「:：|｜/／]|\s[-–—]+\s`)
	spaces   = regexp.MustCompile(`\s+`)
)

const edges = " _-–—!?！？・.、。,#＃☆★♪♡♥…([【"

// general are words many titles of one circle begin with.
var general = regexp.MustCompile(`^(?:asmr|ku100|binaural|バイノーラル(?:録音)?|ダミヘ|ハイレゾ|催眠(?:音声)?|音声作品?|シチュエーションボイス|耳かき|添い寝|囁き|ささやき|新作|完全版|総集編|[\s・&/+×])+$`)

// parsed is what a name says: the words shared by a series, its number (0:
// none) and all of it, to tell copies.
type parsed struct {
	base, shown string // shown keeps its capital letters
	number      int
	cut         bool // a subtitle follows the base
	all         string
}

func tidy(s string) string {
	return strings.Trim(spaces.ReplaceAllString(bracketed.ReplaceAllString(s, " "), " "), edges)
}

func parse(name string) parsed {
	s := product.ReplaceAllStringFunc(narrow.Replace(name), func(m string) string {
		if marker.MatchString(m) {
			return m // "Vol100" is a number, not a product
		}
		return " "
	})
	s = strings.TrimSpace(noise.ReplaceAllString(s, " "))
	p := parsed{all: strings.ToLower(tidy(boxed.ReplaceAllString(s, " $1 ")))}
	set := func(base string) bool {
		p.shown = tidy(base)
		p.base = strings.ToLower(p.shown)
		return letters(p.base) >= 2
	}
	for _, re := range strong {
		if m := re.FindStringSubmatchIndex(s); m != nil && set(headOf(s[:m[0]])) {
			p.number = value(s[m[2]:m[3]])
			return p
		}
	}
	plain := spaces.ReplaceAllString(bracketed.ReplaceAllString(boxed.ReplaceAllString(s, " $1 "), " "), " ")
	head := headOf(plain)
	for _, re := range weak {
		if m := re.FindStringSubmatchIndex(head); m != nil && set(head[:m[2]]) {
			p.number = value(head[m[2]:m[3]])
			return p
		}
	}
	p.number = 0
	set(head)
	p.cut = head != plain
	return p
}

// headOf is a title without its subtitle.
func headOf(s string) string {
	if m := subtitle.FindStringIndex(s); m != nil && letters(s[:m[0]]) >= 2 {
		return s[:m[0]]
	}
	return s
}

func letters(s string) (n int) {
	for _, r := range s {
		if unicode.IsLetter(r) {
			n++
		}
	}
	return n
}

// Suggest finds folders that are likely volumes of one series. Copies and
// editions of the same volume count once. A folder is in one group at most.
func Suggest(works []Work) []Group {
	type lot struct {
		Group
		at map[int]bool
	}
	names := make([]parsed, len(works))
	terms, stems := map[string]*lot{}, map[string]*lot{}
	put := func(in map[string]*lot, key, name, why string, i int) {
		l := in[key]
		if l == nil {
			l = &lot{Group: Group{Key: key, Name: name, Why: why}, at: map[int]bool{}}
			in[key] = l
		}
		if !l.at[i] {
			l.at[i] = true
			l.Members = append(l.Members, i)
		}
	}
	for i, w := range works {
		if IsPart(w.Name) {
			continue
		}
		p := parse(cmp.Or(w.Title, w.Name))
		if w.Title != "" && p.number == 0 { // someone may have numbered the folder
			if q := parse(w.Name); q.number > 0 && q.base == p.base {
				p.number = q.number
			}
		}
		names[i] = p
		maker := strings.ToLower(w.Maker)
		if w.Term != "" {
			put(terms, "term|"+strings.ToLower(w.Term)+"|"+maker, w.Term, ByTerm, i)
		}
		if letters(p.base) >= 2 {
			// Without a circle to go by, only folders beside each other.
			by := maker
			if by == "" {
				by = "in " + w.Root + "/" + w.Parent
			}
			put(stems, "name|"+p.base+"|"+by, p.shown, ByNumbers, i)
		}
	}
	// Copies out, volumes in order.
	arrange := func(l *lot) {
		slices.SortStableFunc(l.Members, func(a, b int) int {
			x, y := max(1, names[a].number), max(1, names[b].number)
			if names[a].base != names[b].base || x == y {
				if c := cmp.Compare(works[a].Released, works[b].Released); c != 0 && works[a].Released != "" && works[b].Released != "" {
					return c
				}
			}
			if x != y {
				return cmp.Compare(x, y)
			}
			if media.NaturalLess(works[a].Name, works[b].Name) {
				return -1
			} else if media.NaturalLess(works[b].Name, works[a].Name) {
				return 1
			}
			return 0
		})
		seen := map[string]bool{}
		copied := func(i int) bool {
			number := string(rune(names[i].number))
			marks := []string{"t " + names[i].all + "|" + number}
			if works[i].Code != "" {
				marks = append(marks, "c "+works[i].Code)
			}
			if names[i].number > 0 {
				marks = append(marks, "n "+names[i].base+"|"+number)
			}
			dup := slices.ContainsFunc(marks, func(m string) bool { return seen[m] })
			for _, m := range marks {
				seen[m] = true
			}
			return dup
		}
		// The copy that is in a series is the one that counts.
		drop := map[int]bool{}
		for _, taken := range []bool{true, false} {
			for _, i := range l.Members {
				if works[i].Taken == taken && copied(i) && !taken {
					drop[i] = true
				}
			}
		}
		l.Members = slices.DeleteFunc(l.Members, func(i int) bool { return drop[i] })
	}
	makers := map[string]map[string]bool{} // of works that begin with the same words
	for i, w := range works {
		if b := names[i].base; b != "" {
			if makers[b] == nil {
				makers[b] = map[string]bool{}
			}
			makers[b][strings.ToLower(w.Maker)] = true
		}
	}
	of := map[int]*lot{} // the shop's series each folder is in
	for _, l := range terms {
		for i := range l.at {
			of[i] = l
		}
	}
	var out []Group
	for _, l := range stems {
		var into *lot
		clear := true
		for i := range l.at {
			if t := of[i]; t != nil {
				clear = clear && (into == nil || into == t)
				into = t
			}
		}
		if into != nil && !clear {
			continue // the shop knows them as different series
		}
		arrange(l)
		numbers, loose, subtitled := 0, 0, 0
		for _, i := range l.Members {
			if names[i].number > 0 {
				numbers++
			} else {
				loose++
			}
			if names[i].cut {
				subtitled++
			}
		}
		switch {
		case numbers >= 2 || numbers == 1 && loose > 0:
		case into == nil && len(l.Members) >= 2 && subtitled == len(l.Members) && works[l.Members[0]].Maker != "" && utf8.RuneCountInString(names[l.Members[0]].base) >= 4 &&
			len(makers[names[l.Members[0]].base]) == 1 && !general.MatchString(names[l.Members[0]].base):
			l.Why = ByTitles
		default:
			continue
		}
		if into == nil {
			out = append(out, l.Group)
			continue
		}
		for _, i := range l.Members { // a volume the shop did not put in
			if !into.at[i] {
				into.at[i] = true
				into.Members = append(into.Members, i)
			}
		}
	}
	for _, l := range terms {
		if arrange(l); len(l.Members) >= 2 {
			out = append(out, l.Group)
		}
	}
	rank := map[string]int{ByTerm: 0, ByNumbers: 1, ByTitles: 2}
	slices.SortFunc(out, func(a, b Group) int {
		return cmp.Or(cmp.Compare(rank[a.Why], rank[b.Why]), cmp.Compare(len(b.Members), len(a.Members)), cmp.Compare(a.Key, b.Key))
	})
	return out
}
