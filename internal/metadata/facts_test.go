package metadata

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
)

func product(t *testing.T, s string) dlProduct {
	t.Helper()
	var p dlProduct
	if err := json.Unmarshal([]byte(s), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

const editionList = `[{"workno":"RJ01000001","label":"日本語","lang":"JPN","display_order":1},
	{"workno":"RJ01000002","label":"簡体中文","lang":"CHI_HANS","display_order":5},{"workno":"RJ01000003","label":"繁体中文","lang":"CHI_HANT","display_order":7}]`

func TestFacts_FromAnswer(t *testing.T) {
	p := product(t, `{"workno":"RJ01000003","age_category":3,"rate_count_detail":{"5":59,"4":19,"3":3,"2":2,"1":2},"rate_average_star":50,
		"site_id":"maniax","language_editions":`+editionList+`,"translation_info":{"lang":"CHI_HANT","original_workno":"RJ01000001"}}`)
	f := p.facts()
	if f.Age != "r18" || f.Votes != 85 || f.Site != "maniax" || f.Lang != "CHI_HANT" || f.Root != "RJ01000001" || len(f.Editions) != 3 {
		t.Errorf("facts %+v", f)
	}
	if a, _ := p.votes(); a != 4.54 {
		t.Errorf("average %v", a)
	}
	// Forms nobody expects are left out, and cost nothing else.
	for _, s := range []string{
		`{"workno":"RJ01000009","age_category":null,"rate_count_detail":[],"site_id":"../x","language_editions":[],"translation_info":{"lang":null,"original_workno":null}}`,
		`{"workno":"RJ01000009","age_category":"x","rate_count_detail":{"many":3}}`,
		`{"workno":"RJ01000009","rate_count_detail":null}`,
	} {
		if f := product(t, s).facts(); !reflect.DeepEqual(f, &Facts{Root: "RJ01000009"}) {
			t.Errorf("%s: %+v", s, f)
		}
	}
	// Editions the circle sells itself name no original: the first one counts.
	if f := product(t, `{"workno":"RJ01000002","language_editions":`+editionList+`}`).facts(); f.Root != "RJ01000001" || f.Lang != "CHI_HANS" {
		t.Errorf("without an original: %+v", f)
	}
}

func TestStore_KeepsFactsByCode(t *testing.T) {
	s, _ := newService(t)
	// Sold by a translator under a code of its own, which the list lacks.
	w := Work{Source: "dlsite", Code: "RJ01000004", Title: "x", Facts: &Facts{Age: "all", Votes: 7, Lang: "CHI_HANT", Root: "RJ01000001",
		Editions: []Edition{{"RJ01000001", "JPN", "日本語"}, {"RJ01000003", "CHI_HANT", "繁体中文"}}}}
	if err := s.save("m", "a", w, "ok", false); err != nil {
		t.Fatal(err)
	}
	// A second folder with the same work is filled from the first: that copy
	// knows no facts and must not take them away.
	known, err := s.known("RJ01000004")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.save("m", "b", known, "ok", false); err != nil {
		t.Fatal(err)
	}
	var votes, editions int
	var lang string
	s.DB.QueryRow(`SELECT votes FROM work_facts WHERE code='RJ01000004'`).Scan(&votes)
	s.DB.QueryRow(`SELECT COUNT(*) FROM work_editions WHERE root='RJ01000001'`).Scan(&editions)
	s.DB.QueryRow(`SELECT lang FROM work_editions WHERE code='RJ01000004'`).Scan(&lang)
	if votes != 7 || editions != 3 || lang != "CHI_HANT" {
		t.Errorf("votes %d, editions %d, lang %q", votes, editions, lang)
	}
}

// One edition's answer names the original, another's only has the list, and
// its first is not the original: still one group.
func TestStore_EditionsStayOneGroup(t *testing.T) {
	s, _ := newService(t)
	list := []Edition{{"RJ01000001", "JPN", ""}, {"RJ01000002", "ENG", ""}}
	for i, f := range []Facts{{Root: "RJ01000001", Editions: list}, {Root: "RJ01000002", Editions: list}, {Root: "RJ01000002", Lang: "KO_KR"}} {
		code := []string{"RJ01000002", "RJ01000001", "RJ01000003"}[i]
		if err := s.save("m", code, Work{Source: "dlsite", Code: code, Facts: &f}, "ok", false); err != nil {
			t.Fatal(err)
		}
	}
	var rows, roots int
	s.DB.QueryRow(`SELECT COUNT(*), COUNT(DISTINCT root) FROM work_editions`).Scan(&rows, &roots)
	if rows != 3 || roots != 1 {
		t.Errorf("%d editions under %d roots", rows, roots)
	}
}

// Works looked up before facts were kept are asked for once more, once.
func TestPass_FillsInFacts(t *testing.T) {
	s, web := newService(t)
	s.add(t, "dir", "ASMR", "ASMR/RJ01394299")
	s.add(t, "audio", "ASMR/RJ01394299/1.mp3")
	if _, err := s.DB.Exec(`INSERT INTO works(root, rel, state, source, code, title, checked_at, details) VALUES('m','ASMR/RJ01394299','ok','dlsite','RJ01394299','old',1,2)`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := s.pass(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	var root string
	if err := s.DB.QueryRow(`SELECT root FROM work_facts WHERE code='RJ01394299'`).Scan(&root); err != nil || root != "RJ01394299" {
		t.Errorf("root %q, %v", root, err)
	}
	if len(web.calls) != 2 { // in Japanese and in English
		t.Errorf("asked %v", web.calls)
	}
}

func TestFacts_Langs(t *testing.T) {
	for in, want := range map[string][]string{
		// As DLsite answers for a Japanese work and for a translated edition.
		`{"options":"SND#JPN#DLP#REV#TRI","translation_info":{"lang":null}}`:           {"ja"},
		`{"options":"SND#TRI#DLP#CHI_HANT","translation_info":{"lang":"CHI_HANT"}}`: {"zh-hant"},
		`{"options":"JPN#ENG"}`: {"ja", "en"},
		`{"options":[]}`:        nil,
		`{}`:                    nil,
	} {
		if got := product(t, in).facts().Langs; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v", in, got)
		}
	}
}

func TestShelved(t *testing.T) {
	words := []string{"asmr", "jav"}
	for p, want := range map[string]bool{
		"media/ASMR": false, "media/ASMR/x": true, "JAV 2/a.mp4": true, "media/Java/a.mp4": false,
		"media/【ASMR】title/a.mp3": false, "media/RJ01394299": true, "media/Films/a.mkv": false,
	} {
		if Shelved(p, words) != want {
			t.Errorf("%s: want %v", p, want)
		}
	}
}
