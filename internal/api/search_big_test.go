package api

import (
	"fmt"
	"math/rand"
	"net/http/httptest"
	"net/url"
	"testing"
)

// bigLibrary fills the database with about 120,000 files: 7,000 works of a
// dozen tracks each, some with lyrics, 60 tags, 900 voices and 1,500 circles,
// a tenth of it rated, played and finished by user 1.
func (e *env) bigLibrary() {
	e.t.Helper()
	tx, err := e.db.Begin()
	if err != nil {
		e.t.Fatal(err)
	}
	defer tx.Rollback()
	ex := func(q string, a ...any) {
		if _, err := tx.Exec(q, a...); err != nil {
			e.t.Fatal(err)
		}
	}
	rnd := rand.New(rand.NewSource(1))
	file := func(rel, parent, name, kind string, ms int) {
		ex(`INSERT INTO files(root,rel,parent_rel,name,is_dir,kind,size,mtime,duration_ms,probed_mtime,added_at) VALUES('media',?,?,?,?,?,?,1,?,1,?)`,
			rel, parent, name, kind == "dir", kind, rnd.Intn(1e8), ms, 1+rnd.Intn(1e9))
	}
	file("ASMR", "", "ASMR", "dir", 0)
	for i := range 7000 {
		code := fmt.Sprintf("RJ%08d", 1000000+i)
		name := fmt.Sprintf("%s 図書館の静かな夜 第%d話", code, i)
		dir := "ASMR/" + name
		file(dir, "ASMR", name, "dir", 0)
		file(dir+"/folder.jpg", dir, "folder.jpg", "image", 0)
		sub := dir + "/mp3"
		file(sub, dir, "mp3", "dir", 0)
		for t := range 6 {
			track := fmt.Sprintf("%02d トラック", t+1)
			file(sub+"/"+track+".mp3", sub, track+".mp3", "audio", 60000+rnd.Intn(1800000))
			if i%3 == 0 {
				file(sub+"/"+track+".lrc", sub, track+".lrc", "subtitle", 0)
			}
			file(dir+"/"+track+".wav", dir, track+".wav", "audio", 60000+rnd.Intn(1800000))
		}
		ex(`INSERT INTO works(root,rel,state,source,code,title,released,rating,checked_at,search,details) VALUES('media',?,'ok','dlsite',?,?,?,?,1,me_fold(?),3)`,
			dir, code, name, fmt.Sprintf("20%02d-%02d-01", 10+rnd.Intn(16), 1+rnd.Intn(12)), float64(rnd.Intn(26)+25)/10, name)
		ex(`INSERT INTO work_facts(code,age,langs) VALUES(?,?,?)`, code, []string{"adult", "adult", "all", "r15", ""}[rnd.Intn(5)], []string{",ja,", ",ja,zh-hant,", ",en,"}[rnd.Intn(3)])
		for t := range 10 {
			n := rnd.Intn(60)
			ex(`INSERT OR IGNORE INTO work_terms(root,rel,kind,name,alt,pos) VALUES('media',?,'tag',?,?,?)`, dir, fmt.Sprintf("Tag %d", n), fmt.Sprintf("タグ%d", n), t)
		}
		ex(`INSERT INTO work_terms(root,rel,kind,name,pos) VALUES('media',?,'actor',?,20)`, dir, fmt.Sprintf("声優%d", rnd.Intn(900)))
		ex(`INSERT INTO work_terms(root,rel,kind,name,pos) VALUES('media',?,'maker',?,21)`, dir, fmt.Sprintf("サークル%d", rnd.Intn(1500)))
		if i%10 == 0 {
			ex(`INSERT INTO ratings(user_id,root,rel,stars) VALUES(1,'media',?,?)`, dir, 1+rnd.Intn(5))
			ex(`INSERT INTO watch_progress(user_id,root,rel,position_ms,duration_ms,updated_at) VALUES(1,'media',?,20000,60000,1)`, sub+"/01 トラック.mp3")
			for t := range 6 {
				ex(`INSERT INTO watched(user_id,root,rel,watched_at) VALUES(1,'media',?,1)`, fmt.Sprintf("%s/%02d トラック.wav", dir, t+1))
			}
		}
	}
	if err := tx.Commit(); err != nil {
		e.t.Fatal(err)
	}
}

var bigQueries = []string{
	"/api/search?q=静かな", "/api/search?q=静か", "/api/search?q=图书馆&sort=rating&order=desc", "/api/search?q=RJ01003",
	"/api/search?tag=タグ3&tag=タグ5", "/api/search?any=tag&tag=タグ3&tag=タグ5&notag=タグ7", "/api/search?actor=声優7",
	"/api/search?age=adult&sort=released&order=desc", "/api/search?age=adult&kind=audio", "/api/search?lang=ja&rating=4.5&sort=random&seed=7",
	"/api/search?progress=started", "/api/search?progress=finished&kind=audio", "/api/search?progress=new",
	"/api/search?minutes=30&minutesTo=60", "/api/search?age=all&sort=duration&order=desc", "/api/search?subs=1", "/api/search?stars=4&sort=stars",
	"/api/terms",
}

// BenchmarkSearch_100k measures whole requests:
//
//	go test -run ^$ -bench Search_100k -benchtime 3x ./internal/api
func BenchmarkSearch_100k(b *testing.B) {
	e := newEnvWith(b, false, nil)
	c := e.login()
	e.bigLibrary()
	at, _ := url.Parse(e.srv.URL)
	cookies := c.hc.Jar.Cookies(at)
	h := e.srv.Config.Handler
	run := func(name string) {
		for _, q := range bigQueries {
			path, query, _ := cut(q)
			b.Run(name+q[5:], func(b *testing.B) {
				for b.Loop() {
					req := httptest.NewRequest("GET", path, nil)
					req.URL.RawQuery = query
					for _, ck := range cookies {
						req.AddCookie(ck)
					}
					rec := httptest.NewRecorder()
					h.ServeHTTP(rec, req)
					if rec.Code != 200 {
						b.Fatal(rec.Code, rec.Body.String())
					}
				}
			})
		}
	}
	run("")
	c.do("PUT", "/api/blocked", `{"tag":"タグ9","blocked":true}`).Body.Close()
	run("blocklist/")
}

// cut splits an address, with its values escaped.
func cut(q string) (path, query string, err error) {
	u, err := url.Parse(q)
	if err != nil {
		return "", "", err
	}
	v, err := url.ParseQuery(u.RawQuery)
	return u.Path, v.Encode(), err
}
