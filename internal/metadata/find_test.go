package metadata

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// item is a search result as DLsite's page has it, cut down.
func item(code, title, maker, kind, kindName string) string {
	return `<li data-list_item_product_id="` + code + `"><thumb :thumb-candidates="['//img.dlsite.jp/resize/images2/work/doujin/RJ1/` + code + `_img_main_240x240.webp','//img.dlsite.jp/resize/images2/work/doujin/RJ1/` + code + `_img_main_240x240.jpg']" alt="x"></thumb>
		<div class="work_category type_` + kind + `"><a href="/x">` + kindName + `</a></div>
		<a data-component="t" href="https://www.dlsite.com/maniax/work/=/product_id/` + code + `.html" title="` + title + `">x</a>
		<dd class="maker_name"><a href="/y">` + maker + `</a><span>/</span><a href="/z">声の人</a></dd></li>`
}

func TestFind(t *testing.T) {
	var asked []string
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		asked = append(asked, p)
		res := ""
		switch {
		case strings.Contains(p, "/product.json"):
			if r.URL.Query().Get("workno") != "RJ01394299" {
				w.Write([]byte("[]"))
				return
			}
			w.Write([]byte(`[{"workno":"RJ01394299","work_name":"刺青極妻","maker_name":"ゆずゆず","work_type_string":"ボイス・ASMR","image_thumb":"//img.dlsite.jp/resize/images2/work/doujin/RJ1/RJ01394299_img_main_240x240.jpg"}]`))
			return
		case strings.Contains(p, "dvd_id=SSIS-001"):
			w.Write([]byte(`{"content_id":"ssis00001"}`))
			return
		case strings.Contains(p, "combined=ssis00001"):
			w.Write([]byte(`{"title_en":"First","maker_name_en":"S1"}`))
			return
		case strings.Contains(p, "/maniax/") && strings.Contains(p, "耳かき"):
			res = item("RJ000001", "耳かき &amp; 漫画", "A", "MNG", "マンガ") + item("RJ000002", "耳かき", "B&amp;C", "SOU", "ボイス・ASMR")
		case strings.Contains(p, "/home/") && strings.HasSuffix(p, "/keyword/やさしいおはなし/per_page/30"):
			res = item("RJ000003", "やさしいおはなし", "D", "SOU", "ボイス・ASMR")
		}
		b, _ := json.Marshal(map[string]string{"search_result": res})
		w.Write(b)
	}))
	defer web.Close()
	c := NewClient(nil)
	c.Gap, c.DLsite, c.R18 = 0, web.URL, web.URL
	find := func(q string) []Found {
		t.Helper()
		f, err := c.Find(context.Background(), q)
		if err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return f
	}

	got := find("耳かき")
	if len(got) != 2 || got[1].Title != "耳かき & 漫画" || got[1].Type != "マンガ" ||
		got[0] != (Found{"dlsite", "RJ000002", "耳かき", "B&C", "ボイス・ASMR", "/resize/images2/work/doujin/RJ1/RJ000002_img_main_240x240.jpg"}) {
		t.Fatalf("by title, sound works first: %+v", got)
	}
	// A folder's name: the part in brackets is dropped when the whole finds nothing.
	if got := find("【CV.だれか】やさしいおはなし"); len(got) != 1 || got[0].Code != "RJ000003" {
		t.Fatalf("by folder name: %+v", got)
	}
	for _, q := range []string{"RJ01394299", "R01394299", "ＲＪ01394299 "} {
		if got := find(q); len(got) != 1 || got[0].Title != "刺青極妻" || got[0].Cover == "" || got[0].Type == "" {
			t.Fatalf("by code %s: %+v", q, got)
		}
	}
	if got := find("ssis-001"); len(got) != 1 || got[0].Source != "r18" || got[0].Code != "SSIS-001" || got[0].Maker != "S1" {
		t.Fatalf("JAV code: %+v", got)
	}
	if got := find("RJ99999999"); len(got) != 0 {
		t.Fatalf("unknown code: %+v", got)
	}
	if got := find("なにもない"); len(got) != 0 {
		t.Fatalf("nothing: %+v", got)
	}
	web.Close()
	if _, err := c.Find(context.Background(), "耳かき"); !errors.Is(err, ErrRefused) {
		t.Fatalf("site down: %v", err)
	}
}

func TestCover(t *testing.T) {
	hits := 0
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		switch r.URL.Path {
		case "/resize/a/ok_1.jpg":
			w.Write([]byte("\xff\xd8\xff\xe0 picture"))
		case "/resize/a/page.jpg":
			w.Write([]byte("<html><script>1</script>"))
		case "/resize/a/away.jpg":
			http.Redirect(w, r, "/resize/a/ok_1.jpg", http.StatusFound)
		default:
			w.WriteHeader(404)
		}
	}))
	defer web.Close()
	pu, _ := url.Parse(web.URL)
	for _, c := range []*Client{NewClient(nil), NewClient(pu)} {
		c.Images = web.URL
		if c.Proxy() != nil {
			c.Images = "http://img.invalid" // only the proxy can answer for it
		}
		b, ct, err := c.Cover(context.Background(), "/resize/a/ok_1.jpg")
		if err != nil || ct != "image/jpeg" || len(b) == 0 {
			t.Fatalf("picture: %q %v", ct, err)
		}
		for _, p := range []string{"/resize/a/page.jpg", "/resize/a/away.jpg", "/resize/a/gone.jpg"} {
			if _, _, err := c.Cover(context.Background(), p); err == nil {
				t.Errorf("%s was passed on", p)
			}
		}
		before := hits
		for _, p := range []string{"", "/resize/../secret.jpg", "@evil.test/resize/a.jpg", "/other/a.jpg", "/resize/a.jpg?x=1", "//evil.test/resize/a.jpg", "/resize/a.svg"} {
			if _, _, err := c.Cover(context.Background(), p); !errors.Is(err, ErrNotFound) {
				t.Errorf("%q: %v", p, err)
			}
		}
		if hits != before {
			t.Error("a path that is no cover was asked for")
		}
	}
}
