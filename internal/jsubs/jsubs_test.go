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
	asked []string
	code  int
	files map[string]string
}

func site(t *testing.T) (*fake, *Site) {
	f := &fake{files: map[string]string{}}
	row := func(href, name string, n int, good string) string {
		return fmt.Sprintf(`<tr>
		<td><a href="%s">%s</a> (translated from Korean)</td><td>%s</td>
		<td><span class="sub-table__metric-value">%d<span class="sub-table__metric-unit"> downloads</span></span></td></tr>`, href, name, good, n)
	}
	link := func(lang, href string) string {
		return fmt.Sprintf(`<a id="download_%s"  onclick="x('%s');" href="%s" class="green-link">`, lang, lang, href)
	}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
	s.Base, s.Gap = f.URL, -1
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
