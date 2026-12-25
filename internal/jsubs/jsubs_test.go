package jsubs

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/davidho/media-explorer/internal/db"
	"github.com/davidho/media-explorer/internal/index"
)

// srt is a text of n lines whose last ends at end (s).
func srt(n, end int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		t := end * i / n
		fmt.Fprintf(&b, "%d\n%02d:%02d:%02d,000 --> %02d:%02d:%02d,500\nline %d\n\n", i, t/3600, t/60%60, t%60, t/3600, t/60%60, t%60, i)
	}
	return b.String()
}

type fake struct {
	*httptest.Server
	asked  []string
	xasked int
	code   int
	xl     string // what Xunlei answers
	xcode  int
	files  map[string]string
}

func site(t *testing.T) (*fake, *Site) {
	f := &fake{xl: `{"code":0,"data":[]}`, files: map[string]string{}}
	row := func(href, name string, n int, good string) string {
		return fmt.Sprintf(`<tr>
		<td><a href="%s">%s</a> (translated from Korean)</td><td>%s</td>
		<td><span class="sub-table__metric-value">%d<span class="sub-table__metric-unit"> downloads</span></span></td></tr>`, href, name, good, n)
	}
	link := func(lang, href string) string {
		return fmt.Sprintf(`<a id="download_%s"  onclick="x('%s');" href="%s" class="green-link">`, lang, lang, href)
	}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oracle/subtitle" {
			f.xasked++
			if f.xcode != 0 {
				w.WriteHeader(f.xcode)
				return
			}
			fmt.Fprint(w, strings.ReplaceAll(f.xl, "BASE", f.URL))
			return
		}
		f.asked = append(f.asked, r.URL.Path)
		if r.UserAgent() != "media-explorer/1.0" {
			t.Error(r.UserAgent())
		}
		if f.code != 0 {
			w.WriteHeader(f.code)
			return
		}
		switch r.URL.Path {
		case "/index.php":
			fmt.Fprint(w, "<h1>Subtitles</h1><tbody>",
				row("subs/1/SSIS-0012.html", "SSIS-0012", 999, ""), row("subs/2/SSIS-001-040.html", "XSSIS-001", 999, ""),
				row("https://elsewhere.example/subs/9/SSIS-001.html", "SSIS-001", 999, ""),
				row("subs/3/part.html", "SSIS-001 part", 5, ""), row("subs/4/ssis%20001.html", "[HD] ssis001 &amp; more", 2, "Rated good by users"))
		case "/subs/3/part.html":
			fmt.Fprint(w, link("zh-TW", "/subs/3/part-zh-TW.srt"), link("en", "/subs/3/part-en.srt"))
		case "/subs/4/ssis 001.html":
			fmt.Fprint(w, link("en", "/subs/4/a-en.srt"), link("ko", "/subs/4/a-ko.srt"), link("zh-CN", "/subs/4/a-zh-CN.srt"), link("ja", "https://elsewhere.example/subs/4/a.srt"))
		default:
			if b, ok := f.files[r.URL.Path]; ok {
				if b == "!500" {
					w.WriteHeader(500)
					return
				}
				fmt.Fprint(w, b)
				return
			}
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(f.Close)
	s := NewSite(nil)
	s.Base, s.Xunlei, s.Gap = f.URL, f.URL, -1
	return f, s
}

