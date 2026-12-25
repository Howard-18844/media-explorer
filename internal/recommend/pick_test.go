package recommend

import (
	"fmt"
	"strconv"
	"testing"
)

func TestNext_AsksThenPicks(t *testing.T) {
	var list []Work
	for i := range 24 {
		w := Work{Key: fmt.Sprint(i), PlayMs: int64(10+i%2*90) * 60000, Voices: []string{fmt.Sprint("v", i/8)}, Tags: []string{fmt.Sprint("t", i%3)}}
		list = append(list, w)
	}
	list[0].Played = true
	taste := Learn(list, nil)
	ranked := Rank(list, taste, seed)
	var answers []Answer
	for {
		q, picks := Next(ranked, taste, answers)
		if q == nil {
			if len(answers) < 2 || len(picks) != 3 {
				t.Fatalf("%d questions, %d picks", len(answers), len(picks))
			}
			for _, p := range picks {
				if p.Work.Played {
					t.Fatal("picked a played work")
				}
				for _, a := range answers {
					if !fits(p.Work, taste, a.Q, a.A) {
						t.Fatalf("pick does not fit %+v", a)
					}
				}
			}
			return
		}
		if len(answers) > maxQuestions {
			t.Fatal("asks for ever")
		}
		if len(q.Examples) != len(q.Choices) {
			t.Fatalf("%d examples for %v", len(q.Examples), q.Choices)
		}
		seen := map[string]bool{}
		for i, l := range q.Examples {
			if len(l) == 0 || len(l) > maxExamples {
				t.Fatalf("%s: %d examples", q.Choices[i], len(l))
			}
			for _, k := range l {
				n, _ := strconv.Atoi(k)
				if seen[k] || !fits(&list[n], taste, q.Q, q.Choices[i]) {
					t.Fatalf("work %s is no example of %s", k, q.Choices[i])
				}
				seen[k] = true
			}
		}
		a := Answer{Q: q.Q, A: q.Choices[0]}
		if q.Q == "tags" {
			a.Tags = q.Choices
		}
		answers = append(answers, a)
	}
}

func TestTagPair_SkipsTagsAboutTheFile(t *testing.T) {
	var pool []Pick
	for i := range 20 {
		w := &Work{Key: fmt.Sprint(i), Tags: []string{[]string{"ハイビジョン", "サンプル動画"}[i%2]}}
		if i < 8 {
			w.Tags = append(w.Tags, []string{"癒し", "ささやき"}[i/4])
		}
		pool = append(pool, Pick{Work: w})
	}
	if !AboutFile("Hi-Def") || !AboutFile("Exclusive Distribution") {
		t.Error("Hi-Def or Exclusive Distribution offered")
	}
	if got := tagPair(pool, nil); len(got) != 2 || AboutFile(got[0]) || AboutFile(got[1]) {
		t.Fatalf("offered %v", got)
	}
	if got := tagPair(pool, map[string]bool{"癒し": true}); got != nil {
		t.Fatalf("offered %v", got)
	}
	for _, n := range []string{"バイノーラル/ダミヘ", "Binaural", "Drama", "ASMR", "癒し", "Healing", "耳かき", "ささやき"} {
		if AboutFile(n) {
			t.Errorf("%s says what a work is like", n)
		}
	}
}
