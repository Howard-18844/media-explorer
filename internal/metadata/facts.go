package metadata

import (
	"database/sql"
	"encoding/json"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Ages a work can be rated for.
const (
	AgeAll   = "all"
	AgeR15   = "r15"
	AgeAdult = "r18"
)

// Facts is what DLsite says about a work besides its details. It is kept by
// code (work_facts, work_editions), not by folder.
type Facts struct {
	Age      string // AgeAll, AgeR15, AgeAdult, "" when not said
	Votes    int    // how many gave it stars
	Site     string // the shop floor that sells it ("home", "maniax", …)
	Lang     string // the language it is in, when it is one of several editions
	Root     string // the code all its editions share
	Langs    []string // every language it can be had in here: "ja", "en", "zh-hant", …
	Editions []Edition
	Media    Media // its pictures and sample videos
}

// Edition is one language edition of a work.
type Edition struct{ Code, Lang, Label string }

var (
	siteRe   = regexp.MustCompile(`^[a-z]{2,20}$`)
	worknoRe = regexp.MustCompile(`^[A-Z]{2}\d{6,8}$`)
)

// facts reads them from DLsite's answer. Whatever is missing or has another
// form than expected is left out: it never costs the work its details.
func (p dlProduct) facts() *Facts {
	f := &Facts{Age: p.age(), Lang: p.Translation.Lang, Langs: p.langs(), Media: p.media()}
	if siteRe.MatchString(p.Site) {
		f.Site = p.Site
	}
	_, f.Votes = p.votes()
	for _, e := range p.Editions {
		if worknoRe.MatchString(e.Workno) {
			f.Editions = append(f.Editions, Edition{e.Workno, e.Lang, e.Label})
			if e.Workno == p.Workno {
				f.Lang = e.Lang
			}
		}
	}
	// A translation by somebody else is sold under a code of its own that the
	// list does not have, but it names the original.
	switch orig := p.Translation.Original; {
	case worknoRe.MatchString(orig):
		f.Root = orig
	case len(f.Editions) > 0:
		f.Root = f.Editions[0].Code
	default:
		f.Root = p.Workno
	}
	return f
}

// dlLangs are DLsite's language codes, as found among a work's options and in
// its translation info, and how the search names them.
var dlLangs = map[string]string{"JPN": "ja", "ENG": "en", "CHI": "zh", "CHI_HANT": "zh-hant", "CHI_HANS": "zh-hans", "KO_KR": "ko",
	"SPA": "es", "GER": "de", "FRE": "fr", "IND": "id", "ITA": "it", "POR": "pt", "SWE": "sv", "THA": "th", "VIE": "vi"}

// langs are the languages of this edition: a translated one names its own;
// the options list it too.
func (p dlProduct) langs() (out []string) {
	for _, code := range append([]string{p.Translation.Lang}, strings.Split(strings.Trim(string(p.Options), `"`), "#")...) {
		if l := dlLangs[code]; l != "" && !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	return out
}

func (p dlProduct) age() string {
	switch strings.Trim(string(p.AgeCategory), `"`) {
	case "1":
		return AgeAll
	case "2":
		return AgeR15
	case "3":
		return AgeAdult
	}
	return ""
}

// votes is the average of the stars given, to two digits, and their number;
// rate_average_star is rounded to half a star. (0, 0) when not said.
func (p dlProduct) votes() (average float64, n int) {
	var by map[string]int
	if json.Unmarshal(p.Votes, &by) != nil {
		return 0, 0
	}
	sum := 0
	for k, c := range by {
		stars, err := strconv.Atoi(k)
		if err != nil || stars < 1 || stars > 5 || c < 0 {
			return 0, 0
		}
		sum += stars * c
		n += c
	}
	if n == 0 {
		return 0, 0
	}
	return math.Round(float64(sum)/float64(n)*100) / 100, n
}

// storeFacts keeps them for code. A name DLsite once gave an edition stays
// when a later answer has none.
func storeFacts(tx *sql.Tx, code string, f *Facts) error {
	langs := ""
	if len(f.Langs) > 0 {
		langs = "," + strings.Join(f.Langs, ",") + "," // so that one is found whole
	}
	if _, err := tx.Exec(`INSERT INTO work_facts(code, age, votes, site, lang, root, langs) VALUES(?,?,?,?,?,?,?)
		ON CONFLICT(code) DO UPDATE SET age=excluded.age, votes=excluded.votes, site=excluded.site, lang=excluded.lang, root=excluded.root, langs=excluded.langs`,
		code, f.Age, f.Votes, f.Site, f.Lang, f.Root, langs); err != nil {
		return err
	}
	if len(f.Media.Pictures) > 0 {
		if err := StoreMedia(tx, code, f.Media); err != nil {
			return err
		}
	}
	list, listed := f.Editions, false
	for _, e := range list {
		listed = listed || e.Code == code
	}
	if !listed && (len(list) > 0 || f.Root != code) {
		list = append(list[:len(list):len(list)], Edition{Code: code, Lang: f.Lang})
	}
	if len(list) == 0 {
		return nil
	}
	// What is known under another root is the same group: an answer for one
	// edition may name the original where another's only has the list.
	codes := []string{f.Root}
	for _, e := range list {
		codes = append(codes, e.Code)
	}
	b, err := json.Marshal(codes)
	if err != nil {
		return err
	}
	const others = `root<>? AND root IN (SELECT root FROM work_editions WHERE code IN (SELECT value FROM json_each(?)))`
	if _, err := tx.Exec(`INSERT OR IGNORE INTO work_editions(root, code, lang, label, pos)
		SELECT ?, code, lang, label, pos FROM work_editions WHERE `+others, f.Root, f.Root, string(b)); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM work_editions WHERE `+others, f.Root, string(b)); err != nil {
		return err
	}
	for i, e := range list {
		if _, err := tx.Exec(`INSERT INTO work_editions(root, code, lang, label, pos) VALUES(?,?,?,?,?)
			ON CONFLICT(root, code) DO UPDATE SET lang=iif(excluded.lang<>'', excluded.lang, lang),
				label=iif(excluded.label<>'', excluded.label, label), pos=excluded.pos`,
			f.Root, e.Code, e.Lang, e.Label, i); err != nil {
			return err
		}
	}
	return nil
}

// Shelved reports whether a path (its root's name first) lies inside a folder
// named with one of words ("ASMR", "JAV 2"), or is named after a DLsite work.
// It is what is known of a work before its details are found.
func Shelved(path string, words []string) bool {
	parts := strings.Split(path, "/")
	for i, p := range parts {
		if (i < len(parts)-1 && holds(p, words)) || ASMRCode(p) != "" {
			return true
		}
	}
	return false
}
