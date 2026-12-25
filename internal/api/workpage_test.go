package api

import (
	"fmt"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

type workPageResp struct {
	folderResp
	Work     *WorkInfo
	Tree     []Entry
	Editions []workEdition
}

func paths(es []Entry) []string {
	out := []string{}
	for _, e := range es {
		out = append(out, strings.TrimPrefix(e.Path, "media/"))
	}
	return out
}

func (e *env) exec(q string, args ...any) {
	e.t.Helper()
	if _, err := e.db.Exec(q, args...); err != nil {
		e.t.Fatal(err)
	}
}

func TestFolder_TrackTree(t *testing.T) {
	e := newEnv(t)
	for _, d := range []string{"A", "A/W", "A/W/mp3", "A/W/mp3/disc 10", "A/W/mp3/disc 2", "A/W/wav", "A/W/art", "A/W/.hidden", "A/W2"} {
		e.add(d, "dir", 0, 1, false, "")
	}
	for _, f := range []string{"A/W/10 ten.mp3", "A/W/2 two.mp3", "A/W/mp3/disc 10/a.mp3", "A/W/mp3/disc 2/a.mp3", "A/W/mp3/z.mp3", "A/W/wav/1.wav", "A/W/.hidden/x.mp3", "A/W2/1.mp3"} {
		e.add(f, "audio", 1, 1, false, "")
	}
	e.add("A/W/art/1.jpg", "image", 1, 1, false, "")
	e.add("A/W/wav/cover.mp4", "video", 1, 1, false, "")
	e.work("A/W", "RJ01000001", "One")
	c := e.login()
	var p workPageResp
	c.decode("GET", "/api/folder?path=media/A/W", "", &p)
	want := []string{"A/W/2 two.mp3", "A/W/10 ten.mp3", "A/W/mp3", "A/W/mp3/z.mp3", "A/W/mp3/disc 2", "A/W/mp3/disc 2/a.mp3",
		"A/W/mp3/disc 10", "A/W/mp3/disc 10/a.mp3", "A/W/wav", "A/W/wav/1.wav"}
	if got := paths(p.Tree); !reflect.DeepEqual(got, want) {
		t.Errorf("tree\n%q\nwant\n%q", got, want)
	}
	if got := names(p.Tracks); !reflect.DeepEqual(got, []string{"2 two.mp3", "10 ten.mp3"}) || len(p.Folders) != 3 {
		t.Errorf("the plain lists changed: %v, %d folders", got, len(p.Folders))
	}
	// Only a work has one: a folder of works would list everything in them.
	for _, dir := range []string{"A", "A/W2"} {
		var p workPageResp
		if code := c.decode("GET", "/api/folder?path=media/"+dir, "", &p); code != 200 || p.Tree != nil {
			t.Errorf("%s: %d, tree %v", dir, code, paths(p.Tree))
		}
	}
	// Too much for one page.
	tx, _ := e.db.Begin()
	for i := range treeMax {
		n := fmt.Sprintf("%d.mp3", i)
		if _, err := tx.Exec(`INSERT INTO files(root,rel,parent_rel,name,is_dir,kind) VALUES('media',?,'A/W/wav',?,0,'audio')`, "A/W/wav/"+n, n); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	p = workPageResp{}
	if code := c.decode("GET", "/api/folder?path=media/A/W", "", &p); code != 200 || p.Tree != nil || len(p.Tracks) != 2 {
		t.Errorf("large: %d, %d in the tree", code, len(p.Tree))
	}
}

func TestWorks_FactsOnCardsAndPage(t *testing.T) {
	e := newDrivesEnv(t, fakeVols{off: map[string]bool{"drives/USB1": true}})
	e.add("A", "dir", 0, 1, false, "")
	e.add("A/W", "dir", 0, 1, false, "")
	e.add("A/Zh", "dir", 0, 1, false, "")
	e.setMeta(e.add("A/W/1.mp3", "audio", 1, 1, false, ""), 0, 0, 60_000)
	e.setMeta(e.add("A/W/1.wav", "audio", 1, 1, false, ""), 0, 0, 60_020)
	e.setMeta(e.add("A/W/2.mp3", "audio", 1, 1, false, ""), 0, 0, 30_000)
	e.addIn("drives", "USB1", "dir", 0, 1, false, "")
	e.addIn("drives", "USB1/Zh", "dir", 0, 1, false, "")
	e.work("A/W", "RJ01000001", "One", "actor:Aoi")
	e.work("A/Zh", "RJ01000002", "Yi", "actor:Aoi")
	e.exec(`INSERT INTO works(root, rel, state, source, code, title, checked_at) VALUES('drives','USB1/Zh','ok','dlsite','RJ01000002','Yi',1)`)
	e.exec(`INSERT INTO work_facts(code, age, votes, site) VALUES('RJ01000001','r15',85,'home')`)
	e.exec(`INSERT INTO work_editions(root, code, lang, label, pos) VALUES('RJ01000001','RJ01000001','JPN','日本語',0),
		('RJ01000001','RJ01000002','CHI_HANS','簡体中文',1), ('RJ01000001','RJ01000003','KO_KR','韓国語',2)`)
	c := e.login()
	out, _ := c.ls("path=media/A")
	if w := entryNamed(t, out.Entries, "W").Work; w.Age != "r15" || w.Votes != 85 || w.Site != "home" || w.PlayMs != 90_000 || w.Brief {
		t.Errorf("card %+v", w)
	}
	var p workPageResp
	c.decode("GET", "/api/folder?path=media/A/W", "", &p)
	if len(p.Editions) != 3 || !p.Editions[0].Current || p.Editions[1].Current || len(p.Editions[2].Copies) != 0 {
		t.Fatalf("editions %+v", p.Editions)
	}
	zh := p.Editions[1].Copies
	if len(zh) != 2 || !zh[0].Offline || zh[0].Location != "drives/USB1" || zh[1].Path != "media/A/Zh" {
		t.Errorf("copies %+v", zh)
	}
	// Its translation is the same work, not one like it.
	var sim struct{ Entries []Entry }
	if code := c.decode("GET", "/api/work/similar?path=media/A/W", "", &sim); code != 200 || len(sim.Entries) != 0 {
		t.Errorf("similar %d %v", code, paths(sim.Entries))
	}
}

func TestSimilarWorks(t *testing.T) {
	e := newEnv(t)
	for _, d := range []string{"W", "W/mp3", "Same voice", "Same tag", "Plain"} {
		e.add(d, "dir", 0, 1, false, "")
	}
	e.add("single.mp3", "audio", 1, 1, false, "")
	e.work("W", "RJ01000001", "One", "actor:Aoi", "tag:Rain=雨", "tag:Sea=海")
	e.work("Same voice", "RJ01000002", "Two", "actor:Aoi")
	e.work("Same tag", "RJ01000003", "Three", "tag:Rain=雨")
	e.work("single.mp3", "RJ01000004", "Four", "tag:Rain=雨", "tag:Sea=海")
	c := e.login()
	var out struct {
		Entries []Entry
		Why     map[string][]struct{ Kind, Name string }
	}
	for _, p := range []string{"media/W", "media/W/mp3"} { // a subfolder asks for its work
		out.Entries, out.Why = nil, nil
		if code := c.decode("GET", "/api/work/similar?path="+url.QueryEscape(p), "", &out); code != 200 {
			t.Fatal(code)
		}
		if got := paths(out.Entries); !reflect.DeepEqual(got, []string{"Same voice", "single.mp3", "Same tag"}) {
			t.Errorf("%s: %v", p, got)
		}
	}
	if w := out.Why["media/Same tag"]; len(w) != 1 || w[0].Name != "雨" {
		t.Errorf("why %+v", out.Why)
	}
	// A work with a tag the user never wants to see is not offered, by any name of the tag.
	c.sendJSON("PUT", "/api/blocked", map[string]any{"tag": "sea", "blocked": true}, nil)
	out.Entries = nil
	c.decode("GET", "/api/work/similar?path=media/W", "", &out)
	if got := paths(out.Entries); !reflect.DeepEqual(got, []string{"Same voice", "Same tag"}) {
		t.Errorf("with a blocked tag: %v", got)
	}
	var none struct{ Entries []Entry }
	if code := c.decode("GET", "/api/work/similar?path=media/Plain", "", &none); code != 200 || none.Entries == nil || len(none.Entries) != 0 {
		t.Errorf("not a work: %d %v", code, none.Entries)
	}
	for _, at := range []string{"/api/work/similar?path=", "/api/work?path="} {
		for p, want := range map[string]int{"": 400, "media": 400, "media/none": 404, "media/../x": 400} {
			if code := c.decode("GET", at+url.QueryEscape(p), "", nil); code != want {
				t.Errorf("%s%s: %d, want %d", at, p, code, want)
			}
		}
		if code := e.anon().decode("GET", at+"media/W", "", nil); code != 401 {
			t.Errorf("%s signed out: %d", at, code)
		}
	}
}

func TestWorks_LongListingIsBrief(t *testing.T) {
	e := newEnv(t)
	e.add("A", "dir", 0, 1, false, "")
	for i := range termsMax + 1 {
		e.add(fmt.Sprintf("A/%d", i), "dir", 0, 1, false, "")
	}
	e.work("A/7", "RJ01000001", "One", "maker:North", "author:Someone", "actor:A", "actor:B", "actor:C", "actor:D",
		"tag:1", "tag:2", "tag:3", "tag:4", "tag:5", "tag:6", "tag:7", "tag:8", "tag:9")
	c := e.login()
	out, _ := c.ls("path=media/A")
	w := entryNamed(t, out.Entries, "7").Work
	if !w.Brief || len(w.Terms) != 1+3+tagsOnCard {
		t.Errorf("brief %v, %d terms", w.Brief, len(w.Terms))
	}
	var full struct{ Work *WorkInfo }
	c.decode("GET", "/api/work?path=media/A/7", "", &full)
	if full.Work == nil || full.Work.Brief || len(full.Work.Terms) != 15 {
		t.Errorf("full %+v", full.Work)
	}
}

// BenchmarkLs_3kWorks is a folder of 3000 works, each with 12 names and 20
// tracks in two formats.
func BenchmarkLs_3kWorks(b *testing.B) {
	e := newEnvWith(b, false, nil)
	e.add("A", "dir", 0, 1, false, "")
	tx, err := e.db.Begin()
	if err != nil {
		b.Fatal(err)
	}
	ex := func(q string, args ...any) {
		if _, err := tx.Exec(q, args...); err != nil {
			b.Fatal(err)
		}
	}
	const file = `INSERT INTO files(root,rel,parent_rel,name,is_dir,kind,duration_ms,mtime,probed_mtime) VALUES('media',?,?,?,?,?,?,1,1)`
	for i := range 3000 {
		n := fmt.Sprintf("RJ01%06d", i)
		dir := "A/" + n
		ex(file, dir, "A", n, true, "dir", 0)
		ex(`INSERT INTO works(root, rel, state, source, code, title, checked_at) VALUES('media',?,'ok','dlsite',?,?,1)`, dir, n, "Title "+n)
		for k, kind := range []string{"maker", "actor", "actor", "author", "series", "tag", "tag", "tag", "tag", "tag", "tag", "tag"} {
			ex(`INSERT INTO work_terms(root, rel, kind, name, pos) VALUES('media',?,?,?,?)`, dir, kind, fmt.Sprintf("%s %d", kind, (i+k*7)%60), k)
		}
		for _, f := range []string{"mp3", "wav"} {
			ex(file, dir+"/"+f, dir, f, true, "dir", 0)
			for t := range 10 {
				name := fmt.Sprintf("%02d.%s", t, f)
				ex(file, dir+"/"+f+"/"+name, dir+"/"+f, name, false, "audio", 60_000*(t+1))
			}
		}
	}
	if err := tx.Commit(); err != nil {
		b.Fatal(err)
	}
	c := e.login()
	u, _ := url.Parse(e.srv.URL)
	cookies := c.hc.Jar.Cookies(u)
	h := e.srv.Config.Handler
	for _, p := range []string{"/api/ls?path=media/A", "/api/work/similar?path=media/A/RJ01000007"} {
		b.Run(p[:8], func(b *testing.B) {
			for b.Loop() {
				req := httptest.NewRequest("GET", p, nil)
				for _, ck := range cookies {
					req.AddCookie(ck)
				}
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				if rec.Code != 200 {
					b.Fatal(rec.Code)
				}
				b.ReportMetric(float64(rec.Body.Len()), "bytes")
			}
		})
	}
}