func TestFind(t *testing.T) {
	f, s := site(t)
	const hour = 3600_000
	f.files["/subs/3/part-zh-TW.srt"] = srt(50, 600) // of the first ten minutes
	f.files["/subs/4/a-zh-CN.srt"] = srt(400, 3500)  // fits
	f.files["/subs/4/a-en.srt"] = srt(400, 3500)
	got, err := s.Find(context.Background(), "SSIS-001", hour)
	if err != nil || got.Lang != "zh-CN" || got.Name("SSIS-001") != "SSIS-001.zh-CN.srt" {
		t.Fatal(err, got.Lang)
	}
	if a := strings.Join(f.asked, " "); a != "/index.php /subs/4/ssis 001.html /subs/3/part.html /subs/3/part-zh-TW.srt /subs/4/a-zh-CN.srt" {
		t.Fatal(a)
	}
	if _, err := s.Find(context.Background(), "SSIS-001", 5*hour); !errors.Is(err, ErrNone) {
		t.Fatal("none is of a video that long:", err)
	}
	if _, err := s.Find(context.Background(), "../x", hour); !errors.Is(err, ErrNone) {
		t.Fatal(err)
	}
	// One file it can't give does not stop the others.
	f.files["/subs/3/part-zh-TW.srt"] = "!500"
	if got, err := s.Find(context.Background(), "SSIS-001", hour); err != nil || got.Lang != "zh-CN" {
		t.Fatal(err, got.Lang)
	}
	for _, code := range []int{403, 429, 503} {
		f.code = code
		if _, err := s.Find(context.Background(), "SSIS-001", hour); !errors.Is(err, ErrRefused) {
			t.Fatal(code, err)
		}
	}
}

// zhSRT is a text of a hundred lines; stop ends each.
func zhSRT(words, stop string, end int) string {
	var b strings.Builder
	for i := 1; i <= 100; i++ {
		t := end * i / 100
		fmt.Fprintf(&b, "%d\r\n00:00:01,000 --> %02d:%02d:%02d,5\r\n<i>%s%s</i>\r\n\r\n", i, t/3600, t/60%60, t%60, words, stop)
	}
	return b.String()
}

