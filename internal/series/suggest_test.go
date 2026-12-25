package series

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// Works are "circle: title"; all lie in one folder.
func found(list ...string) []string {
	var works []Work
	for i, s := range list {
		maker, title, _ := strings.Cut(s, ": ")
		title, term, _ := strings.Cut(title, " =>")
		w := Work{Root: "m", Parent: "ASMR", Name: title, Maker: maker, Term: term}
		if maker != "" {
			w.Title, w.Code, w.Name = title, fmt.Sprintf("RJ%06d", i), fmt.Sprintf("RJ%06d %s", i, title)
		}
		works = append(works, w)
	}
	out := []string{}
	for _, g := range Suggest(works) {
		s := g.Why + " " + g.Name + ":"
		for _, i := range g.Members {
			s += fmt.Sprint(" ", i)
		}
		out = append(out, s)
	}
	slices.Sort(out)
	return out
}

func TestSuggest(t *testing.T) {
	for _, c := range []struct {
		name string
		list []string
		want []string
	}{
		{"numbers", []string{"A: 森の耳かき屋さん2 ～雨の日～", "A: 別の作品", "A: 森の耳かき屋さん", "A: 森の耳かき屋さん3"}, []string{"numbers 森の耳かき屋さん: 2 0 3"}},
		{"markers", []string{"A: Rain Cafe Vol.2【KU100】", "A: 【バイノーラル】Rain Cafe Vol.1", "A: Rain Cafe Vol.10"}, []string{"numbers Rain Cafe: 1 0 2"}},
		{"numbers in brackets", []string{"A: 耳かき屋【第1話】", "A: 耳かき屋【第2話】", "A: Rain Cafe (Vol.2)", "A: Rain Cafe (Vol.1)"}, []string{"numbers Rain Cafe: 3 2", "numbers 耳かき屋: 0 1"}},
		{"general words", []string{"A: ASMR｜耳かき", "A: ASMR｜添い寝", "B: 眠れる物語 ～朝～", "B: 眠れる物語 ～夜～", "C: 眠れる物語 ～昼～"}, nil},
		{"kanji", []string{"A: 夜の図書館 第二夜", "A: 夜の図書館 第一夜"}, []string{"numbers 夜の図書館: 1 0"}},
		{"parts", []string{"A: 夏の旅（前編）", "A: 夏の旅（後編）"}, []string{"numbers 夏の旅: 0 1"}},
		{"copies", []string{"A: 夏の旅", "A: 夏の旅 (2)"}, nil},
		{"roman", []string{"A: 星の宿 Ⅱ", "A: 星の宿 Ⅰ"}, []string{"numbers 星の宿: 1 0"}},
		{"other circle", []string{"A: 森の宿 1", "B: 森の宿 2"}, nil},
		{"the same volume twice", []string{"A: 森の宿 2", "A: 森の宿 2 【簡体中文版】"}, nil},
		{"subtitles", []string{"A: 眠りの喫茶店 ～朝～", "A: 眠りの喫茶店 ～夜～"}, []string{"titles 眠りの喫茶店: 0 1"}},
		{"short words with subtitles", []string{"A: 耳かき ～朝～", "A: 耳かき ～夜～"}, nil},
		{"the shop's series", []string{"A: 朝の話 =>旅", "A: 夜の話 =>旅", "A: 夜の話 2", "B: 海 =>旅"}, []string{"term 旅: 0 1 2"}},
		{"no circle known", []string{": Show Season", ": Trip 1", ": Trip 2", ": Trip 3 sample"}, []string{"numbers Trip: 1 2 3"}},
		{"products are not numbers", []string{": SSIS-123", ": SSIS-124", ": ABC-001 x", ": RJ01234567", ": RJ01234568"}, nil},
		{"formats and years", []string{": Film 1080p", ": Film 2160p", ": Trip 2021", ": Trip 2022"}, nil},
		{"parts of one", []string{": Disc 1", ": Disc 2", ": MP3", ": WAV"}, nil},
	} {
		got := found(c.list...)
		if !slices.Equal(got, slices.Concat([]string{}, c.want)) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// Of two copies the one that is in a series already stands for the volume.
func TestSuggest_TakenCopy(t *testing.T) {
	w := func(name string, taken bool) Work {
		return Work{Root: "m", Parent: "ASMR", Name: name, Title: name, Maker: "A", Taken: taken}
	}
	got := Suggest([]Work{w("森の宿 1", false), w("森の宿 1", true), w("森の宿 2", true), w("森の宿 3", false)})
	if len(got) != 1 || !slices.Equal(got[0].Members, []int{1, 2, 3}) {
		t.Fatalf("%+v", got)
	}
}

func TestSuggest_Large(t *testing.T) {
	var works []Work
	for i := range 20_000 {
		works = append(works, Work{Root: "m", Parent: "ASMR", Name: fmt.Sprintf("RJ%08d", i), Title: fmt.Sprintf("【バイノーラル】作品の題名%c %d ～副題～", rune('あ'+i%80), i%7), Maker: fmt.Sprint("c", i%900)})
	}
	began := time.Now()
	n := len(Suggest(works))
	t.Log(n, time.Since(began))
	if time.Since(began) > 3*time.Second {
		t.Fatal("too slow", time.Since(began))
	}
}
