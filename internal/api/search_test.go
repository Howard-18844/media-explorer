package api

import (
	"net/url"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
)

// shelf is three works and a film with everything the filters go by.
func shelf(t *testing.T) (*env, *client) {
	e := newEnv(t)
	c := e.login()
	ms := func(id int64, min int64) { e.setMeta(id, 0, 0, min*60000) }
	for _, d := range []string{"ASMR", "ASMR/A", "ASMR/A/mp3", "ASMR/B", "ASMR/C", "Films"} {
		e.add(d, "dir", 0, 1, false, "")
	}
	ms(e.add("ASMR/A/mp3/1.mp3", "audio", 1, 1, false, ""), 20)
	ms(e.add("ASMR/A/mp3/2.mp3", "audio", 1, 1, false, ""), 25)
	e.add("ASMR/A/mp3/2.lrc", "subtitle", 1, 1, false, "")
	ms(e.add("ASMR/B/b.mp3", "audio", 2, 1, false, ""), 5)
	ms(e.add("ASMR/C/c.mp3", "audio", 3, 1, false, ""), 90)
	ms(e.add("Films/film.mkv", "video", 9, 1, false, ""), 120)
	e.add("Films/anything.srt", "subtitle", 1, 1, false, "")
	e.work("ASMR/A", "RJ000001", "一", "tag:Sleep=睡眠", "tag:Rain=雨", "actor:甲", "actor:乙", "maker:X")
	e.work("ASMR/B", "RJ000002", "二", "tag:Sleep=睡眠", "actor:甲", "maker:Y")
	e.work("ASMR/C", "RJ000003", "三", "tag:Horror=ホラー", "actor:丙", "maker:Z")
	for _, q := range []string{
		`UPDATE works SET rating=4.8, released='2025-08-01' WHERE code='RJ000001'`,
		`UPDATE works SET rating=4.1, released='2024-01-10' WHERE code='RJ000002'`,
		`UPDATE works SET released='2020-05-05' WHERE code='RJ000003'`,
		`INSERT INTO work_facts(code, age, langs) VALUES('RJ000001','r18',',ja,'), ('RJ000002','all',',ja,zh-hant,')`,
	} {
		if _, err := e.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	return e, c
}

func (c *client) search(q string) searchResponse {
	c.t.Helper()
	var r searchResponse
	if code := c.decode("GET", "/api/search?"+q, "", &r); code != 200 {
		c.t.Fatalf("%s: %d", q, code)
	}
	return r
}

func TestSearch_Filters(t *testing.T) {
	_, c := shelf(t)
	c.putJSON("/api/tags", map[string]any{"path": "media/Films/film.mkv", "tags": []string{"Rain"}})
	c.putJSON("/api/rating", map[string]any{"path": "media/ASMR/B", "stars": 3})
	c.putJSON("/api/progress", map[string]any{"path": "media/ASMR/A/mp3/1.mp3", "positionMs": 60000, "durationMs": 1200000})
	c.mark("watched", "media/ASMR/B/b.mp3", true)
	q := url.QueryEscape
	for _, tc := range []struct{ q, want string }{
		{"tag=Sleep&tag=" + q("雨"), "A"},
		{"any=tag&tag=Rain&tag=Horror", "A C film.mkv"},
		{"any=tag&tag=Rain&tag=Horror&notag=Sleep", "C film.mkv"},
		{"actor=" + q("甲") + "&actor=" + q("乙"), "A"},
		{"any=actor&actor=" + q("乙") + "&actor=" + q("丙"), "A C"},
		{"any=maker&maker=X&maker=Y&actor=" + q("甲"), "A B"}, // one of the circles, and the voice
		{"any=maker&maker=X&maker=Z&kind=audio", "1.mp3 2.mp3 c.mp3"},
		{"age=r18", "A"},
		{"age=all&age=r18", "A B"},
		{"age=unknown", "C"},
		{"lang=zh-hant", "B"},
		{"lang=ja&lang=en", "A B"},
		{"rating=4.5", "A"},
		{"rating=4&ratingTo=4.5", "B"},
		{"ratingTo=4.5", "B"}, // C has no rating
		{"released=2025&released=2020-05", "A C"},
		{"released=2025&age=all", ""},
		{"stars=2&starsTo=3", "B"},
		{"stars=4", ""},
		{"minutes=30&minutesTo=60&kind=dir", "A mp3"},
		{"minutes=100", "ASMR Films film.mkv"},
		{"minutesTo=10&kind=audio", "b.mp3"},
		{"progress=started", "1.mp3 A ASMR mp3"},
		{"progress=finished", "B b.mp3"},
		{"progress=new&kind=audio,video", "2.mp3 c.mp3 film.mkv"},
		{"progress=started,finished&kind=audio", "1.mp3 b.mp3"},
		{"subs=1&kind=audio,video", "2.mp3 film.mkv"}, // the film's is called something else, but it is alone
		{"subs=1&kind=dir", "A ASMR Films mp3"},
	} {
		r := c.search(tc.q)
		got := names(r.Entries)
		sort.Strings(got)
		if strings.Join(got, " ") != tc.want || r.Total != len(got) {
			t.Errorf("%s: %v (total %d), want %s", tc.q, got, r.Total, tc.want)
		}
	}
	for _, bad := range []string{"", "blocked=show", "age=old", "stars=0", "stars=x", "stars=6", "rating=4&ratingTo=3", "rating=NaN", "minutes=-1",
		"progress=some", "any=folder&q=a", "q=a&sort=colour", "released=25", "released=2025&released=x", "q=a&limit=0"} {
		if code, _ := c.body("GET", "/api/search?"+bad, ""); code != 400 {
			t.Errorf("%q: %d, want 400", bad, code)
		}
	}
}

// Text subtitles inside a video count as a subtitle file beside it does.
func TestSearch_SubtitlesInside(t *testing.T) {
	e := newEnv(t)
	c := e.login()
	for _, d := range []string{"In", "In/Deep", "None"} {
		e.add(d, "dir", 0, 1, false, "")
	}
	for rel, n := range map[string]any{"In/Deep/with.mkv": 1, "In/Deep/pictures.mkv": 0, "In/.hidden.mkv": 1, "None/unknown.mkv": nil, "None/plain.mkv": 0} {
		e.exec(`UPDATE files SET text_subs=? WHERE id=?`, n, e.add(rel, "video", 1, 1, false, ""))
	}
	check := func(c *client) {
		t.Helper()
		for q, want := range map[string]string{"subs=1&kind=video": "with.mkv", "subs=1&kind=dir": "Deep In"} {
			got := names(c.search(q).Entries)
			sort.Strings(got)
			if strings.Join(got, " ") != want {
				t.Errorf("%s: %v, want %s", q, got, want)
			}
		}
	}
	check(c)
	// An account limited to folders asks views, where no index can be named.
	var a account
	if code := c.decode("POST", "/api/users", `{"username":"kid","password":"password123","isAdmin":false,"limited":true,"folders":["media/In"]}`, &a); code != 200 {
		t.Fatal(code)
	}
	check((&limitedLib{env: e}).signIn())
}

func TestSearch_Sorts(t *testing.T) {
	_, c := shelf(t)
	c.putJSON("/api/rating", map[string]any{"path": "media/ASMR/C", "stars": 2})
	c.putJSON("/api/rating", map[string]any{"path": "media/ASMR/A", "stars": 5})
	c.putJSON("/api/tags", map[string]any{"path": "media/ASMR/B", "tags": []string{"zz"}})
	const three = "age=all&age=r18&age=unknown&sort="
	for _, tc := range []struct{ q, want string }{
		{"rating&order=desc", "A B C"}, // no rating comes last
		{"rating", "B A C"},
		{"released&order=desc", "A B C"},
		{"released", "C B A"},
		{"stars&order=desc", "A C B"},
		{"duration&order=desc", "C A B"},
		{"duration", "B A C"},
		{"tag", "B A C"},
		{"name&order=desc", "C B A"},
		{"count&order=desc", "A B C"},
	} {
		if got := strings.Join(names(c.search(three+tc.q).Entries), " "); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.q, got, tc.want)
		}
	}
	// The first few are the first few of all, not of some.
	r := c.search("q=mp3&sort=size&order=desc&limit=2")
	if got := names(r.Entries); !reflect.DeepEqual(got, []string{"c.mp3", "b.mp3"}) || !r.Truncated || r.Total != 5 {
		t.Errorf("limit: %v truncated=%v total=%d", got, r.Truncated, r.Total)
	}
	// Shuffled: the same for one seed, some other order for others.
	order := func(seed string) string {
		return strings.Join(names(c.search("kind=audio,dir&progress=new&sort=random&seed="+seed).Entries), " ")
	}
	if order("1") != order("1") {
		t.Error("the same seed gave another order")
	}
	if order("1") == order("2") && order("1") == order("3") {
		t.Error("another seed gave the same order")
	}
}

