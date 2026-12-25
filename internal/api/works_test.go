package api

import (
	"net/url"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/davidho/media-explorer/internal/metadata"
)

// work stores looked-up details, as the metadata service would. terms are
// "kind:name" or "kind:name=alt".
func (e *env) work(rel, code, title string, terms ...string) {
	e.t.Helper()
	text := []string{code, title}
	if _, err := e.db.Exec(`INSERT INTO works(root, rel, state, source, code, title, checked_at) VALUES('media',?,'ok','dlsite',?,?,1)`, rel, code, title); err != nil {
		e.t.Fatal(err)
	}
	for i, t := range terms {
		kind, name, _ := strings.Cut(t, ":")
		name, alt, _ := strings.Cut(name, "=")
		text = append(text, name, alt)
		if _, err := e.db.Exec(`INSERT INTO work_terms(root, rel, kind, name, alt, pos) VALUES('media',?,?,?,?,?)`, rel, kind, name, alt, i); err != nil {
			e.t.Fatal(err)
		}
	}
	if _, err := e.db.Exec(`UPDATE works SET search=me_fold(?) WHERE rel=?`, strings.ToLower(strings.Join(text, "\n")), rel); err != nil {
		e.t.Fatal(err)
	}
}

func TestWorks_ListingFolderAndSearch(t *testing.T) {
	e := newEnv(t)
	e.add("ASMR", "dir", 0, 1, false, "")
	e.add("ASMR/RJ01394299", "dir", 0, 1, false, "")
	e.add("ASMR/RJ01394299/mp3", "dir", 0, 1, false, "")
	e.add("ASMR/RJ01394299/mp3/1.mp3", "audio", 1, 1, false, "")
	e.add("ASMR/Other", "dir", 0, 1, false, "")
	e.add("ASMR/Other/x.mp3", "audio", 1, 1, false, "")
	e.add("SSIS-001.mp4", "video", 1, 1, false, "")
	e.add("plain.mp4", "video", 1, 1, false, "")
	for _, n := range []string{"图书馆之夜.txt", "圖書館.txt", "図書館で.txt"} {
		e.add(n, "other", 1, 1, false, "")
	}
	e.work("ASMR/RJ01394299", "RJ01394299", "刺青極妻", "tag:Married Woman=人妻", "tag:Slave=奴隷", "actor:佐々木サキ", "maker:ゆずゆず製作所", "author:甘海老", "scenario:甘海老", "illust:oekakizuki", "series:夜の話")
	e.work("ASMR/Other", "RJ000001", "べつの作品", "tag:Married Woman=人妻", "actor:ほかのひと", "author:甘海老", "scenario:龍生")
	e.work("SSIS-001.mp4", "SSIS-001", "First", "tag:Drama=ドラマ", "actor:Tsukasa Aoi=葵つかさ", "maker:S1")
	if _, err := e.db.Exec(`UPDATE works SET released=CASE code WHEN 'RJ01394299' THEN '2025-08-23' WHEN 'RJ000001' THEN '2025-03-01' ELSE '2021-02-19' END`); err != nil {
		t.Fatal(err)
	}
	c := e.login()

	out, _ := c.ls("path=media/ASMR")
	w := entryNamed(t, out.Entries, "RJ01394299")
	if w.Label != "刺青極妻" || w.Work == nil || len(w.Work.Terms) != 8 {
		t.Fatalf("code-named folder: %q %+v", w.Label, w.Work)
	}
	if !slices.ContainsFunc(w.Work.Terms, func(got metadata.Term) bool { return got.Name == "人妻" && got.Alt == "Married Woman" }) {
		t.Fatalf("tags shown as %+v", w.Work.Terms)
	}
	if o := entryNamed(t, out.Entries, "Other"); o.Label != "" || o.Work == nil {
		t.Fatalf("a named folder keeps its name: %+v", o)
	}
	var f struct {
		Title string
		Work  *WorkInfo
	}
	c.decode("GET", "/api/folder?path=media/ASMR/RJ01394299/mp3", "", &f)
	if f.Title != "mp3" || f.Work == nil || f.Work.Code != "RJ01394299" {
		t.Fatalf("a subfolder belongs to its work: %+v", f)
	}

	// A hand-made tag works beside the looked-up ones.
	c.putJSON("/api/tags", map[string]any{"path": "media/plain.mp4", "tags": []string{"Drama"}})
	c.mark("favorite", "media/plain.mp4", true)
	c.mark("watched", "media/ASMR/Other", true)
	c.mark("watched", "media/SSIS-001.mp4", true)

	search := func(q string) []string {
		t.Helper()
		var r struct{ Entries []Entry }
		if code := c.decode("GET", "/api/search?"+q, "", &r); code != 200 {
			t.Fatalf("%s: %d", q, code)
		}
		got := names(r.Entries)
		sort.Strings(got)
		return got
	}
	q := url.QueryEscape
	for _, tc := range []struct {
		q    string
		want []string
	}{
		{"q=" + q("刺青"), []string{"RJ01394299"}}, // by title, short word
		{"q=" + q("佐々木サキ"), []string{"RJ01394299"}},
		// Simplified, traditional and Japanese characters find each other,
		// in details and in names, long words and short ones.
		{"q=" + q("刺青极妻"), []string{"RJ01394299"}},
		{"q=" + q("极妻"), []string{"RJ01394299"}},
		{"q=" + q("龙生"), []string{"Other"}},
		{"q=" + q("图书馆"), []string{"図書館で.txt", "图书馆之夜.txt", "圖書館.txt"}},
		{"q=" + q("圖書"), []string{"図書館で.txt", "图书馆之夜.txt", "圖書館.txt"}},
		{"q=" + q("図書館"), []string{"図書館で.txt", "图书馆之夜.txt", "圖書館.txt"}},
		{"q=" + q("married"), []string{"Other", "RJ01394299"}},
		{"q=" + q("葵つかさ"), []string{"SSIS-001.mp4"}},
		{"q=" + q("ssis first"), []string{"SSIS-001.mp4"}}, // one word in the name, one in the title
		{"tag=" + q("人妻"), []string{"Other", "RJ01394299"}},
		{"tag=" + q("married woman") + "&notag=Slave", []string{"Other"}},
		{"tag=Slave&tag=Drama", nil},
		{"tag=Drama", []string{"SSIS-001.mp4", "plain.mp4"}},
		{"actor=" + q("Tsukasa Aoi"), []string{"SSIS-001.mp4"}},
		{"maker=" + q("ゆずゆず製作所"), []string{"RJ01394299"}},
		{"author=" + q("甘海老"), []string{"Other", "RJ01394299"}},
		{"author=" + q("甘海老") + "&scenario=" + q("龍生"), []string{"Other"}},
		{"illust=oekakizuki", []string{"RJ01394299"}},
		{"series=" + q("夜の話") + "&kind=audio", []string{"1.mp3"}},
		{"q=oekakizuki", []string{"RJ01394299"}},
		{"released=2025", []string{"Other", "RJ01394299"}},
		{"released=2025-08", []string{"RJ01394299"}},
		{"released=2025-08&kind=audio", []string{"1.mp3"}},
		{"released=2025-08-23&author=" + q("甘海老"), []string{"RJ01394299"}},
		{"tag=" + q("人妻") + "&kind=audio", []string{"1.mp3", "x.mp3"}}, // the tracks themselves
		{"tag=" + q("人妻") + "&kind=audio,video&watched=no", []string{"1.mp3"}},
		{"tag=" + q("人妻") + "&watched=no", []string{"RJ01394299"}},
		{"tag=" + q("人妻") + "&watched=yes", []string{"Other"}},
		{"kind=video&watched=no", []string{"plain.mp4"}},
		{"favorite=1", []string{"plain.mp4"}},
		{"kind=video,audio&notag=" + q("人妻"), []string{"SSIS-001.mp4", "plain.mp4"}},
	} {
		if got := search(tc.q); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.q, got, tc.want)
		}
	}
	for _, bad := range []string{"", "kind=nope", "watched=maybe", "q=x&kind=video,nope", "released=soon", "released=2025-8"} {
		if code := c.decode("GET", "/api/search?"+bad, "", nil); code != 400 {
			t.Errorf("%q: %d", bad, code)
		}
	}

	var terms map[string][]termCount
	c.decode("GET", "/api/terms", "", &terms)
	// Looked-up tags go by their Japanese name; one typed by hand stays as typed.
	if got, want := terms["tags"], []termCount{{"人妻", "Married Woman", 2}, {"Drama", "", 1}, {"ドラマ", "Drama", 1}, {"奴隷", "Slave", 1}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("tags %+v", got)
	}
	if len(terms["actors"]) != 3 || len(terms["makers"]) != 2 {
		t.Fatalf("terms %+v", terms)
	}
	var months []string
	for _, m := range terms["months"] {
		months = append(months, m.Name)
	}
	if !reflect.DeepEqual(months, []string{"2025", "2025-08", "2025-03", "2021", "2021-02"}) || len(terms["authors"]) != 1 || terms["authors"][0].Count != 2 ||
		len(terms["scenarios"]) != 2 || len(terms["illusts"]) != 1 || len(terms["series"]) != 1 {
		t.Fatalf("months %v, terms %+v", months, terms)
	}
	// Turned off in this environment.
	for _, p := range []string{"/api/work/find?q=x", "/api/work/cover?p=/resize/a.jpg"} {
		if code := c.decode("GET", p, "", nil); code != 409 {
			t.Errorf("%s: %d", p, code)
		}
		if code := e.anon().json("GET", p, "", nil); code != 401 {
			t.Errorf("%s signed out: %d", p, code)
		}
	}
	if code := c.putJSON("/api/work", map[string]any{"path": "media/plain.mp4", "code": "SSIS-001"}); code != 409 {
		t.Fatalf("put work: %d", code)
	}
}

