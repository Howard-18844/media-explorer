package fileops

import (
	"reflect"
	"strings"
	"testing"
)

func TestTemplate(t *testing.T) {
	e := newEnv(t)
	e.write("M/a/1.mp3", "M/b/1.mp3", "M/c/1.mp3", "M/d/1.mp3", "M/solo.mp3", "M/RJ000002 taken/1.mp3")
	e.scan()
	long := strings.Repeat("とても長い題名", 50)
	work := func(rel, code, title string, terms ...string) {
		if _, err := e.db.Exec(`INSERT INTO works(root, rel, state, code, title, released, checked_at) VALUES('M',?,'ok',?,?,'2025-08-30',1)`, rel, code, title); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < len(terms); i += 2 {
			e.db.Exec(`INSERT INTO work_terms(root, rel, kind, name, pos) VALUES('M',?,?,?,?)`, rel, terms[i], terms[i+1], i)
		}
	}
	work("a", "RJ000001", "耳かき: 夜/朝?", "maker", "サークル", "actor", "A", "actor", "B")
	work("b", "RJ000002", "taken")
	work("c", "RJ000003", long, "maker", "C")
	work("solo.mp3", "RJ000001", "耳かき: 夜/朝?", "maker", "サークル")
	paths := []string{"M/a", "M/b", "M/c", "M/d", "M/solo.mp3"}
	got, err := e.s.FromTemplate(paths, "{rj} {title} [{circle}]")
	if err != nil {
		t.Fatal(err)
	}
	if got[0].NewName != "RJ000001 耳かき： 夜／朝？ [サークル]" || got[0].Error != "" || got[0].Missing != nil {
		t.Fatalf("%+v", got[0])
	}
	if got[1].Error == "" || !reflect.DeepEqual(got[1].Missing, []string{"circle"}) || got[1].NewName != "RJ000002 taken" {
		t.Fatalf("%+v", got[1]) // taken, and no empty brackets
	}
	if !got[2].Cut || !strings.HasPrefix(got[2].NewName, "RJ000003 とても") || !strings.HasSuffix(got[2].NewName, " [C]") || nameLen(got[2].NewName) > maxName {
		t.Fatalf("%+v", got[2])
	}
	if !strings.Contains(got[3].Error, "Nothing is known") {
		t.Fatalf("%+v", got[3])
	}
	if !strings.HasSuffix(got[4].NewName, "].mp3") {
		t.Fatalf("%+v", got[4])
	}
	got, _ = e.s.FromTemplate([]string{"M/a", "M/c"}, "{year}")
	if got[1].Error == "" || got[0].Error != "" {
		t.Fatalf("two of one name: %+v", got)
	}
	got, _ = e.s.FromTemplate([]string{"M/a"}, "{date} {cv}")
	if got[0].NewName != "2025-08-30 A, B" {
		t.Fatalf("%+v", got)
	}
	// Renamed, and back to the first name.
	e.ok(e.s.Rename(ctx, []NewName{{"M/a", got[0].NewName}}, false))
	got, _ = e.s.FromTemplate([]string{"M/2025-08-30 A, B"}, "{first name}")
	if got[0].NewName != "a" || got[0].Error != "" {
		t.Fatalf("%+v", got)
	}
	for _, bad := range []string{"", "x", "{nope}", "{rj", "{rj}/{title}"} {
		if _, err := e.s.FromTemplate(paths, bad); err == nil {
			t.Fatal("accepted ", bad)
		}
	}
}

func TestTidy(t *testing.T) {
	for in, want := range map[string]string{"RJ1  t  []": "RJ1 t", "RJ1 -  - c": "RJ1 - c", " - c": "c", "a (  ) b": "a b", "t - ": "t", "t.": "t"} {
		if got := tidy(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
