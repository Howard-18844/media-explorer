package api

import (
	"fmt"
	"testing"
)

type homeAnswer struct {
	Rows []struct {
		ID, Kind, Name string
		Entries        []Entry
		About          *Entry
	}
}

func (a homeAnswer) row(id string) (names []string) {
	for _, r := range a.Rows {
		if r.ID == id {
			for _, e := range r.Entries {
				names = append(names, e.Name)
			}
		}
	}
	return names
}

// ownWorks adds n works below dir, each with one track.
func (e *env) ownWorks(dir string, from, n int, terms ...string) {
	e.t.Helper()
	for i := from; i < from+n; i++ {
		code := fmt.Sprintf("RJ%06d", i)
		e.add(dir+"/"+code, "dir", 0, 1, false, "")
		e.add(dir+"/"+code+"/1.mp3", "audio", 1, 1, false, "")
		e.work(dir+"/"+code, code, "T"+code, terms...)
	}
}

func TestHome_RowsTasteAndFilter(t *testing.T) {
	old := homeRenew
	homeRenew = 0
	t.Cleanup(func() { homeRenew = old })
	e := newEnv(t)
	e.add("A", "dir", 0, 1, false, "")
	e.add("B", "dir", 0, 1, false, "")
	e.ownWorks("A", 1, 6, "actor:Aoi", "tag:Ear=耳かき")
	e.ownWorks("B", 10, 3, "actor:Ren")
	c := e.login()
	get := func() (a homeAnswer) {
		c.getJSON("/api/home", &a)
		return a
	}
	// What the first row offers is not offered again below it.
	if a := get(); len(a.row("for_you")) != 9 || a.row("new") != nil || a.row("same_cv:Aoi") != nil || a.Rows[0].Name != coldName {
		t.Fatalf("without marks: %+v", a.Rows)
	}

	// A favourite on a track lifts its voice.
	c.json("PUT", "/api/favorite", `{"path":"media/A/RJ000001/1.mp3","favorite":true}`, nil)
	if a := get(); a.Rows[0].Name != "" {
		t.Fatalf("with history: %+v", a.Rows)
	}

	// Rows of their own folders show what each takes from.
	c.json("PUT", "/api/home/filter", `{"default":[],"rows":{"for_you":["media/B"]}}`, nil)
	a := get()
	if a.row("for_you") != nil || len(a.row("new")) != 9 {
		t.Fatalf("filtered: %+v", a.Rows)
	}

	// Finished: not offered, still teaches.
	c.json("PUT", "/api/watched", `{"path":"media/A/RJ000001","watched":true}`, nil)
	a = get()
	if len(a.row("new")) != 8 || a.row("same_cv:Aoi") != nil {
		t.Fatalf("finished work, no repeats: %+v", a.Rows)
	}

	// The filter comes before the four-work minimum, and leaving out repeats
	// before the row is cut to length.
	c.json("PUT", "/api/home/filter", `{"default":["media/A"],"rows":{"new":["media/B"],"for_you":["media/B"]}}`, nil)
	a = get()
	if a.row("for_you") != nil || a.row("new") != nil || len(a.row("same_cv:Aoi")) != 5 || a.row("tag:耳かき") != nil {
		t.Fatalf("own folders: %+v", a.Rows)
	}
}

// A ranking stays whole even when the first row already shows its works.
func TestHome_RepeatsAndTrending(t *testing.T) {
	e := newEnv(t)
	e.add("A", "dir", 0, 1, false, "")
	e.ownWorks("A", 1, 6)
	for i := 1; i <= 6; i++ {
		if _, err := e.db.Exec(`INSERT INTO ranking(period,pos,code,title) VALUES('week',?,?,'t')`, i, fmt.Sprintf("RJ%06d", i)); err != nil {
			t.Fatal(err)
		}
	}
	var a homeAnswer
	e.login().getJSON("/api/home", &a)
	if len(a.row("for_you")) != 6 || len(a.row("trending")) != 6 || a.row("new") != nil {
		t.Fatalf("rows: %+v", a.Rows)
	}
}
