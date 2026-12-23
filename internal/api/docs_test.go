package api

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
)

func TestText(t *testing.T) {
	e := newEnv(t)
	c := e.login()
	read := func(name, charset string) (int, textResponse) {
		var out textResponse
		code := c.decode("GET", "/api/text?path="+url.QueryEscape("media/"+name)+"&charset="+charset, "", &out)
		return code, out
	}
	enc := func(x encoding.Encoding, s string) []byte {
		b, err := x.NewEncoder().Bytes([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	const jp = "これは台本のテキストです。よろしくお願いします。\n"
	cases := []struct {
		name, want, charset string
		data                []byte
	}{
		{"utf.txt", jp, "utf-8", []byte("\xEF\xBB\xBF" + jp)},
		{"sjis.txt", jp, "shift_jis", enc(japanese.ShiftJIS, jp)},
		{"euc.txt", jp, "euc-jp", enc(japanese.EUCJP, jp)},
		{"gbk.txt", "我们的时间到了，这是一个很好的故事。\n", "gbk", enc(simplifiedchinese.GBK, "我们的时间到了，这是一个很好的故事。\n")},
		{"big5.txt", "我們的時間到了，這是一個很好的故事。\n", "big5", enc(traditionalchinese.Big5, "我們的時間到了，這是一個很好的故事。\n")},
		{"u16.txt", "hi\n", "utf-16", []byte{0xFF, 0xFE, 'h', 0, 'i', 0, '\n', 0}},
		{"台本.md", "# <script>x</script>\n", "utf-8", []byte("# <script>x</script>\n")},
	}
	for _, tc := range cases {
		e.writeFile(tc.name, tc.data)
		e.add(tc.name, "other", int64(len(tc.data)), 1, false, "")
		code, out := read(tc.name, "")
		if code != 200 || out.Text != tc.want || out.Charset != tc.charset || !out.Guessed || out.Truncated {
			t.Errorf("%s: %d %+v", tc.name, code, out)
		}
		resp := c.do("GET", "/api/text?path=media/"+url.QueryEscape(tc.name), "")
		resp.Body.Close()
		if h := resp.Header; h.Get("Content-Type") != "application/json" || !strings.HasPrefix(h.Get("Content-Security-Policy"), "sandbox") /* a local filter such as AdGuard appends to it */ || h.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: %v", tc.name, h)
		}
	}
	if _, out := read("sjis.txt", "shift_jis"); out.Guessed || out.Text != jp {
		t.Errorf("chosen: %+v", out)
	}
	line := strings.Repeat("あ", textMax/3+10) // one line, the limit falls inside a character
	e.writeFile("line.json", []byte(line))
	e.add("line.json", "other", int64(len(line)), 1, false, "")
	if _, out := read("line.json", ""); !out.Truncated || out.Charset != "utf-8" || out.Text != line[:textMax/3*3] {
		t.Errorf("one line: %q %d", out.Charset, len(out.Text))
	}
	long := strings.Repeat("あ行\n", textMax/6)
	e.writeFile("long.log", []byte(long))
	e.add("long.log", "other", int64(len(long)), 1, false, "")
	if _, out := read("long.log", ""); !out.Truncated || out.Charset != "utf-8" || len(out.Text) > textMax {
		t.Errorf("long: %v %q %d", out.Truncated, out.Charset, len(out.Text))
	}
	e.writeFile("x.html", []byte("<p>"))
	e.add("x.html", "other", 3, 1, false, "")
	for p, want := range map[string]int{"media/x.html": 400, "media/none.txt": 404, "media/../x.txt": 400, "": 400} {
		if code, _ := c.body("GET", "/api/text?path="+url.QueryEscape(p), ""); code != want {
			t.Errorf("%q: %d, want %d", p, code, want)
		}
	}
	if code, _ := read("utf.txt", "klingon"); code != 400 {
		t.Error("unknown charset", code)
	}
	if code, _ := e.anon().body("GET", "/api/text?path=media/utf.txt", ""); code != 401 {
		t.Error("anonymous", code)
	}
}

func TestFolderDocs(t *testing.T) {
	e := newEnv(t)
	c := e.login()
	e.add("d", "dir", 0, 1, false, "")
	e.add("d/a.txt", "other", 1, 1, false, "")
	e.add("d/b.lrc", "subtitle", 1, 1, false, "")
	e.add("d/c.zip", "other", 1, 1, false, "")
	e.add("d/.x.txt", "other", 1, 1, false, "")
	var out folderResponse
	c.decode("GET", "/api/folder?path=media/d", "", &out)
	var names []string
	for _, d := range out.Docs {
		names = append(names, d.Name)
	}
	if strings.Join(names, " ") != "a.txt b.lrc" {
		t.Errorf("docs %v", names)
	}
}

func TestPDFHeaders(t *testing.T) {
	e := newEnv(t)
	c := e.login()
	e.writeFile("a.PDF", []byte("%PDF-1.4"))
	id := e.add("a.PDF", "other", 8, 1, false, "")
	resp := e.get(c, fmt.Sprintf("/api/file/%d", id))
	resp.Body.Close()
	h := resp.Header
	// HasPrefix: a filter on the computer running the tests may add to the policy.
	if h.Get("Content-Type") != "application/pdf" || h.Get("X-Content-Type-Options") != "nosniff" ||
		!strings.HasPrefix(h.Get("Content-Security-Policy"), "frame-ancestors 'self'") || h.Get("Content-Disposition") != "" {
		t.Errorf("headers %v", h)
	}
	if code, body := c.body("POST", fmt.Sprintf("/api/ticket/%d", id), ""); code != 200 || !strings.Contains(body, "/api/open/") {
		t.Errorf("ticket %d %s", code, body)
	}
}
