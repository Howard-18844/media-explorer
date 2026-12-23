package recommend

import (
	"fmt"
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
		a := Answer{Q: q.Q, A: q.Choices[0]}
		if q.Q == "tags" {
			a.Tags = q.Choices
		}
		answers = append(answers, a)
	}
}