func TestXunlei(t *testing.T) {
	f, s := site(t)
	const hour = 3600_000
	item := func(name, lang string, end int, body string) string {
		ext := "srt"
		if strings.Contains(body, "[Events]") {
			ext = "ass"
		}
		path := fmt.Sprintf("/x/%d.%s", len(f.files), ext)
		f.files[path] = body
		return fmt.Sprintf(`{"url":"BASE%s","ext":"%s","name":"%s","duration":%d,"languages":["%s"]}`, path, ext, name, end*1000, lang)
	}
	put := func(items ...string) {
		f.asked = nil
		f.xl = `{"code":0,"data":[` + strings.Join(items, ",") + `]}`
	}
	find := func() File {
		t.Helper()
		got, err := s.Find(context.Background(), "SSIS-001", hour)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	simp, trad := "我们这样说吧", "我們這樣說吧"
	ass := "[Script Info]\n[Events]\n" + strings.Repeat("Dialogue: 0,0:00:01.00,0:55:00.50,Default,,0,0,0,,{\\an8}"+trad+"\n", 60)

	// People's come before a machine's, though that is Traditional and there more often.
	put(item("SSIS-0011", "繁体", 3500, zhSRT(trad, "", 3500)), // another work
		item("SSIS-001", "繁体", 3400, zhSRT(trad, "。", 3400)), item("SSIS-001", "繁体", 3400, zhSRT(trad, "。", 3400)),
		item("ssis001.srt", "简体", 3500, zhSRT(simp, "", 3500)))
	if g := find(); g.Lang != "zh-CN" || g.Poor || g.Name("SSIS-001") != "SSIS-001.zh-CN.srt" {
		t.Fatal(g.Lang, g.Poor)
	}
	for _, a := range f.asked {
		if !strings.HasPrefix(a, "/x/") {
			t.Fatal("subtitlecat was asked too:", f.asked)
		}
	}
	// Traditional before Simplified; .ass is read too; one too long is not even fetched.
	put(item("ssis001", "简体", 3300, zhSRT(simp, "", 3300)), item("ssis001", "繁体", 7200, zhSRT(trad, "", 7200)), item("ssis-001", "繁体", 3300, ass))
	if g := find(); g.Lang != "zh-TW" || g.Poor || g.Format != "ass" || len(f.asked) != 1 {
		t.Fatal(g.Lang, g.Poor, g.Format, f.asked)
	}
	// Only a machine's: kept, but poor. Files on other hosts and in other languages are left.
	put(item("SSIS-001", "简体", 3500, zhSRT(simp, "。", 3500)), item("SSIS-001", "", 3400, srt(100, 3400)),
		`{"url":"https://elsewhere.example/a.srt","ext":"srt","name":"SSIS-001","duration":3500000,"languages":["繁体"]}`)
	if g := find(); g.Lang != "zh-CN" || !g.Poor {
		t.Fatal(g.Lang, g.Poor)
	}
	// It refuses: the other site is asked, and it is left alone for a while.
	f.files["/subs/4/a-zh-CN.srt"] = srt(400, 3500)
	f.xcode, f.xasked = 403, 0
	for range 2 {
		if g := find(); !g.Poor || !g.Half || f.xasked != 1 {
			t.Fatal(g.Poor, f.xasked)
		}
	}
	delete(f.files, "/subs/4/a-zh-CN.srt")
	if g, err := s.Find(context.Background(), "SSIS-001", hour); !errors.Is(err, ErrNone) || !g.Half {
		t.Fatal("not known to have none:", err)
	}
	// One file that is gone does not hide the others; two are the site's refusal.
	s.rest, f.xcode = time.Time{}, 0
	put(`{"url":"BASE/gone","ext":"srt","name":"SSIS-001","duration":3500000,"languages":["繁体"]}`, item("SSIS-001", "简体", 3500, zhSRT(simp, "", 3500)))
	if g := find(); g.Poor || g.Lang != "zh-CN" {
		t.Fatal(g.Lang)
	}
}

func TestWorker(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := d.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	add := func(rel, kind string, dur int64) {
		parent := ""
		if i := strings.LastIndexByte(rel, '/'); i >= 0 {
			parent = rel[:i]
		}
		exec(`INSERT INTO files(root,rel,parent_rel,name,is_dir,kind,size,mtime,duration_ms,probed_mtime) VALUES('m',?,?,?,?,?,1,1,?,1)`, rel, parent, rel[len(parent):], kind == "dir", kind, dur)
	}
	work := func(rel, source, code string) {
		exec(`INSERT INTO works(root,rel,state,source,code,title,checked_at) VALUES('m',?,'ok',?,?,'t',1)`, rel, source, code)
	}
	add("SSIS-001", "dir", 0)
	add("SSIS-001/v.mp4", "video", 3600_000)
	add("SSIS-001/preview.mp4", "video", 60_000)
	add("ABC-999.mp4", "video", 3600_000)
	add("other.mp4", "video", 3600_000)
	add("SSIS-001 again.mp4", "video", 3600_000)
	work("SSIS-001", "r18", "SSIS-001")
	work("ABC-999.mp4", "r18", "ABC-999")
	work("other.mp4", "dlsite", "RJ01000001")
	work("SSIS-001 again.mp4", "r18", "SSIS-001")
	f, s := site(t)
	f.files["/subs/4/a-zh-CN.srt"] = srt(400, 3500)
	var kept []string
	w := &Worker{Site: s, Store: index.Store{DB: d}, Kept: func(f index.FileRow, name string) { kept = append(kept, f.Rel+"="+name) },
		Has: func(f index.FileRow) (bool, error) { return f.Rel == "SSIS-001 again.mp4", nil }}
	ctx := context.Background()
	if _, err := w.pass(ctx); err != nil {
		t.Fatal(err)
	}
	if strings.Join(kept, " ") != "SSIS-001/v.mp4=SSIS-001.zh-CN.srt" {
		t.Fatal(kept)
	}
	if st, err := w.State(ctx); err != nil || !st.On || st.Found != 1 || st.None != 1 || st.Waiting != 0 {
		t.Fatalf("%+v %v", st, err)
	}
	// Nothing is asked twice, also when somebody removed what was found.
	exec(`DELETE FROM subtitle_added`)
	f.asked = nil
	if _, err := w.pass(ctx); err != nil || len(f.asked) != 0 {
		t.Fatal(err, f.asked)
	}
	// By hand it is, and takes the place of the one before.
	row, _ := w.Store.Lookup("m", "SSIS-001/v.mp4")
	for range 2 {
		if code, _ := w.Code(row); code != "SSIS-001" {
			t.Fatal(code)
		}
		if id, err := w.Look(ctx, row, "SSIS-001"); err != nil || id == 0 {
			t.Fatal(id, err)
		}
	}
	var n int
	if d.QueryRow(`SELECT COUNT(*) FROM subtitle_added`).Scan(&n); n != 1 {
		t.Fatal(n)
	}
	// Those were a machine's: a month later better ones take their place, once; others do not.
	exec(`UPDATE sub_searches SET at=0 WHERE rel='SSIS-001/v.mp4'`)
	body := func() (b string) {
		d.QueryRow(`SELECT body FROM subtitle_added`).Scan(&b)
		return
	}
	was := body()
	f.files["/subs/4/a-zh-CN.srt"] = srt(300, 3400)
	if _, err := w.pass(ctx); err != nil || body() != was {
		t.Fatal("as poor as before, it stays:", err)
	}
	exec(`UPDATE sub_searches SET at=0 WHERE rel='SSIS-001/v.mp4'`)
	f.files["/x.srt"] = zhSRT("我們這樣說吧", "", 3500)
	f.xl = `{"code":0,"data":[{"url":"BASE/x.srt","ext":"srt","name":"SSIS-001","duration":3500000,"languages":["繁体"]}]}`
	if _, err := w.pass(ctx); err != nil || body() != f.files["/x.srt"] {
		t.Fatal("better, it takes the place:", err)
	}
	exec(`UPDATE sub_searches SET at=0 WHERE rel='SSIS-001/v.mp4'`)
	f.xasked, f.xl = 0, `{"code":0,"data":[]}`
	if _, err := w.pass(ctx); err != nil || f.xasked != 0 {
		t.Fatal("good ones are left:", err, f.xasked)
	}
	// By hand while Xunlei refuses: a machine's does not take the place of a good one.
	f.xcode = 403
	if _, err := w.Look(ctx, row, "SSIS-001"); err != nil || body() != f.files["/x.srt"] {
		t.Fatal(err)
	}
	exec(`UPDATE subtitle_added SET web=0`)
	exec(`UPDATE sub_searches SET at=0, poor=1`)
	if list, err := w.due(ctx); err != nil || len(list) != 1 || list[0].code != "ABC-999" {
		t.Fatal("somebody's own is theirs:", list, err)
	}
	f.xcode = 0
	exec(`DELETE FROM sub_searches`)
	exec(`DELETE FROM subtitle_added`)
	if err := w.Turn(false); err != nil {
		t.Fatal(err)
	}
	f.asked = nil
	if _, err := w.pass(ctx); err != nil || len(f.asked) != 0 {
		t.Fatal("turned off:", err, f.asked)
	}
	w.Turn(true)
	// A video in the folder of another work goes by its own code; the parts of one are left alone.
	add("ABC-100", "dir", 0)
	add("ABC-100/abc-100.mp4", "video", 3600_000)
	add("ABC-100/XYZ-200.mp4", "video", 3600_000)
	add("DEF-300-cd1.mp4", "video", 3600_000)
	add("DEF-300-cd2.mp4", "video", 3600_000)
	work("ABC-100", "r18", "ABC-100")
	work("ABC-100/XYZ-200.mp4", "r18", "XYZ-200")
	work("DEF-300-cd1.mp4", "r18", "DEF-300")
	work("DEF-300-cd2.mp4", "r18", "DEF-300")
	list, err := w.due(ctx)
	if err != nil || len(list) != 3 || list[0].code != "XYZ-200" {
		t.Fatal(list, err)
	}
	f.code = 403
	if _, err := w.pass(ctx); !errors.Is(err, ErrRefused) || len(f.asked) != 1 {
		t.Fatal("refused, it stops:", err, f.asked)
	}
}
