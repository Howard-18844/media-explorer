package subs

import (
	"path"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/width"

	"github.com/davidho/media-explorer/internal/fold"
	"github.com/davidho/media-explorer/internal/metadata"
)

// Why a file may belong to a track, in the words the page shows.
const (
	SameName    = "Same name"
	SimilarName = "Similar name"
	SameNumber  = "Same number"
	SameWork    = "Same work"
	LengthFits  = "Length fits"
)

const (
	// Likely is the score from which a file is proposed.
	Likely = 50
	// Sure is the score from which it is taken for a whole work at once.
	Sure = 75
)

// Match is how well a file fits.
type Match struct {
	Score int
	Why   []string
}

func (m *Match) add(n int, why string) {
	m.Score += n
	if why != "" {
		m.Why = append(m.Why, why)
	}
}

var (
	mediaExt = regexp.MustCompile(`(?i)\.(wav|mp3|flac|m4a|mp4|mkv|webm|avi|mov|m4v|ts)$`)
	workRe   = regexp.MustCompile(`(?i)[rbv][je]\d{6,8}`)
	saidNum  = regexp.MustCompile(`(?:track|トラック|tr|episode|ep|第|#|no\.?)[\s_.-]*0*(\d{1,4})`)
	leadNum  = regexp.MustCompile(`^[\s\[(【_.-]*0*(\d{1,3})(?:\D|$)`)
	oneNum   = regexp.MustCompile(`^\D*?0*(\d{1,3})\D*$`)
	zeros    = regexp.MustCompile(`(^|\D)0+(\d)`)
)

// stem is a file's name without its extensions ("01.wav.vtt" is 01), written
// one way.
func stem(name string) string {
	s := strings.TrimSuffix(name, path.Ext(name))
	s = mediaExt.ReplaceAllString(s, "")
	s = strings.ToLower(width.Fold.String(s))
	return strings.TrimSpace(workRe.ReplaceAllString(s, ""))
}

// number is the number of a track by its name, "" when there is none.
func number(stem string) string {
	for _, re := range []*regexp.Regexp{saidNum, leadNum, oneNum} {
		if m := re.FindStringSubmatch(stem); m != nil {
			return m[1]
		}
	}
	return ""
}

// bare keeps the letters and digits only; letters counts those that say more
// than a number.
func bare(stem string) (s string, letters int) {
	s = zeros.ReplaceAllString(stem, "$1$2")
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsLetter(r), r == 'ー':
			letters++
			return r
		case unicode.IsDigit(r):
			return r
		}
		return -1
	}, fold.String(s))
	return s, letters
}

// alike is how many pairs of neighbouring letters two names share, 0 to 1.
func alike(a, b string) float64 {
	pairs := func(s string) map[[2]rune]int {
		m := map[[2]rune]int{}
		r := []rune(s)
		for i := 0; i+1 < len(r); i++ {
			m[[2]rune{r[i], r[i+1]}]++
		}
		return m
	}
	pa, pb := pairs(a), pairs(b)
	na, nb, both := 0, 0, 0
	for k, n := range pa {
		na += n
		both += min(n, pb[k])
	}
	for _, n := range pb {
		nb += n
	}
	if na+nb == 0 {
		return 0
	}
	return 2 * float64(both) / float64(na+nb)
}

// Rate compares the name of a subtitle file with that of a track. sameWork:
// both are in the same work's folder, or in folders of the same code.
func Rate(track, file string, sameWork bool) Match {
	var m Match
	ts, fs := stem(track), stem(file)
	tb, tl := bare(ts)
	fb, fl := bare(fs)
	telling := tl >= 3 && fl >= 3 // "01" or "ep 2" fits a file of any work
	switch sim := alike(tb, fb); {
	case tb != "" && tb == fb && telling:
		m.add(70, SameName)
	case tb != "" && tb == fb && sameWork:
		m.add(45, SameName)
	case telling && (strings.Contains(tb, fb) || strings.Contains(fb, tb)):
		m.add(45, SimilarName)
	case telling && sim >= 0.5:
		m.add(int(45*sim), SimilarName)
	case !sameWork:
		return Match{}
	}
	if a, b := number(ts), number(fs); a != "" && b != "" {
		if a == b {
			m.add(25, SameNumber)
		} else {
			m.add(-60, "")
		}
	}
	if sameWork {
		m.add(15, SameWork)
	}
	return m
}

// Fit adds what the times in the file say about a track of ms.
func (m *Match) Fit(last, ms int64) {
	switch {
	case last <= 0 || ms <= 0:
	case last > ms+ms/50+3000:
		m.add(-50, "") // it goes on after the track has ended
	case last >= ms*6/10:
		m.add(20, LengthFits)
	}
}

// CodeIn is the work's code nearest to a file, from its folders ("" for none).
func CodeIn(rel string) string {
	for p := rel; p != "." && p != "/" && p != ""; p = path.Dir(p) {
		if c := metadata.ASMRCode(path.Base(p)); c != "" {
			return c
		}
	}
	return ""
}
