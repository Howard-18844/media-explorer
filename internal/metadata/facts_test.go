package metadata

import (
	"reflect"
	"testing"
)

func TestDLFacts(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want Facts
	}{
		// As DLsite answers for a Japanese work and for a translated edition.
		{`[{"age_category":1,"options":"SND#JPN#DLP#REV#TRI","translation_info":{"lang":null}}]`, Facts{AgeAll, []string{"ja"}}},
		{`[{"age_category":3,"options":"SND#TRI#DLP#CHI_HANT","translation_info":{"lang":"CHI_HANT"}}]`, Facts{AgeAdult, []string{"zh-hant"}}},
		{`[{"age_category":"2","options":"JPN#ENG"}]`, Facts{AgeR15, []string{"ja", "en"}}},
		{`[{"age_category":{},"options":[],"translation_info":[]}]`, Facts{}},
		{`[]`, Facts{}},
		{`{"x":1}`, Facts{}},
	} {
		if got := dlFacts([]byte(tc.in)); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %+v", tc.in, got)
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
