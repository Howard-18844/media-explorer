package hear

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// What whisper-cli 1.9.6 said about five sentences spoken at 5, 15, 25, 35 and
// 50 seconds; it had the first two in one line, and the others too early.
func TestRetime_RealPauses(t *testing.T) {
	b, err := os.ReadFile("testdata/pauses.json")
	if err != nil {
		t.Fatal(err)
	}
	said, err := os.ReadFile("testdata/pauses.log")
	if err != nil {
		t.Fatal(err)
	}
	var log spokenLog
	for len(said) > 0 { // in pieces, as from a pipe
		n := min(37, len(said))
		log.Write(said[:n])
		said = said[n:]
	}
	if len(log.all) != 10 {
		t.Fatalf("stretches %v", log.all)
	}
	var r struct {
		Transcription []struct {
			Text   string    `json:"text"`
			Tokens []rawWord `json:"tokens"`
		} `json:"transcription"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	var got []Line
	all := ""
	for _, l := range r.Transcription {
		all += l.Text
		got = append(got, retime(Line{Text: l.Text}, wordsOf(l.Tokens), log.all)...)
	}
	want := []struct {
		from, to int64
		begins   string
	}{{4980, 8900, "こんにちは"}, {14900, 19180, "駅の前"}, {24950, 28650, "雨が"}, {34970, 39050, "明日は"}, {49910, 53130, "おやすみ"}}
	if len(got) != len(want) {
		t.Fatalf("lines %+v", got)
	}
	joined := ""
	for i, w := range want {
		joined += got[i].Text
		if !strings.HasPrefix(got[i].Text, w.begins) || off(got[i].Start, w.from) > 300 || off(got[i].End, w.to) > 700 {
			t.Errorf("line %d: %+v, want %+v", i, got[i], w)
		}
	}
	if joined != all {
		t.Errorf("text changed: %q", joined)
	}
}

func off(a, b int64) int64 { return max(a-b, b-a) }

func TestRetime_Edges(t *testing.T) {
	all := []spoken{{1000, 3000, 0, 2000}, {60_000, 61_000, 2200, 3200}}
	l := Line{0, 9, "ab"}
	// Nothing to go by: as whisper said.
	if got := retime(l, nil, all); len(got) != 1 || got[0] != l {
		t.Error(got)
	}
	if got := retime(l, []word{{"ab", 0, 5}}, nil); len(got) != 1 || got[0] != l {
		t.Error(got)
	}
	// A short word on either side of the pause stays on its side.
	if got := retime(l, []word{{"ab", 1700, 1950}}, all); len(got) != 1 || got[0].End != 3000 || got[0].Start != 2700 {
		t.Error(got)
	}
	if got := retime(l, []word{{"ab", 2150, 2600}}, all); len(got) != 1 || got[0].Start != 60_000 || got[0].End != 60_400 {
		t.Error(got)
	}
	// One that ends where its stretch begins still shows.
	if got := retime(l, []word{{"ab", 2150, 2160}}, all); len(got) != 1 || got[0].End <= got[0].Start {
		t.Error(got)
	}
	// Half characters are never parted.
	half := Line{0, 9, "あ"}
	if got := retime(half, []word{{"\xe3\x81", 100, 2000}, {"\x82", 2200, 3200}}, all); len(got) != 1 || got[0].Text != "あ" {
		t.Error(got)
	}
	var w rawWord
	if err := json.Unmarshal([]byte("{\"text\":\"\\\"\xe3\x81\"}"), &w); err != nil || w.Text != "\"\xe3\x81" {
		t.Errorf("%q %v", w.Text, err)
	}
}
