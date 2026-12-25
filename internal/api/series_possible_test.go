package api

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestPossibleSeries(t *testing.T) {
	defer func(d time.Duration) { possibleFor = d }(possibleFor)
	possibleFor = 0
	e := newEnv(t)
	dir := func(rel string, file bool) {
		e.add(rel, "dir", 0, 1, false, "")
		if file {
			e.add(rel+"/a.mp3", "audio", 1, 1, false, "")
		}
	}
	dir("ASMR", false)
	for _, w := range [][3]string{{"RJ000001", "森の宿 1", "maker:A"}, {"RJ000002", "森の宿 3 ～雨～", "maker:A"}, {"RJ000003", "森の宿 2", "maker:B"}, {"RJ000004", "別の話", "maker:A"},
		{"RJ000005", "朝の話", "maker:C|series:旅"}, {"RJ000006", "夜の話", "maker:C|series:旅"}} {
		dir("ASMR/"+w[0], true)
		e.work("ASMR/"+w[0], w[0], w[1], strings.Split(w[2], "|")...)
	}
	// What lies in a work is no volume of anything.
	dir("ASMR/RJ000004/Trip 1", true)
	dir("ASMR/RJ000004/Trip 2", true)
	// A folder that shows as a series by itself needs no help.
	dir("Show", false)
	for _, n := range []string{"第1話", "第2話"} {
		dir("Show/Cafe "+n, true)
		e.work("Show/Cafe "+n, "", "Cafe "+n)
	}
	c := e.login()
	names := func() (out []string, a possibleAnswer) {
		t.Helper()
		if code := c.getJSON("/api/series/possible", &a); code != 200 {
			t.Fatalf("%d", code)
		}
		for _, g := range a.Groups {
			s := g.Why + " " + g.Name
			for _, x := range g.Entries {
				s += " " + x.Name[len(x.Name)-1:]
			}
			if g.Into != nil {
				s += " into " + g.Into.Name
			}
			out = append(out, s)
		}
		return out, a
	}
	got, a := names()
	if !slices.Equal(got, []string{"term 旅 5 6", "numbers 森の宿 1 2"}) || a.Total != 2 {
		t.Fatalf("%q %d", got, a.Total)
	}
	// Refused, and asked about again.
	if code := c.sendJSON("POST", "/api/series/possible/no", map[string]string{"key": a.Groups[0].Key}, nil); code != 204 {
		t.Fatal(code)
	}
	if got, a = names(); !slices.Equal(got, []string{"numbers 森の宿 1 2"}) || a.Refused != 1 {
		t.Fatalf("%q %d", got, a.Refused)
	}
	if code := c.sendJSON("DELETE", "/api/series/possible/no", nil, nil); code != 204 {
		t.Fatal(code)
	}
	// Made one: no longer possible, until another volume turns up.
	if code := c.sendJSON("POST", "/api/series", map[string]any{"name": "My inn", "paths": []string{"media/ASMR/RJ000001", "media/ASMR/RJ000002"}}, nil); code != 200 {
		t.Fatal(code)
	}
	if got, _ = names(); !slices.Equal(got, []string{"term 旅 5 6"}) {
		t.Fatalf("%q", got)
	}
	dir("ASMR/RJ000007", true)
	e.work("ASMR/RJ000007", "RJ000007", "森の宿 2", "maker:A")
	if got, a = names(); !slices.Equal(got, []string{"numbers 森の宿 7 into My inn", "term 旅 5 6"}) {
		t.Fatalf("%q", got)
	}
	if p := a.Groups[0].Paths; !slices.Equal(p, []string{"media/ASMR/RJ000001", "media/ASMR/RJ000007", "media/ASMR/RJ000002"}) {
		t.Fatalf("order %q", p)
	}
}
