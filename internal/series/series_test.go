package series

import (
	"strings"
	"testing"
)

// Names are split by "|". A "-" before a name: not an item or work.
func folders(list string) []Folder {
	var out []Folder
	for _, n := range strings.Split(list, "|") {
		name, plain := strings.CutPrefix(n, "-")
		out = append(out, Folder{Name: name, Item: !plain})
	}
	return out
}

func TestDetect(t *testing.T) {
	for _, c := range []struct {
		list string
		want bool
	}{
		{"第1話 出会い|第2話 雨|第3話 海", true},
		{"第一夜|第二夜", true},
		{"vol.1|vol.2", true},
		{"Show #3|Show #4", true},
		{"01 Start|02 End|-特典", true},
		{"Story Ⅰ|Story Ⅱ", true},
		{"物語 上|物語 下", true},
		{"物語（前編）|物語（後編）", true},
		{"夏の日 1|夏の日 2 ～海～|夏の日 3", true},
		{"ep１|ep２", true},
		{"1|2|3|4|random", true},

		{"MP3|WAV", false},
		{"mp3_320|wav_48kHz_24bit", false},
		{"Disc 1|Disc 2", false},
		{"CD1|CD2|おまけ", false},
		{"SEあり|SEなし", false},
		{"本編|特典", false},
		{"-vol.1|-vol.2", false},                    // not items
		{"RJ01234567|RJ07654321", false},            // codes are no numbers
		{"RJ123456 耳かき|RJ234567 添い寝", false},        // a circle's folder
		{"2022|2023", false},                        // years
		{"Film 1080p|Show 720p", false},             // formats
		{"上司の話|地下室の話", false},                       // 上 and 下 inside words
		{"Alien 3|Blade Runner 2049|Room 8", false}, // no shared words
		{"vol.1 MP3版|vol.1 WAV版", false},            // one episode twice
		{"vol.1|alpha|beta|gamma", false},           // too few numbered
		{"vol.1", false},                            // one folder
	} {
		if got := Detect(folders(c.list)); got != c.want {
			t.Errorf("%q: got %v", c.list, got)
		}
	}
	term := []Folder{{Name: "Morning", Term: "Days"}, {Name: "Night", Term: "Days"}}
	if !Detect(term) {
		t.Error("one series term: not detected")
	}
}

func TestEpisodesOrder(t *testing.T) {
	f := folders("Extra story|第10話|第2話|特典|第1話")
	var got []string
	for _, e := range Episodes(f) {
		got = append(got, f[e.Index].Name)
	}
	if s := strings.Join(got, "|"); s != "第1話|第2話|第10話|Extra story" {
		t.Error(s)
	}
}
