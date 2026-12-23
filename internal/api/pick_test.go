package api

import (
	"io"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPick_QuestionsFeedbackAndExport(t *testing.T) {
	e := newEnv(t)
	e.add("A", "dir", 0, 1, false, "")
	e.ownWorks("A", 1, 4, "actor:Aoi", "tag:Ear=耳かき")
	e.ownWorks("A", 10, 4, "actor:Ren", "tag:Rain=雨")
	deps := e.deps
	deps.DataDir = t.TempDir()
	e.srv.Close()
	e.srv = httptest.NewServer(New(deps))
	t.Cleanup(e.srv.Close)
	c := e.login()

	var out struct {
		Question *struct {
			Q       string
			Choices []string
		}
		Examples [][]Entry
		Picks    []struct{ Entry Entry }
	}
	c.json("POST", "/api/pick", `{"answers":[]}`, &out)
	if out.Question == nil {
		t.Fatalf("no question: %+v", out)
	}
	if len(out.Examples) != len(out.Question.Choices) {
		t.Fatalf("examples: %+v", out)
	}
	for i, l := range out.Examples {
		if len(l) != 3 || l[0].Path == "" {
			t.Fatalf("examples of %s: %+v", out.Question.Choices[i], l)
		}
	}
	out.Question = nil
	c.json("POST", "/api/pick", `{"answers":[{"q":"voice","a":"Ren"}]}`, &out)
	for _, p := range out.Picks {
		if p.Entry.Name < "RJ000010" {
			t.Fatalf("not Ren: %s", p.Entry.Name)
		}
	}
	if code := c.json("POST", "/api/pick/feedback", `{"path":"media/A/RJ000001","good":true,"answers":[]}`, nil); code != 204 {
		t.Fatalf("feedback %d", code)
	}
	var w float64
	e.db.QueryRow(`SELECT weight FROM taste_terms WHERE kind='actor' AND name='Aoi'`).Scan(&w)
	if w != 2 {
		t.Fatalf("weight %v", w)
	}
	res := c.do("GET", "/api/pick/export", "")
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(b), `"code":"RJ000001"`) || strings.Count(string(b), "\n") != 1 {
		t.Fatalf("export %d %q", res.StatusCode, b)
	}
	e.exec(`UPDATE users SET is_admin=0`)
	res = c.do("GET", "/api/pick/export", "")
	res.Body.Close()
	if res.StatusCode != 403 {
		t.Fatalf("not an admin: %d", res.StatusCode)
	}
}
