package metadata

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/davidho/media-explorer/internal/db"
	"github.com/davidho/media-explorer/internal/events"
	"github.com/davidho/media-explorer/internal/idle"
)

func TestCodes(t *testing.T) {
	for in, want := range map[string]string{
		"RJ01394299": "RJ01394299", "[RJ255000] title": "RJ255000", "rj255000_wav": "RJ255000", "RE255000": "RJ255000",
		"R123456": "RJ123456", "R01394299": "RJ01394299", "R123456 notes": "", "RJ12345": "", "RJ1234567": "", "XRJ255000": "", "title": "",
	} {
		if got := ASMRCode(in); got != want {
			t.Errorf("ASMRCode(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"R123456 title": "RJ123456", "題名【R01394299】": "RJ01394299", "R123456耳かき": "RJ123456", "RJ255000 R123456": "RJ255000",
		"R20240101 trip": "", "R1234567 x": "", "HDR123456 x": "", "R123456b x": "",
	} {
		if got := LooseASMRCode(in); got != want {
			t.Errorf("LooseASMRCode(%q) = %q, want %q", in, got, want)
		}
	}
	for _, c := range []struct {
		in    string
		loose bool
		want  string
	}{
		{"SSIS-001", false, "SSIS-001"}, {"hhd800.com@ssis-001-C", false, "SSIS-001"}, {"[abc] IPX-177 1080p", false, "IPX-177"},
		{"IMG-0001", false, ""}, {"DSC-1234", false, ""}, {"Movie 2020-12", false, ""}, {"VID-20200101", false, ""},
		{"ssis001", false, ""}, {"ssis001", true, "SSIS-001"}, {"track001", true, ""}, {"video001", true, ""},
		{"Show - S01E01 - Pilot WEBDL-1080p", false, ""}, {"HDTV-720p", false, ""}, {"Remux-2160p", false, ""}, {"Foo-1080p", false, ""},
		{"Trip-2019", false, ""}, {"ABC-2019", false, ""}, {"ABC-2019", true, "ABC-2019"}, {"SSIS-720 1080p", false, "SSIS-720"},
	} {
		if got := JAVCode(c.in, c.loose); got != c.want {
			t.Errorf("JAVCode(%q, %v) = %q, want %q", c.in, c.loose, got, c.want)
		}
	}
}

func TestDisplay(t *testing.T) {
	for _, c := range []struct {
		name  string
		isDir bool
		code  string
		want  string
	}{
		{"RJ01394299", true, "RJ01394299", "Title"}, {"R01394299", true, "RJ01394299", "Title"}, {"[RJ01394299]", true, "RJ01394299", "Title"},
		{"RJ01394299 my notes", true, "RJ01394299", ""}, {"刺青極妻", true, "RJ01394299", ""},
		{"ssis-001.mp4", false, "SSIS-001", "SSIS-001 Title"}, {"SSIS-001 cut.mp4", false, "SSIS-001", ""},
	} {
		if got := Display(c.name, c.isDir, c.code, "Title"); got != c.want {
			t.Errorf("Display(%q) = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestQueryAndMatch(t *testing.T) {
	for in, want := range map[string]string{
		"刺青極妻、淫罪奉仕":         "刺青極妻、淫罪奉仕",
		"【贖罪×凌○】刺青極妻、淫罪奉仕":  "刺青極妻、淫罪奉仕",
		"【ぜんぶ括弧のなか】":        "ぜんぶ括弧のなか",
		"甘い○○のながいおはなし(WAV)": "のながいおはなし",
		"ab":    "",
		"mp3":   "",
		"02_本編": "",
		"SEなし":  "",
		"○○○":   "",
	} {
		if got := Query(in); got != want {
			t.Errorf("Query(%q) = %q, want %q", in, got, want)
		}
	}
	const real = "【贖罪×凌辱】刺青極妻、淫罪奉仕"
	for _, c := range []struct {
		name string
		want matchKind
	}{
		{"刺青極妻、淫罪奉仕", coreMatch},
		{"【贖罪×凌○】刺青極妻、淫罪奉仕", fullMatch},
		{"【別の作品】刺青極妻、淫罪奉仕", coreMatch},
		{"刺青極妻、淫罪奉仕2", noMatch}, // a sequel is another work
		{"刺青", noMatch},
		{"mp3", noMatch},
	} {
		if got := match(c.name, real); got != c.want {
			t.Errorf("match(%q) = %v, want %v", c.name, got, c.want)
		}
	}
	long := "とてもとてもながいさくひんのなまえ"
	if h, ok := bestHit("サークル名 "+long, []hit{{"RJ1", long}, {"RJ2", "ほかの"}}); !ok || h.code != "RJ1" {
		t.Errorf("title inside the name: %v %v", h, ok)
	}
	if _, ok := bestHit(long, []hit{{"RJ1", long + " 前編"}, {"RJ2", long + " 後編"}}); ok {
		t.Error("two equally good part matches must not be guessed between")
	}
	parts := []hit{{"RJ1", "ながい耳かきのおはなし（前編）"}, {"RJ2", "ながい耳かきのおはなし（後編）"}}
	if h, ok := bestHit("ながい耳かきのおはなし（後編）", parts); !ok || h.code != "RJ2" {
		t.Errorf("second part: %v %v", h, ok)
	}
	if h, ok := bestHit("ながい耳かきのおはなし", parts); ok {
		t.Errorf("guessed %v", h)
	}
	if h, ok := bestHit("耳かき", []hit{{"RJ1", "【特価】耳かき"}}); ok {
		t.Errorf("too short to be sure, got %v", h)
	}
	if h, ok := bestHit("ながい耳かきのおはなし", []hit{{"RJ1", "【日本語版】ながい耳かきのおはなし"}, {"RJ2", "【日本語版】ながい耳かきのおはなし"}}); !ok || h.code != "RJ1" {
		t.Errorf("editions of one work: %v %v", h, ok)
	}
}

func TestFolderWords(t *testing.T) {
	for name, want := range map[string]bool{"ASMR": true, "My ASMR 2": true, "ASMR作品": true, "asmr_jp": true, "【ASMR】耳かき": false, "[ASMR] x": false, "PlasmASMR": false} {
		if got := holds(name, []string{"asmr"}); got != want {
			t.Errorf("holds(%q) = %v", name, got)
		}
	}
	if holds("Java", []string{"jav"}) || !holds("JAV", []string{"jav"}) || !holds("Java JAV", []string{"jav"}) {
		t.Error("jav as a word")
	}
}

// site fakes both web sites.
type site struct {
	*httptest.Server
	calls []string
	deny  bool
}

func newSite(t *testing.T) *site {
	s := &site{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.calls = append(s.calls, r.URL.Path+"?"+r.URL.RawQuery)
		p := r.URL.Path
		q := r.URL.Query()
		switch {
		case s.deny || strings.HasPrefix(p, "/deny"):
			w.WriteHeader(403)
		case strings.Contains(p, "/product.json"):
			if q.Get("workno") != "RJ01394299" {
				w.Write([]byte("[]"))
				return
			}
			g := `{"name":"人妻","id":219}`
			if q.Get("locale") == "en_US" {
				g = `{"name":"Married Woman","id":219}`
			}
			w.Write([]byte(`[{"workno":"RJ01394299","work_name":"【贖罪×凌辱】刺青極妻、淫罪奉仕","maker_name":"ゆずゆず製作所","regist_date":"2025-05-23 00:00:00",
				"rate_average_star":"45","age_category":3,"options":"SND#JPN#TRI","genres":[` + g + `],"creaters":{"voice_by":[{"name":"佐々木サキ"}],"created_by":[{"name":"甘海老"}],"scenario_by":[{"name":"甘海老"},{"name":"龍生"}],"illust_by":[{"name":"oekakizuki"}],"music_by":[{"name":"音の人"}]}}]`))
		case strings.Contains(p, "/fsr/ajax/") && strings.Contains(r.RequestURI, "%20"): // as the real one does
			w.WriteHeader(403)
		case strings.Contains(p, "/fsr/ajax/"):
			res := ""
			if strings.Contains(p, "刺青極妻") && strings.Contains(p, "/maniax/") {
				res = `<a href="https://www.dlsite.com/maniax/work/=/product_id/RJ01394299.html" title="【贖罪×凌○】刺青極妻、淫罪奉仕">x</a>`
			}
			b, _ := json.Marshal(map[string]string{"search_result": res})
			w.Write(b)
		case strings.Contains(p, "dvd_id=SSIS-001"):
			w.Write([]byte(`{"content_id":"ssis00001"}`))
		case strings.Contains(p, "combined=ssis00001"):
			w.Write([]byte(`{"content_id":"ssis00001","title_en":"First","title_ja":"最初","release_date":"2021-02-19","maker_name_en":"S1",
				"actresses":[{"name_kanji":"葵つかさ","name_romaji":"Tsukasa Aoi"}],"categories":[{"name_en":"Drama","name_ja":"ドラマ"}]}`))
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func newService(t *testing.T) (*Service, *site) {
	d, err := db.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	web := newSite(t)
	c := NewClient(nil)
	c.Gap, c.DLsite, c.R18 = 0, web.URL, web.URL
	return &Service{DB: d, C: c, Bus: events.NewBus(), ASMRNames: []string{"asmr"}, JAVNames: []string{"jav"}}, web
}

func (s *Service) add(t *testing.T, kind string, rels ...string) {
	t.Helper()
	for _, rel := range rels {
		name := rel[strings.LastIndexByte(rel, '/')+1:]
		if _, err := s.DB.Exec(`INSERT INTO files(root,rel,parent_rel,name,is_dir,kind) VALUES('m',?,?,?,?,?)`,
			rel, parent(rel), name, kind == "dir", kind); err != nil {
			t.Fatal(err)
		}
	}
}

func (s *Service) state(t *testing.T) map[string]string {
	t.Helper()
	rows, err := s.DB.Query(`SELECT rel, state, code FROM works`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var rel, st, code string
		if err := rows.Scan(&rel, &st, &code); err != nil {
			t.Fatal(err)
		}
		out[rel] = strings.TrimSpace(st + " " + code)
	}
	return out
}

func TestPass_FindsWorks(t *testing.T) {
	s, web := newService(t)
	s.add(t, "dir", "ASMR", "ASMR/刺青極妻、淫罪奉仕", "ASMR/刺青極妻、淫罪奉仕/本編トラック", "ASMR/ゆずゆず製作所", "ASMR/ゆずゆず製作所/【贖罪×凌○】刺青極妻、淫罪奉仕",
		"ASMR/pictures only", "Music", "Music/Private Album Name", "R01394299", "JAV", "JAV/SSIS-001", "Home")
	s.add(t, "audio", "ASMR/刺青極妻、淫罪奉仕/本編トラック/1.mp3", "ASMR/ゆずゆず製作所/【贖罪×凌○】刺青極妻、淫罪奉仕/1.mp3", "Music/Private Album Name/1.mp3", "R01394299/1.mp3")
	s.add(t, "video", "JAV/SSIS-001/movie.mp4", "JAV/ssis001.mkv", "Home/IMG-0001.mp4", "Home/birthday.mp4")
	if _, err := s.pass(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"ASMR/刺青極妻、淫罪奉仕":                "ok RJ01394299",
		"ASMR/ゆずゆず製作所":                  "none", // a circle's folder: the one inside is the work
		"ASMR/ゆずゆず製作所/【贖罪×凌○】刺青極妻、淫罪奉仕": "ok RJ01394299",
		"R01394299":              "ok RJ01394299",
		"JAV/SSIS-001":           "ok SSIS-001",
		"JAV/SSIS-001/movie.mp4": "ok SSIS-001",
		"JAV/ssis001.mkv":        "ok SSIS-001",
	}
	if got := s.state(t); !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %v\nwant %v", got, want)
	}
	jav := 0
	for _, c := range web.calls {
		u, _ := url.PathUnescape(c)
		if strings.Contains(u, "Private") || strings.Contains(u, "birthday") || strings.Contains(u, "IMG") {
			t.Errorf("sent out %q", u)
		}
		if strings.Contains(u, "dvd_id") {
			jav++
		}
	}
	if jav != 1 {
		t.Errorf("%d lookups of one JAV code", jav)
	}
	w, err := s.known("RJ01394299")
	if err != nil {
		t.Fatal(err)
	}
	if w.Released != "2025-05-23" || w.Rating != 4.5 || !reflect.DeepEqual(w.Terms, []Term{
		{KindTag, "Married Woman", "人妻"}, {KindAuthor, "甘海老", ""}, {KindScenario, "甘海老", ""}, {KindScenario, "龍生", ""},
		{KindIllust, "oekakizuki", ""}, {KindActor, "佐々木サキ", ""}, {KindMusic, "音の人", ""}, {KindMaker, "ゆずゆず製作所", ""}}) {
		t.Fatalf("work %+v", w)
	}
	// Nothing is asked twice.
	n := len(web.calls)
	if _, err := s.pass(context.Background()); err != nil || len(web.calls) != n {
		t.Fatalf("second pass: %v, %d calls more", err, len(web.calls)-n)
	}
}

func TestPass_RefusalRecordsNothing(t *testing.T) {
	s, web := newService(t)
	web.deny = true
	s.add(t, "dir", "ASMR", "ASMR/刺青極妻、淫罪奉仕")
	s.add(t, "audio", "ASMR/刺青極妻、淫罪奉仕/1.mp3")
	if _, err := s.pass(context.Background()); !errors.Is(err, ErrRefused) {
		t.Fatalf("err %v", err)
	}
	if got := s.state(t); len(got) != 0 {
		t.Fatalf("recorded %v", got)
	}
}

func TestSetCode_WinsOverAutomatic(t *testing.T) {
	s, _ := newService(t)
	s.add(t, "dir", "ASMR", "ASMR/unknown name")
	s.add(t, "audio", "ASMR/unknown name/1.mp3")
	ctx := context.Background()
	if _, err := s.pass(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.SetCode(ctx, "m", "ASMR/unknown name", "rj01394299"); err != nil {
		t.Fatal(err)
	}
	if err := s.save("m", "ASMR/unknown name", Work{}, "none", false); err != nil {
		t.Fatal(err)
	}
	if got := s.state(t)["ASMR/unknown name"]; got != "ok RJ01394299" {
		t.Fatalf("after an automatic save: %q", got)
	}
	if w, _ := s.known("RJ01394299"); len(w.Terms) != 8 {
		t.Fatalf("terms lost: %+v", w)
	}
	if err := s.SetCode(ctx, "m", "ASMR/unknown name", "RJ999999"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown code: %v", err)
	}
	if err := s.SetCode(ctx, "m", "ASMR/unknown name", ""); err != nil {
		t.Fatal(err)
	}
	if list, err := s.targets(ctx); err != nil || len(list) != 0 {
		t.Fatalf("cleared by hand, yet looked up again: %v %v", list, err)
	}
}

func TestClient_ProxyWhenRefused(t *testing.T) {
	web := newSite(t)
	web.deny = true
	proxied := 0
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxied++
		if r.Header.Get("Proxy-Authorization") == "" {
			w.WriteHeader(407)
			return
		}
		w.Write([]byte(`{"content_id":""}`))
	}))
	defer proxy.Close()
	pu, _ := url.Parse(proxy.URL)
	pu.User = url.UserPassword("u", "p@ss!")
	c := NewClient(pu)
	c.Gap, c.R18 = 0, web.URL
	for range 2 {
		if _, err := c.JAVByCode(context.Background(), "SSIS-001"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("err %v", err)
		}
	}
	if len(web.calls) != 1 || proxied != 2 {
		t.Fatalf("direct %d, proxied %d: the proxy should be asked first once it helped", len(web.calls), proxied)
	}
	proxy.Close()
	_, err := NewClient(pu).try(context.Background(), NewClient(pu).Proxy(), web.URL)
	if err == nil || strings.Contains(err.Error(), "p@ss") || strings.Contains(err.Error(), "p%40ss") {
		t.Fatalf("error %v", err)
	}
}

func TestPass_OrdinaryVideosAreLeftAlone(t *testing.T) {
	s, web := newService(t)
	s.add(t, "dir", "TV", "TV/Show", "Trip-2019", "Java", "Holiday", "Holiday/ABC-123")
	s.add(t, "video", "TV/Show/Show - S01E01 - Pilot WEBDL-1080p.mkv", "TV/Show/Show - S01E02 HDTV-720p.mkv", "Trip-2019/a.mp4", "Java/java101.mp4", "Holiday/ABC-123/beach.mp4")
	if _, err := s.pass(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(web.calls) != 0 {
		t.Fatalf("sent out %v", web.calls)
	}
}

func TestPass_WorkWithTheWordInItsTitle(t *testing.T) {
	s, web := newService(t)
	s.add(t, "dir", "ASMR", "ASMR/【ASMR】ながいながいおはなし", "ASMR/ASMR なまえ その二", "ASMR/ASMR なまえ その二/mp3")
	s.add(t, "audio", "ASMR/【ASMR】ながいながいおはなし/01 はじまりの音.mp3", "ASMR/ASMR なまえ その二/mp3/01 おやすみなさい.mp3", "ASMR/ひとつだけの作品.mp3")
	if _, err := s.pass(context.Background()); err != nil {
		t.Fatal(err)
	}
	all, _ := url.PathUnescape(strings.Join(web.calls, " "))
	for _, want := range []string{"ながいながいおはなし", "なまえ", "ひとつだけの作品"} {
		if !strings.Contains(all, want) {
			t.Errorf("%s was not looked up: %s", want, all)
		}
	}
	for _, no := range []string{"はじまりの音", "おやすみなさい", "mp3"} {
		if strings.Contains(all, no) {
			t.Errorf("%s was looked up", no)
		}
	}
}

func TestPass_SharesMissesAndGoesOnWithTheOtherSite(t *testing.T) {
	s, web := newService(t)
	s.add(t, "video", "x/QQQ-404 a.mp4", "x/QQQ-404 b.mp4", "x/QQQ-404 c.mp4", "x/SSIS-001.mp4")
	s.add(t, "dir", "ASMR", "ASMR/さくひんのなまえいち", "ASMR/さくひんのなまえに", "ASMR/さくひんのなまえさん", "ASMR/さくひんのなまえよん", "ASMR/さくひんのなまえご")
	for _, n := range []string{"いち", "に", "さん", "よん", "ご"} {
		s.add(t, "audio", "ASMR/さくひんのなまえ"+n+"/1.mp3")
	}
	// DLsite refuses; r18 answers.
	s.C.DLsite = web.URL + "/deny"
	settled, err := s.pass(context.Background())
	if !errors.Is(err, ErrRefused) || settled != 4 {
		t.Fatalf("settled %d, err %v", settled, err)
	}
	asked, denied := 0, 0
	for _, c := range web.calls {
		if strings.Contains(c, "QQQ-404") {
			asked++
		}
		if strings.HasPrefix(c, "/deny") {
			denied++
		}
	}
	if asked != 1 || denied != maxFails {
		t.Errorf("one missing code asked %d times, the refusing site %d times", asked, denied)
	}
}

func TestClient_DLsiteAlwaysThroughTheProxy(t *testing.T) {
	web := newSite(t)
	proxied := []string{}
	down := false
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxied = append(proxied, r.URL.Path)
		if down {
			w.WriteHeader(502)
			return
		}
		w.Write([]byte(`[{"workno":"RJ01394299","work_name":"x"}]`))
	}))
	defer proxy.Close()
	pu, _ := url.Parse(proxy.URL)
	c := NewClient(pu)
	c.Gap, c.DLsite, c.R18 = 0, web.URL+"/dl", web.URL
	if _, err := c.ASMRByCode(context.Background(), "RJ01394299"); err != nil {
		t.Fatal(err)
	}
	if len(web.calls) != 0 || len(proxied) != 2 {
		t.Fatalf("direct %v, proxied %v", web.calls, proxied)
	}
	// Not even when the proxy is down.
	down = true
	if _, err := c.ASMRByCode(context.Background(), "RJ01394299"); !errors.Is(err, ErrRefused) || len(web.calls) != 0 {
		t.Fatalf("err %v, direct %v", err, web.calls)
	}
	// The other site still goes directly first.
	if _, err := c.JAVByCode(context.Background(), "SSIS-001"); err != nil || len(web.calls) == 0 {
		t.Fatalf("r18: %v, direct %v", err, web.calls)
	}
}

func TestPass_WorksFoundBeforeGetTheirCredits(t *testing.T) {
	s, web := newService(t)
	s.add(t, "dir", "ASMR", "ASMR/RJ01394299", "ASMR/mine", "ASMR/RJ00000404", "ASMR/gone")
	s.add(t, "audio", "ASMR/RJ01394299/1.mp3", "ASMR/mine/1.mp3", "ASMR/RJ00000404/1.mp3")
	if _, err := s.DB.Exec(`INSERT INTO works(root, rel, state, source, code, title, manual, checked_at) VALUES
		('m','ASMR/RJ01394299','ok','dlsite','RJ01394299','old',0,1), ('m','ASMR/mine','ok','dlsite','RJ01394299','old',1,1),
		('m','ASMR/RJ00000404','ok','dlsite','RJ00000404','no longer sold',0,1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(`UPDATE works SET root=(SELECT root FROM files LIMIT 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pass(context.Background()); err != nil {
		t.Fatal(err)
	}
	var n, manual int
	s.DB.QueryRow(`SELECT COUNT(*) FROM work_terms WHERE kind='illust' AND name='oekakizuki'`).Scan(&n)
	s.DB.QueryRow(`SELECT COUNT(*) FROM works WHERE manual=1 AND rel='ASMR/mine' AND title<>'old'`).Scan(&manual)
	var age, langs string
	s.DB.QueryRow(`SELECT age, langs FROM work_facts WHERE code='RJ01394299'`).Scan(&age, &langs)
	if age != AgeAdult || langs != ",ja," {
		t.Errorf("facts: %q %q", age, langs)
	}
	if n != 2 || manual != 1 {
		t.Errorf("credits on %d works, typed-in one kept: %d", n, manual)
	}
	var title string
	s.DB.QueryRow(`SELECT title FROM works WHERE code='RJ00000404' AND state='ok'`).Scan(&title)
	if title != "no longer sold" {
		t.Errorf("a work no longer sold lost its details: %q", title)
	}
	asked := len(web.calls)
	if _, err := s.pass(context.Background()); err != nil || len(web.calls) != asked {
		t.Errorf("asked again: %v %v", err, web.calls[asked:])
	}
}

func TestRefresh_LeavesACorrectionAlone(t *testing.T) {
	for _, code := range []string{"", "SSIS-001"} {
		s, _ := newService(t)
		s.add(t, "dir", "ASMR", "ASMR/mine")
		if err := s.SetCode(context.Background(), "m", "ASMR/mine", "RJ01394299"); err != nil {
			t.Fatal(err)
		}
		s.DB.Exec(`UPDATE works SET details=0`)
		// The user changes it after the list was made, before its turn comes.
		if err := s.SetCode(context.Background(), "m", "ASMR/mine", code); err != nil {
			t.Fatal(err)
		}
		if err := s.lookup(context.Background(), target{root: "m", rel: "ASMR/mine", code: "RJ01394299", source: "dlsite", refresh: true, manual: true}); err != nil {
			t.Fatal(err)
		}
		var got string
		s.DB.QueryRow(`SELECT code FROM works WHERE rel='ASMR/mine'`).Scan(&got)
		if got != code {
			t.Errorf("changed to %q, the refresh made it %q", code, got)
		}
	}
}

func TestLookup_MovedWorkThatIsNoLongerSold(t *testing.T) {
	s, _ := newService(t)
	s.add(t, "dir", "ASMR", "ASMR/new", "ASMR/new/RJ00000404")
	s.add(t, "audio", "ASMR/new/RJ00000404/1.mp3")
	if _, err := s.DB.Exec(`INSERT INTO works(root, rel, state, source, code, title, checked_at) VALUES('m','ASMR/RJ00000404','ok','dlsite','RJ00000404','kept',1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pass(context.Background()); err != nil {
		t.Fatal(err)
	}
	var title string
	s.DB.QueryRow(`SELECT title FROM works WHERE rel='ASMR/new/RJ00000404' AND state='ok'`).Scan(&title)
	if title != "kept" {
		t.Errorf("the moved work lost its details: %q", title)
	}
}

func TestPass_WaitsWhileTheAppIsUsed(t *testing.T) {
	s, web := newService(t)
	s.add(t, "dir", "ASMR", "ASMR/R01394299 わたしの題名", "Music", "Music/Album [r394299]")
	s.add(t, "audio", "ASMR/R01394299 わたしの題名/1.mp3", "Music/Album [r394299]/1.mp3")
	s.Idle = idle.New(time.Hour)
	s.Idle.Touch()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := s.pass(ctx); err == nil || len(web.calls) != 0 {
		t.Fatalf("looked up while the app was in use: %v %v", err, web.calls)
	}
	s.Idle = nil
	if _, err := s.pass(context.Background()); err != nil {
		t.Fatal(err)
	}
	// The bare number counts inside a longer name too, but only below an ASMR folder.
	if got, want := s.state(t), map[string]string{"ASMR/R01394299 わたしの題名": "ok RJ01394299"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
