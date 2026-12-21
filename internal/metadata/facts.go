package metadata

import (
	"database/sql"
	"encoding/json"
	"strings"
)

// Ages a work can be rated for.
const (
	AgeAll   = "all"
	AgeR15   = "r15"
	AgeAdult = "adult"
)

// Facts is what filters and SFW mode go by, besides the tags.
type Facts struct {
	Age   string   // AgeAll, AgeR15, AgeAdult or "" (unknown)
	Langs []string // "ja", "en", "zh-hant", "zh-hans", "ko", …
}

// dlLangs are DLsite's language codes, as found among a work's options
// ("SND#JPN#DLP#REV#TRI") and in its translation info.
var dlLangs = map[string]string{"JPN": "ja", "ENG": "en", "CHI": "zh", "CHI_HANT": "zh-hant", "CHI_HANS": "zh-hans", "KO_KR": "ko",
	"SPA": "es", "GER": "de", "FRE": "fr", "IND": "id", "ITA": "it", "POR": "pt", "SWE": "sv", "THA": "th", "VIE": "vi"}

// dlFacts reads the facts from the answer of product.json. It is read apart
// from the rest of the work: a field that looks different one day costs only
// this fact, never the lookup.
func dlFacts(answer []byte) Facts {
	var list []map[string]json.RawMessage
	if json.Unmarshal(answer, &list) != nil || len(list) == 0 {
		return Facts{}
	}
	p := list[0]
	text := func(raw json.RawMessage) string { return strings.Trim(string(raw), `"`) } // a number or a string
	var f Facts
	switch text(p["age_category"]) {
	case "1":
		f.Age = AgeAll
	case "2":
		f.Age = AgeR15
	case "3":
		f.Age = AgeAdult
	}
	add := func(code string) {
		l := dlLangs[code]
		if l == "" {
			return
		}
		for _, have := range f.Langs {
			if have == l {
				return
			}
		}
		f.Langs = append(f.Langs, l)
	}
	// A translated edition names its language; the options also list it.
	var tr struct {
		Lang *string `json:"lang"`
	}
	if json.Unmarshal(p["translation_info"], &tr) == nil && tr.Lang != nil {
		add(*tr.Lang)
	}
	for _, o := range strings.Split(text(p["options"]), "#") {
		add(o)
	}
	return f
}

// saveFacts keeps the facts of a work. One found earlier than facts were kept
// has none: what is known already then stays.
func saveFacts(tx *sql.Tx, w Work) error {
	if w.Code == "" || (w.Facts.Age == "" && len(w.Facts.Langs) == 0) {
		return nil
	}
	langs := ""
	if len(w.Facts.Langs) > 0 {
		langs = "," + strings.Join(w.Facts.Langs, ",") + ","
	}
	_, err := tx.Exec(`INSERT INTO work_facts(code, age, langs) VALUES(?,?,?) ON CONFLICT(code) DO UPDATE SET
		age=CASE excluded.age WHEN '' THEN age ELSE excluded.age END, langs=CASE excluded.langs WHEN '' THEN langs ELSE excluded.langs END`,
		w.Code, w.Facts.Age, langs)
	return err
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