func TestFirstHits(t *testing.T) {
	var all []hit
	for i := range 1000 {
		all = append(all, hit{id: int64(i), name: "x", num: float64((i*7919)%1000 + 1)})
	}
	ord := searchSort{key: "size", desc: true}
	want := slices.Clone(all)
	slices.SortFunc(want, ord.compare)
	if got := firstHits(slices.Clone(all), 25, ord); !reflect.DeepEqual(got, want[:25]) {
		t.Fatalf("got %v", got)
	}
}

func TestBlockedTags(t *testing.T) {
	e, c := shelf(t)
	var list struct{ Tags []string }
	put := func(tag string, on bool) {
		t.Helper()
		if code := c.sendJSON("PUT", "/api/blocked", map[string]any{"tag": tag, "blocked": on}, &list); code != 200 {
			t.Fatal(code)
		}
	}
	put(" 睡眠 ", true) // by its Japanese name
	put("睡眠", true)
	if !reflect.DeepEqual(list.Tags, []string{"睡眠"}) {
		t.Fatalf("list %v", list.Tags)
	}
	r := c.search("age=all&age=r18&age=unknown")
	if got := names(r.Entries); !reflect.DeepEqual(got, []string{"C"}) || r.Hidden != 2 || r.Total != 1 {
		t.Fatalf("%v hidden=%d total=%d", got, r.Hidden, r.Total)
	}
	if r = c.search("age=r18&age=all&blocked=show"); len(r.Entries) != 2 || r.Hidden != 0 || !r.Entries[0].Blocked {
		t.Fatalf("shown: %+v", r)
	}
	if r = c.search("q=mp3&kind=audio"); r.Total != 1 || r.Hidden != 3 {
		t.Fatalf("tracks of a blocked work: total=%d hidden=%d", r.Total, r.Hidden)
	}
	// Listings mark them; what is inside one that was opened is not marked.
	out, _ := c.ls("path=media/ASMR")
	if !entryNamed(t, out.Entries, "A").Blocked || entryNamed(t, out.Entries, "C").Blocked {
		t.Fatal("listing marks")
	}
	if out, _ = c.ls("path=media/ASMR/A"); entryNamed(t, out.Entries, "mp3").Blocked {
		t.Fatal("inside an opened work")
	}
	var f struct{ Folders []Entry }
	if c.decode("GET", "/api/folder?path=media/ASMR", "", &f); !entryNamed(t, f.Folders, "B").Blocked {
		t.Fatal("folder page marks")
	}
	// Suggestions leave them out, the tag itself with them.
	var terms map[string][]termCount
	c.decode("GET", "/api/terms", "", &terms)
	if len(terms["tags"]) != 1 || terms["tags"][0].Name != "ホラー" || len(terms["actors"]) != 1 {
		t.Fatalf("suggestions: %+v", terms)
	}
	// Someone else sees everything.
	other := e.user("other")
	if r = other.search("age=all&age=r18"); r.Total != 2 {
		t.Fatalf("another user: %d", r.Total)
	}
	put("睡眠", false)
	if len(list.Tags) != 0 || c.search("age=all&age=r18").Total != 2 {
		t.Fatal("taken off")
	}
	// One put on by hand counts too.
	c.putJSON("/api/tags", map[string]any{"path": "media/Films/film.mkv", "tags": []string{"Dull"}})
	put("dull", true)
	if r = c.search("q=film&kind=video"); r.Hidden != 1 {
		t.Fatalf("own tag: %+v", r)
	}
	for _, bad := range []string{`{"tag":"  ","blocked":true}`, `{"tag":"` + strings.Repeat("x", 201) + `","blocked":true}`, `{"nope":1}`} {
		if code, _ := c.body("PUT", "/api/blocked", bad); code != 400 {
			t.Errorf("%.40s: %d", bad, code)
		}
	}
	if code, _ := e.anon().body("GET", "/api/blocked", ""); code != 401 {
		t.Errorf("signed out: %d", code)
	}
}

