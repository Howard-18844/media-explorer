package api

import (
	"testing"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
)

func enc(t *testing.T, e encoding.Encoding, s string) []byte {
	t.Helper()
	b, err := e.NewEncoder().Bytes([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestToUTF8Guesses(t *testing.T) {
	t.Setenv("ME_SUB_CHARSET", "")
	srt := "1\n00:00:01,000 --> 00:00:02,000\n"
	cases := []struct {
		name string
		e    encoding.Encoding
		text string
	}{
		{"big5", traditionalchinese.Big5, srt + "我們現在要去哪裡？你說這個是不是很好\n"},
		{"gbk", simplifiedchinese.GBK, srt + "我们现在要去哪里？你说这个是不是很好\n"},
		{"shift_jis", japanese.ShiftJIS, srt + "これはテストです。わたしはがくせいです\n"},
		{"euc-kr", korean.EUCKR, srt + "안녕하세요 반갑습니다 오늘은 좋은 날입니다\n"},
		{"big5 rare", traditionalchinese.Big5, srt + "中文字幕 第1句\n"},
		{"gbk short", simplifiedchinese.GBK, srt + "简体字幕\n"},
		{"cp1252", charmap.Windows1252, srt + "Café, déjà vu — naïve façade, über straße\n"},
	}
	for _, c := range cases {
		if got := string(toUTF8(enc(t, c.e, c.text))); got != c.text {
			t.Errorf("%s: got %q", c.name, got)
		}
	}
}

func TestToUTF8PassThroughAndBOM(t *testing.T) {
	if got := string(toUTF8([]byte("\xEF\xBB\xBFhello 中文"))); got != "hello 中文" {
		t.Errorf("utf-8 bom: %q", got)
	}
	le := []byte{0xFF, 0xFE, 'h', 0, 'i', 0, 0x2D, 0x4E} // "hi中"
	if got := string(toUTF8(le)); got != "hi中" {
		t.Errorf("utf-16le: %q", got)
	}
	be := []byte{0xFE, 0xFF, 0, 'h', 0x4E, 0x2D}
	if got := string(toUTF8(be)); got != "h中" {
		t.Errorf("utf-16be: %q", got)
	}
}

func TestToUTF8Override(t *testing.T) {
	t.Setenv("ME_SUB_CHARSET", "GBK")
	text := "这个"
	if got := string(toUTF8(enc(t, simplifiedchinese.GBK, text))); got != text {
		t.Errorf("got %q", got)
	}
}
