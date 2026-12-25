package metadata

import (
	"context"
	"slices"
	"testing"
)

func TestChineseTitles(t *testing.T) {
	s, _ := newService(t)
	put := func(rel string, w Work) {
		t.Helper()
		w.Source = "r18"
		if err := s.save("m", rel, w, "ok", false); err != nil {
			t.Fatal(err)
		}
	}
	put("a", Work{Code: "AAA-001", Title: "最初の映画", AltTitle: "First"})
	put("b", Work{Code: "AAA-002", Title: "断られる題名"})
	put("e", Work{Code: "AAA-004", Title: "二番目のお話"})
	put("c", Work{Code: "AAA-003", Title: "Only English"})
	if err := s.save("m", "d", Work{Source: "dlsite", Code: "RJ01000001", Title: "音声作品"}, "ok", false); err != nil {
		t.Fatal(err)
	}
	var asked int
	ctx := context.Background()
	s.Translate = func(context.Context, []string) ([]string, error) { asked++; return nil, ErrNoTranslator }
	if err := s.titlePass(ctx, titleBatch); err != nil || asked != 1 {
		t.Fatal(err, asked)
	}
	s.Translate = func(_ context.Context, in []string) ([]string, error) {
		asked++
		if slices.Contains(in, "断られる題名") {
			return nil, ErrBlocked // one it refuses spoils the lot
		}
		out := []string{}
		for _, n := range in {
			out = append(out, map[string]string{"最初の映画": "第一部電影", "Only English": "I can't do that", "二番目のお話": "二番目のお話です"}[n])
		}
		return out, nil
	}
	if err := s.titlePass(ctx, titleBatch); err != nil {
		t.Fatal(err)
	}
	zht := func(rel string) (zh string, hit bool) {
		t.Helper()
		if err := s.DB.QueryRow(`SELECT title_zht, search LIKE '%第一部%' FROM works WHERE rel=?`, rel).Scan(&zh, &hit); err != nil {
			t.Fatal(err)
		}
		return
	}
	for rel, want := range map[string]string{"a": "第一部電影", "b": "", "c": "", "d": "", "e": ""} {
		if got, hit := zht(rel); got != want || hit != (want != "") {
			t.Errorf("%s: %q %v", rel, got, hit)
		}
	}
	n := asked
	if err := s.titlePass(ctx, titleBatch); err != nil || asked != n { // each one once
		t.Fatal(err, asked, n)
	}
	// Looked up anew, it still has it.
	put("a2", Work{Code: "AAA-001", Title: "最初の映画", AltTitle: "First"})
	if got, _ := zht("a2"); got != "第一部電影" {
		t.Error(got)
	}
}
