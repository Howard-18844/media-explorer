package recommend

import (
	"fmt"
	"testing"
	"time"
)

var seed = Seed{User: 1, Day: time.Date(2026, 6, 1, 15, 0, 0, 0, time.UTC)}

func keys(p []Pick) (s string) {
	for _, x := range p {
		s += x.Work.Key + " "
	}
	return s
}

func TestRank_TasteAndExclusions(t *testing.T) {
	list := []Work{
		{Key: "liked", Voices: []string{"Aoi"}, Favourite: true, Finished: true},
		{Key: "same", Voices: []string{"Aoi"}},
		{Key: "other", Voices: []string{"Ren"}, Rating: 5},
		{Key: "bad", Voices: []string{"Aoi"}, Stars: 2},
		{Key: "blocked", Voices: []string{"Aoi"}, Blocked: true},
	}
	got := Rank(list, Learn(list, nil), seed)
	if keys(got) != "same other " {
		t.Fatalf("order %q", keys(got))
	}
	if got[0].Why != (Why{Voice, "Aoi"}) || got[1].Why.Kind != "rating" {
		t.Fatalf("reasons %+v %+v", got[0].Why, got[1].Why)
	}
}

func TestLearn_Signals(t *testing.T) {
	w := Work{Favourite: true, Stars: 5, Replays: 9, Finished: true}
	if w.signal() != 4+5+4+0.5 {
		t.Fatalf("signal %v", w.signal())
	}
}

func TestRank_SameOrderAllDay(t *testing.T) {
	var list []Work
	for i := range 30 {
		list = append(list, Work{Key: fmt.Sprint(i)})
	}
	a := keys(Rank(list, Learn(list, nil), seed))
	later := seed
	later.Day = seed.Day.Add(8 * time.Hour)
	if a != keys(Rank(list, Learn(list, nil), later)) {
		t.Fatal("order changed within a day")
	}
	later.Day = seed.Day.AddDate(0, 0, 1)
	if a == keys(Rank(list, Learn(list, nil), later)) {
		t.Fatal("same order the next day")
	}
}

func TestVary_TwoOfACircleInTwenty(t *testing.T) {
	var picks []Pick
	for i := range 60 {
		c := "big"
		if i >= 30 {
			c = fmt.Sprint("c", i)
		}
		picks = append(picks, Pick{Work: &Work{Key: fmt.Sprint(i), Circle: c}})
	}
	out := Vary(picks, 25)
	for i := range out {
		n := 0
		for _, p := range out[max(0, i-19) : i+1] {
			if p.Work.Circle == "big" {
				n++
			}
		}
		if n > 2 {
			t.Fatalf("%d of one circle at %d", n, i)
		}
	}
	if len(Vary(picks[:10], 25)) != 10 {
		t.Fatal("works were lost")
	}
}

func TestRank_FiveThousandQuickly(t *testing.T) {
	var list []Work
	for i := range 5000 {
		list = append(list, Work{Key: fmt.Sprint(i), Circle: fmt.Sprint("c", i%200), Voices: []string{fmt.Sprint("v", i%300)},
			Tags: []string{fmt.Sprint("t", i%50), fmt.Sprint("t", i%37), "common"}, Released: "2025-01-02", Favourite: i%90 == 0})
	}
	start := time.Now()
	Vary(Rank(list, Learn(list, nil), seed), 100)
	if d := time.Since(start); d > 200*time.Millisecond {
		t.Fatalf("took %v", d)
	}
}
