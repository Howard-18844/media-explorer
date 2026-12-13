package fold

import (
	"testing"
	"unicode/utf8"
)

func TestString_OneForm(t *testing.T) {
	for _, same := range [][]string{
		{"语言学习", "語言學習"},
		{"奴隶", "奴隸", "奴隷"},
		{"劳动", "勞動", "労働"},
		{"传说", "傳說", "伝説"},
		{"图书馆", "圖書館", "図書館"},
		{"樱花", "櫻花", "桜花"},
		{"头发", "頭髮", "頭髪"},
		{"奥泽", "奧澤", "奥沢"},
		{"广岛", "廣島", "広島"},
		{"气", "氣", "気"},
	} {
		want := String(same[0])
		for _, s := range same[1:] {
			if got := String(s); got != want {
				t.Errorf("%s: %s, want %s as for %s", s, got, want, same[0])
			}
		}
	}
	for _, s := range []string{"Plain name 01.mp3", "ひらがなカタカナ", "", "\xff broken"} {
		if got := String(s); utf8.ValidString(s) && got != s {
			t.Errorf("%q became %q", s, got)
		}
	}
	for r, f := range to {
		if g, ok := to[f]; ok {
			t.Errorf("%c goes to %c, which goes on to %c", r, f, g)
		}
	}
}
