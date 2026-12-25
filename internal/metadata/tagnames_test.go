package metadata

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTagNames(t *testing.T) {
	s, _ := newService(t)
	var asked []string
	genres := map[string]string{
		"RJ01000001": `{"name":"癒し","id":1},{"name":"耳舐め","id":2},{"name":"謎タグ","id":3}`,
		"RJ01000002": `{"name":"癒し","id":1}`}
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		asked = append(asked, q.Get("workno")+q.Get("locale"))
		g := genres[q.Get("workno")]
		if q.Get("workno") == "RJ01000004" {
			w.WriteHeader(403)
			return
		}
		if g == "" {
			w.Write([]byte("[]"))
			return
		}
		if q.Get("locale") == "zh_TW" { // another order, and one it has no name for
			g = `{"name":"舔耳朵","id":2},{"name":"謎タグ","id":3},{"name":"治癒","id":1}`
		}
		w.Write([]byte(`[{"workno":"` + q.Get("workno") + `","work_name":"x","genres":[` + g + `]}]`))
	}))
	t.Cleanup(site.Close)
	s.C.DLsite, s.C.Gap = site.URL, 0
	put := func(rel, source, code string, terms ...string) {
		t.Helper()
		w := Work{Source: source, Code: code, Title: rel}
		for _, n := range terms {
			en, ja, _ := strings.Cut(n, "=")
			w.add(KindTag, en, ja)
		}
		if err := s.save("m", rel, w, "ok", false); err != nil {
			t.Fatal(err)
		}
	}
	put("gone", "dlsite", "RJ01000003", "Healing=癒し", "Ear Licking=耳舐め", "謎タグ", "Whisper=ささやき")
	put("a", "dlsite", "RJ01000001", "Healing=癒し", "Ear Licking=耳舐め", "謎タグ")
	put("b", "dlsite", "RJ01000002", "Healing=癒し")
	put("j", "r18", "SSIS-001", "Drama=ドラマ", "Independent Girl=独立娘", "Odd=ヘンテコ")
	ctx := context.Background()
	if err := s.tagPass(ctx); err != nil {
		t.Fatal(err)
	}
	// The one no longer sold first, for it has most; then one work told the rest.
	if got := strings.Join(asked, " "); got != "RJ01000003 RJ01000001 RJ01000001zh_TW" {
		t.Fatal(got)
	}
	if err := s.tagPass(ctx); err != nil || len(asked) != 3 {
		t.Fatal(err, asked)
	}
	// One it always refuses does not keep it from asking about another.
	genres["RJ01000005"] = `{"name":"新しい","id":9}`
	put("bad", "dlsite", "RJ01000004", "a1", "a2", "a3")
	put("new", "dlsite", "RJ01000005", "新しい")
	asked = nil
	if err := s.tagPass(ctx); err != nil || strings.Join(asked, " ") != "RJ01000004 RJ01000005 RJ01000005zh_TW" {
		t.Fatal(err, asked)
	}
	list, err := TagNames(ctx, s.DB, s.DB)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]TagName{}
	for _, n := range list {
		got[n.Name] = n
	}
	for ja, want := range map[string]string{"癒し": "治癒", "耳舐め": "舔耳朵", "ささやき": "耳語", "ドラマ": "劇情", "独立娘": "獨立娘", "ヘンテコ": "", "謎タグ": ""} {
		if g, ok := got[ja]; !ok || g.Zh != want {
			t.Errorf("%s: %+v, want %q", ja, g, want)
		}
	}
	if got["癒し"].En != "Healing" || got["謎タグ"].En != "" {
		t.Errorf("%+v", got)
	}
}
