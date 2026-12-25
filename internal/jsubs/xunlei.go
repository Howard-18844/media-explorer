package jsubs

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Xunlei, a Chinese player, has a shelf of subtitles its users put there. Most
// of the Chinese ones for JAV are written by people. It has no documented door;
// the one its own player uses needs no account.

const (
	xunleiBase  = "https://api-shoulei-ssl.xunlei.com"
	xunleiFiles = "subtitle.v.geilijiasu.com"
	xunleiTries = 6 // files read for one video
)

type xunleiFile struct {
	CID      string   `json:"cid"`
	URL      string   `json:"url"`
	Ext      string   `json:"ext"`
	Name     string   `json:"name"`
	Duration int64    `json:"duration"` // ms, of its last line; 0 or absurd: not known
	Langs    []string `json:"languages"`
}

// xunlei is the best Chinese subtitles there for a code. good: people wrote
// them; when all that fit look made by machine, the best of those comes back.
func (s *Site) xunlei(ctx context.Context, code string, durationMs int64) (best File, good bool, err error) {
	is := named(code)
	if is == nil {
		return File{}, false, ErrNone
	}
	base := s.Xunlei
	if base == "" {
		base = xunleiBase
	}
	at, err := url.Parse(base + "/oracle/subtitle?name=" + url.QueryEscape(code))
	if err != nil {
		return File{}, false, ErrRefused
	}
	b, err := s.get(ctx, at, maxPage)
	if errors.Is(err, errOdd) {
		err = ErrRefused
	}
	if err != nil {
		return File{}, false, err
	}
	var in struct {
		Code *int         `json:"code"`
		Data []xunleiFile `json:"data"`
	}
	if json.Unmarshal(b, &in) != nil || in.Code == nil || *in.Code != 0 { // some other page in its place
		return File{}, false, ErrRefused
	}
	type offer struct {
		f    xunleiFile
		u    *url.URL
		same int // how many were put there with this timing: the usual release
	}
	var offers []offer
	seen := map[string]bool{}
	for _, f := range in.Data {
		u, err := url.Parse(f.URL)
		if err != nil || !(u.Scheme == "https" && u.Host == xunleiFiles || u.Host == at.Host && u.Scheme == at.Scheme) {
			continue
		}
		f.Ext = strings.ToLower(f.Ext)
		if !is.MatchString(f.Name) || f.Ext != "srt" && f.Ext != "ass" && f.Ext != "ssa" || seen[f.URL] {
			continue
		}
		seen[f.URL] = true
		if f.Duration < 0 || f.Duration > 24*3600_000 {
			f.Duration = 0
		}
		if f.Duration > 0 && !lasts(f.Duration, durationMs) {
			continue
		}
		offers = append(offers, offer{f: f, u: u})
	}
	for i := range offers {
		for _, o := range offers {
			if d := offers[i].f.Duration - o.f.Duration; o.f.Duration > 0 && d > -2000 && d < 2000 {
				offers[i].same++
			}
		}
	}
	// One that says it was translated by machine is read last.
	rank := func(o offer) int {
		n := 0
		if machineName.MatchString(o.f.Name) {
			n += 8
		}
		if o.f.Duration == 0 {
			n += 4
		}
		if durationMs > 0 && o.f.Duration > durationMs+3000 { // of a release that starts later
			n += 2
		}
		if !slices.Contains(o.f.Langs, "繁体") {
			n++
		}
		return n
	}
	slices.SortStableFunc(offers, func(a, b offer) int {
		if d := rank(a) - rank(b); d != 0 {
			return d
		}
		return b.same - a.same
	})
	// Copies with the timing of one that was read are most likely that one again,
	// so one of each language and timing comes first.
	type kind struct {
		trad bool
		at   int64
	}
	var first, rest []offer
	had := map[kind]bool{}
	for _, o := range offers {
		k := kind{slices.Contains(o.f.Langs, "繁体"), o.f.Duration / 1000}
		if had[k] {
			rest = append(rest, o)
		} else {
			had[k] = true
			first = append(first, o)
		}
	}
	offers = append(first, rest...)
	simp, lost := File{}, 0
	for _, o := range offers[:min(len(offers), xunleiTries)] {
		b, err := s.get(ctx, o.u, maxFile)
		if errors.Is(err, errOdd) {
			continue
		}
		if err != nil {
			if ctx.Err() != nil {
				return File{}, false, err
			}
			if lost++; lost == 2 { // one may be gone, two are the site
				break
			}
			continue
		}
		if s.Text != nil {
			b = s.Text(b)
		}
		text := string(b)
		lang := chinese(text)
		if lang == "" || !fits(text, durationMs) {
			continue
		}
		f := File{Lang: lang, Format: "srt", Body: b}
		if strings.Contains(text, "[Events]") {
			f.Format = "ass"
		}
		switch {
		case byMachine(text):
			f.Poor = true
			if best.Body == nil {
				best = f
			}
		case lang == "zh-TW":
			return f, true, nil
		case simp.Body == nil:
			simp = f // a Traditional one may follow
		}
		if simp.Body != nil && !slices.ContainsFunc(offers, func(o offer) bool { return slices.Contains(o.f.Langs, "繁体") }) {
			break
		}
	}
	if simp.Body != nil {
		return simp, true, nil
	}
	if best.Body == nil {
		if lost > 1 {
			return File{}, false, ErrRefused
		}
		return File{}, false, ErrNone
	}
	return best, false, nil
}

