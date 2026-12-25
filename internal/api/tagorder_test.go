package api

import (
	"fmt"
	"slices"
	"testing"
)

func TestRankTags(t *testing.T) {
	e := newEnv(t)
	e.add("A", "dir", 0, 1, false, "")
	add := func(i int, tags ...string) string {
		rel := fmt.Sprintf("A/w%02d", i)
		e.add(rel, "dir", 0, 1, false, "")
		e.work(rel, fmt.Sprintf("RJ%06d", i), rel, tags...)
		return rel
	}
	for i := range 12 { // all have Common, some Rain, few Cave
		tags := []string{"tag:Hi-Def=ハイビジョン", "tag:Common"}
		if i < 6 {
			tags = append(tags, "tag:Rain=雨")
		}
		if i < 3 {
			tags = append(tags, "tag:Cave")
		}
		if i == 0 {
			tags = append(tags, "actor:Aoi")
		}
		add(i, tags...)
	}
	c := e.login()
	first := func() []string {
		t.Helper()
		var ls struct{ Entries []Entry }
		if code := c.getJSON("/api/ls?path=media/A", &ls); code != 200 {
			t.Fatal(code)
		}
		var out []string
		for _, x := range ls.Entries[0].Work.Terms {
			out = append(out, x.Name)
		}
		return out
	}
	if got := first(); !slices.Equal(got, []string{"Cave", "雨", "Common", "ハイビジョン", "Aoi"}) {
		t.Fatalf("%q", got)
	}
	// Favourites that share a tag lift it.
	for _, i := range []int{3, 4, 5} {
		if code := c.sendJSON("PUT", "/api/favorite", map[string]any{"paths": []string{fmt.Sprintf("media/A/w%02d", i)}, "favorite": true}, nil); code >= 300 {
			t.Fatal(code)
		}
	}
	d := e.deps
	d.tagMem = &tagWorth{} // as after five minutes
	before, err := d.tagWorths(0)
	if err != nil {
		t.Fatal(err)
	}
	after, err := d.tagWorths(1)
	if err != nil || after["rain"] <= before["rain"] || after["common"] != before["common"] || after["cave"] != before["cave"] {
		t.Fatalf("before %v after %v %v", before, after, err)
	}
}
