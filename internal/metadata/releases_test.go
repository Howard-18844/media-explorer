package metadata

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/davidho/media-explorer/internal/db"
)

// dated is a made-up search result with the day it went on sale.
func dated(code, title, maker, day string) string {
	li := item(code, title, maker, "SOU", "ボイス・ASMR")
	return strings.TrimSuffix(li, "</li>") + `<dd class="sales_date">販売日: ` + day + `</dd></li>`
}

func TestReleases(t *testing.T) {
	defer func(d time.Duration) { releaseGap = d }(releaseGap)
	releaseGap = 0
	var asked []string
	pages := map[string]string{}
	status := http.StatusOK
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		res := ""
		for k, v := range pages {
			if strings.Contains(r.URL.Path, k) {
				res = v
			}
		}
		b, _ := json.Marshal(map[string]string{"search_result": res})
		w.Write(b)
	}))
	defer web.Close()
	d, err := db.Open(filepath.Join(t.TempDir(), "me.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	c := NewClient(nil)
	c.DLsite, c.Gap = web.URL, 0
	s := &Service{DB: d, C: c}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := d.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	rows := func(q string) (out []string) {
		t.Helper()
		r, err := d.Query(q)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		for r.Next() {
			var v string
			r.Scan(&v)
			out = append(out, v)
		}
		return out
	}
	follow := func(kind, name string) {
		exec(`INSERT INTO follows(user_id, kind, name, added_at) VALUES(1,?,?,?)`, kind, name, len(asked))
	}

	pages["/maniax/fsr"] = dated("RJ000002", "older", "Circle A", "2025年1月5日") + dated("RJ000009", "about Circle A", "Someone else", "2025年9月1日")
	pages["/home/fsr"] = dated("RJ01000003", "newer &amp; better", "Circle A", "2025年03月20日") + dated("RJ000002", "older", "Circle A", "2025年1月5日")
	follow(KindMaker, "Circle A")
	now := time.Now()
	pass := func(at time.Time, failing bool) {
		t.Helper()
		if err := s.releasePass(context.Background(), at); (err != nil) != failing {
			t.Fatal(err)
		}
	}
	pass(now, false)
	pass(now, false)
	if len(asked) != 2 || !strings.Contains(asked[0], "/maniax/fsr/") || !strings.Contains(asked[0], "/keyword/Circle+A/order/release_d/") {
		t.Fatalf("one ask of each shop: %v", asked)
	}
	got, err := c.NewWorks(context.Background(), KindMaker, "Circle A")
	cover := func(code string) string {
		return "/resize/images2/work/doujin/RJ1/" + code + "_img_main_240x240.jpg"
	}
	want := []Release{
		{"RJ01000003", "newer & better", "Circle A", "2025-03-20", cover("RJ01000003")},
		{"RJ000002", "older", "Circle A", "2025-01-05", cover("RJ000002")},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%v %+v", err, got)
	}
	// A voice actor is looked for in the whole of an item.
	if got, _ := c.NewWorks(context.Background(), KindActor, "声の人"); len(got) != 3 {
		t.Fatalf("by voice: %+v", got)
	}
	if got, _ := c.NewWorks(context.Background(), KindActor, "nobody"); len(got) != 0 {
		t.Fatalf("by another voice: %+v", got)
	}

	// Asked again a day later: the day a work was found stays.
	exec(`UPDATE releases SET found_at=5`)
	pass(now.Add(25*time.Hour), false)
	if got := rows(`SELECT code||' '||found_at FROM releases ORDER BY code`); !reflect.DeepEqual(got, []string{"RJ000002 5", "RJ01000003 5"}) {
		t.Fatal(got)
	}
	// A page laid out differently: nothing new, nothing lost, no error.
	pages["/maniax/fsr"], pages["/home/fsr"] = `<a href="/maniax/work/=/product_id/RJ000007.html" title="x">x</a>`, ""
	pass(now.Add(50*time.Hour), false)
	if got := rows(`SELECT code FROM release_of`); len(got) != 2 {
		t.Fatal(got)
	}
	// A request to slow down ends the pass; what was read stays.
	follow(KindMaker, "Circle B")
	status = http.StatusTooManyRequests
	before := len(asked)
	pass(now.Add(75*time.Hour), true)
	if len(asked) != before+1 || len(rows(`SELECT code FROM release_of`)) != 2 {
		t.Fatal(asked[before:])
	}
	status = http.StatusOK
	// Whoever wakes it, nothing is asked until the rest is over.
	follow(KindMaker, "Circle C")
	before = len(asked)
	pass(now.Add(75*time.Hour+30*time.Minute), false)
	if len(asked) != before {
		t.Fatal(asked[before:])
	}
	pass(now.Add(77*time.Hour), false)
	if len(asked) == before {
		t.Fatal("never asked again")
	}
	s.releasesNotBefore = time.Time{} // the rest of the test goes back in time

	// Unfollowed: gone once its day is over, and following again within the
	// day does not ask again.
	exec(`DELETE FROM follows`)
	exec(`UPDATE release_asks SET at=?`, now.UnixMilli())
	pass(now, false)
	follow(KindMaker, "Circle A")
	before = len(asked)
	pass(now.Add(time.Hour), false)
	if len(asked) != before || len(rows(`SELECT code FROM release_of`)) != 2 {
		t.Fatal(asked[before:])
	}
	exec(`DELETE FROM follows`)
	pass(now.Add(30*time.Hour), false)
	if got := rows(`SELECT code FROM releases UNION ALL SELECT name FROM release_asks`); len(got) != 0 {
		t.Fatal(got)
	}

	// The Japanese name of an actress known only from r18.dev is searched for.
	exec(`INSERT INTO works(root, rel, state, source, code, checked_at) VALUES('m','a','ok','r18','ABC-1',1),('m','b','ok','dlsite','RJ000002',1)`)
	exec(`INSERT INTO work_terms(root, rel, kind, name, alt, pos) VALUES('m','a','actor','Romaji','漢字',0),('m','b','maker','サークル','Circle En',0)`)
	for _, x := range [][3]string{{KindActor, "Romaji", "漢字"}, {KindMaker, "サークル", "サークル"}, {KindActor, "unknown", "unknown"}} {
		if got, err := s.searchName(x[0], x[1]); err != nil || got != x[2] {
			t.Fatal(x, got, err)
		}
	}
}