func TestTerms_AgesAndLanguages(t *testing.T) {
	_, c := shelf(t)
	var terms map[string][]termCount
	c.decode("GET", "/api/terms", "", &terms)
	count := func(list, name string) int {
		for _, x := range terms[list] {
			if x.Name == name {
				return x.Count
			}
		}
		return 0
	}
	if count("ages", "r18") != 1 || count("ages", "unknown") != 1 || count("langs", "ja") != 2 || count("langs", "zh-hant") != 1 || count("tags", "睡眠") != 2 {
		t.Fatalf("%+v", terms)
	}
}

func TestSavedSearches(t *testing.T) {
	e, c := shelf(t)
	var one savedSearch
	if code := c.sendJSON("PUT", "/api/searches", map[string]any{"name": " Rain ", "search": map[string]any{"q": "a"}}, &one); code != 200 || one.Name != "Rain" {
		t.Fatalf("%d %+v", code, one)
	}
	first := one.ID
	c.sendJSON("PUT", "/api/searches", map[string]any{"name": "rain", "search": map[string]any{"q": "b"}}, &one)
	var list []savedSearch
	c.decode("GET", "/api/searches", "", &list)
	if len(list) != 1 || list[0].ID != first || string(list[0].Search) != `{"q":"b"}` {
		t.Fatalf("the same name replaces: %+v", list)
	}
	id := "/api/searches/" + url.PathEscape(itoa(first))
	other := e.user("other")
	if other.decode("GET", "/api/searches", "", &list); len(list) != 0 {
		t.Fatal("another user sees it")
	}
	if code, _ := other.body("DELETE", id, ""); code != 404 {
		t.Fatalf("another user deletes it: %d", code)
	}
	for _, bad := range []string{`{"name":"","search":{}}`, `{"name":"x"}`, `{"name":"x","search":null}`, `{"name":"x","search":[1]}`, `{"name":"x","search":{"q":"` + strings.Repeat("y", maxSavedSize) + `"}}`} {
		if code, _ := c.body("PUT", "/api/searches", bad); code != 400 {
			t.Errorf("%.40s: %d", bad, code)
		}
	}
	if code, _ := c.body("DELETE", id, ""); code != 204 {
		t.Fatal(code)
	}
	if code, _ := c.body("DELETE", id, ""); code != 404 {
		t.Fatal(code)
	}
}