func TestMarks_SeveralAtOnce(t *testing.T) {
	e := newEnv(t)
	for _, n := range []string{"a.mp4", "b.mp4", "Cover.Girl.1944.mkv"} {
		e.add(n, "video", 1, 1, false, "")
	}
	e.add("F", "dir", 0, 1, false, "")
	e.add("F/Cover.Girl.1944.mkv", "video", 1, 1, false, "")
	e.add("F/cover.mp4", "video", 1, 1, false, "")
	e.add("F/note.txt", "other", 1, 1, false, "")
	c := e.login()
	// What has gone or can't be watched is passed over.
	if code := c.putJSON("/api/watched", map[string]any{"paths": []string{"media/a.mp4", "media/gone.mp4", "media/F/note.txt", "media/F"}, "watched": true}); code != 204 {
		t.Fatalf("mark %d", code)
	}
	out, _ := c.ls("path=media")
	if !entryNamed(t, out.Entries, "a.mp4").Watched || entryNamed(t, out.Entries, "b.mp4").Watched {
		t.Fatal("wrong files marked")
	}
	// A film called "Cover.Girl" is a film; cover.mp4 is art.
	if f := entryNamed(t, out.Entries, "F"); !f.Watched || f.MediaCount != 1 {
		t.Fatalf("folder %+v", f)
	}
	var page folderResp
	c.decode("GET", "/api/folder?path=media/F", "", &page)
	if got := names(page.Tracks); !reflect.DeepEqual(got, []string{"Cover.Girl.1944.mkv"}) {
		t.Fatalf("tracks %v", got)
	}
}