var (
	machineName = regexp.MustCompile(`(?i)-zh-(?:cn|tw)\b|\[en\]|whisper|机翻|機翻|机器翻译|機器翻譯|\bAI\b|AI字幕`)
	assRe       = regexp.MustCompile(`(?m)^Dialogue:[^,\n]*,[^,\n]*,\s*(\d{1,2}):(\d\d):(\d\d)[,.](\d{1,3})\s*,(?:[^,\n]*,){6}(.*)$`)
	markRe      = regexp.MustCompile(`\{[^}]*\}|<[^>]*>`)
	blankRe     = regexp.MustCompile(`\r?\n[ \t]*\r?\n`)
)

// said are the words of a subtitle text, one for each time they show.
func said(text string) (out []string) {
	add := func(s string) {
		if s = strings.TrimSpace(markRe.ReplaceAllString(s, "")); s != "" {
			out = append(out, s)
		}
	}
	if strings.Contains(text, "[Events]") {
		for _, m := range assRe.FindAllStringSubmatch(text, -1) {
			add(m[5])
		}
		return out
	}
	for _, block := range blankRe.Split(text, -1) {
		if at := timeRe.FindStringIndex(block); at != nil {
			add(block[at[1]:])
		}
	}
	return out
}

// byMachine: people who write Chinese subtitles end no line with a full stop,
// programs that translate do.
func byMachine(text string) bool {
	all, stops := said(text), 0
	for _, l := range all {
		if r, _ := utf8.DecodeLastRuneInString(l); r == '。' || r == '，' || r == '、' {
			stops++
		}
	}
	return stops*4 > len(all)
}

const (
	onlySimp = "们这说对吗来时个为过还没么给让会样经现觉边长东车门问间难欢爱妈听见开关后点当实"
	onlyTrad = "們這說對嗎來時個為過還沒麼給讓會樣經現覺邊長東車門問間難歡愛媽聽見開關後點當實"
)

// chinese tells which Chinese a text is in; "" when it is something else.
func chinese(text string) string {
	han, other, simp, trad := 0, 0, 0, 0
	for _, l := range said(text) {
		for _, r := range l {
			switch {
			case r == utf8.RuneError || unicode.In(r, unicode.Hiragana, unicode.Katakana, unicode.Thai, unicode.Hangul):
				other++
			case unicode.Is(unicode.Han, r):
				han++
				if strings.ContainsRune(onlySimp, r) {
					simp++
				} else if strings.ContainsRune(onlyTrad, r) {
					trad++
				}
			case unicode.IsLetter(r):
				other++
			}
		}
	}
	switch {
	case han < 50 || other*3 > han || simp+trad == 0:
		return ""
	case trad >= simp:
		return "zh-TW"
	}
	return "zh-CN"
}

// lasts reports whether subtitles whose last line ends at end are of a video
// this long: those of one part of it, or of a longer cut, are out of step.
func lasts(end, durationMs int64) bool {
	return durationMs <= 0 || end <= durationMs+60_000 && end >= durationMs*7/10
}