func TestAdult(t *testing.T) {
	e, c := shelf(t)
	e.add("RJ000009 name", "dir", 0, 1, false, "")
	e.add("SSIS-001.mp4", "video", 1, 1, false, "")
	if _, err := e.db.Exec(`INSERT INTO works(root,rel,state,source,code,checked_at) VALUES('media','SSIS-001.mp4','none','r18','SSIS-001',1)`); err != nil {
		t.Fatal(err)
	}
	id := e.add("ASMR/A/folder.jpg", "image", 1, 1, false, "")
	ok := e.add("ASMR/B/folder.jpg", "image", 1, 1, false, "")
	var out struct {
		IDs   []int64
		Paths []string
	}
	ask := map[string]any{"ids": []int64{id, ok, 999999}, "paths": []string{
		"media/ASMR",             // only a shelf
		"media/ASMR/A",           // rated adult
		"media/ASMR/A/mp3/1.mp3", // a track of it
		"media/ASMR/B/b.mp3",     // for all ages
		"media/ASMR/C",           // found, no rating known
		"media/ASMR/Unknown",     // not looked up yet
		"media/RJ000009 name", "media/SSIS-001.mp4", "media/Films/film.mkv", "media", ""}}
	if code := c.sendJSON("POST", "/api/adult", ask, &out); code != 200 {
		t.Fatal(code)
	}
	want := []string{"media/ASMR/A", "media/ASMR/A/mp3/1.mp3", "media/ASMR/C", "media/ASMR/Unknown", "media/RJ000009 name", "media/SSIS-001.mp4"}
	if !reflect.DeepEqual(out.Paths, want) || !reflect.DeepEqual(out.IDs, []int64{id}) {
		t.Fatalf("%+v", out)
	}
	if code := c.sendJSON("POST", "/api/adult", map[string]any{"ids": make([]int64, maxAdultAsk+1)}, nil); code != 400 {
		t.Fatalf("too many: %d", code)
	}
}

func TestFolderLengths(t *testing.T) {
	e, c := shelf(t)
	id := func(rel string) (n int64) {
		if err := e.db.QueryRow(`SELECT id FROM files WHERE rel=?`, rel).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	a, f := id("ASMR/A"), id("Films/film.mkv")
	var out struct{ Ms map[string]int64 }
	if code := c.sendJSON("POST", "/api/lengths", map[string]any{"ids": []int64{a, f}}, &out); code != 200 || !reflect.DeepEqual(out.Ms, map[string]int64{itoa(a): 45 * 60000}) {
		t.Fatalf("%d %+v", code, out)
	}
	// Adding up in one pass over all files gives the same.
	dirs := []folderRef{{a, "media", "ASMR/A"}, {id("ASMR"), "media", "ASMR"}}
	few, err := e.deps.lengths(t.Context(), dirs)
	if err != nil {
		t.Fatal(err)
	}
	for i := range lengthsEach {
		dirs = append(dirs, folderRef{int64(-1 - i), "media", "none" + itoa(int64(i))})
	}
	many, err := e.deps.lengths(t.Context(), dirs)
	if err != nil || !reflect.DeepEqual(few, many) {
		t.Fatalf("%v %v %v", few, many, err)
	}
}
