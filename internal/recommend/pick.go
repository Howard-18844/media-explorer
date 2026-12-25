package recommend

import (
	"cmp"
	"math"
	"slices"
	"strings"
)

// ---- "What should I play?" ----

// Answer is what the user said to a question; A is "" when skipped. Tags are
// the two names a tag question offered.
type Answer struct {
	Q    string   `json:"q"` // length, voice, tags, familiar, mood
	A    string   `json:"a"`
	Tags []string `json:"tags,omitempty"`
}

// Question is what to ask next, with the answers worth offering.
type Question struct {
	Q       string   `json:"q"`
	Choices []string `json:"choices"`
	// Examples are the keys of works that show what each choice means, the
	// likeliest first.
	Examples [][]string `json:"-"`
}

const (
	Picks        = 3
	maxQuestions = 6
	choiceMin    = Picks // an answer leaving fewer works is not offered
	maxExamples  = 3
)

const (
	shortMs = 30 * 60 * 1000
	longMs  = 90 * 60 * 1000
)

// Words of tags that say how a work feels, as the sites list them.
var moods = map[string][]string{
	"calm":   {"癒し", "癒やし", "睡眠", "安眠", "添い寝", "耳かき", "healing", "sleep"},
	"lively": {"コメディ", "ギャグ", "元気", "comedy"},
}

// Tags about the file, its language or its sale: they do not say what a work is
// like, so nobody is asked to choose by them. fileWords are found anywhere in a
// tag, fileTags are whole ones.
var (
	fileWords = []string{"ハイビジョン", "サンプル", "体験版", "独占", "配信", "単体作品", "総集編", "セール", "アウトレット",
		"音声付き", "音楽付き", "動画・アニメ", "ハイレゾ", "日本語作品", "英語作品", "中国語作品", "中文作品", "韓国語作品", "言語不問", "多言語", "歌詞字幕",
		"時間以上", "high definition", "hi-vision", "hi-def", "sample video", "sample movie", "trial version", "exclusive", "hi-res"}
	fileTags = []string{"hd", "fhd", "uhd", "4k", "8k", "hdr", "vr", "8kvr", "vr専用", "mp3", "wav", "flac", "mp4", "sample", "demo", "trial",
		"音声あり", "音楽あり", "with voice", "with music", "japanese", "english", "chinese", "korean"}
)

// AboutFile reports a tag that says something about the file or its sale (the
// quality, the language, a sample), not what the work is like.
func AboutFile(tag string) bool {
	tag = strings.ToLower(strings.TrimSpace(tag))
	return slices.Contains(fileTags, tag) || slices.ContainsFunc(fileWords, func(w string) bool { return strings.Contains(tag, w) })
}

func (w *Work) feels(mood string) bool {
	return slices.ContainsFunc(w.Tags, func(t string) bool {
		return slices.ContainsFunc(moods[mood], func(m string) bool { return strings.Contains(strings.ToLower(t), m) })
	})
}

// fits reports whether w is one of those the answer a of question q asks for.
func fits(w *Work, t Taste, q, a string) bool {
	switch q {
	case "length":
		switch a {
		case "short":
			return w.PlayMs > 0 && w.PlayMs < shortMs
		case "medium":
			return w.PlayMs >= shortMs && w.PlayMs <= longMs
		}
		return w.PlayMs > longMs
	case "voice":
		return slices.Contains(w.Voices, a)
	case "tags":
		return slices.Contains(w.Tags, a)
	case "familiar":
		known := t.Own[Term{Circle, w.Circle}] > 0 || slices.ContainsFunc(w.Voices, func(v string) bool { return t.Own[Term{Voice, v}] > 0 })
		return known == (a == "familiar")
	case "mood":
		return w.feels(a)
	}
	return true
}

func keep(pool []Pick, t Taste, q, a string) (out []Pick) {
	for _, p := range pool {
		if fits(p.Work, t, q, a) {
			out = append(out, p)
		}
	}
	return out
}

// Next goes on from the answers so far: a question, the one whose answers
// split what is left most evenly, or nil and up to Picks works of ranked (see
// Rank). Works not played yet are chosen from, when there are enough.
func Next(ranked []Pick, t Taste, answers []Answer) (*Question, []Pick) {
	var pool []Pick
	for _, p := range ranked {
		if !p.Work.Played {
			pool = append(pool, p)
		}
	}
	if len(pool) < Picks {
		pool = ranked
	}
	asked := map[string]bool{}
	used := map[string]bool{} // tags already offered
	tags := 0
	for _, a := range answers {
		if a.Q == "tags" {
			tags++
			for _, n := range a.Tags {
				used[n] = true
			}
		} else {
			asked[a.Q] = true
		}
		if a.A == "" {
			continue
		}
		if left := keep(pool, t, a.Q, a.A); len(left) > 0 {
			pool = left
		}
	}
	var best *Question
	if len(answers) < maxQuestions && len(pool) > Picks {
		top := 0.0
		offer := func(q string, choices []string) {
			var n []float64
			var ok []string
			sum := 0.0
			for _, c := range choices {
				if k := len(keep(pool, t, q, c)); k >= choiceMin && k < len(pool) {
					ok, n, sum = append(ok, c), append(n, float64(k)), sum+float64(k)
				}
			}
			if len(ok) < 2 {
				return
			}
			// How even the answers are (1: all alike), less when they leave most works out.
			even := 0.0
			for _, k := range n {
				even -= k / sum * math.Log(k/sum)
			}
			even *= min(1, sum/float64(len(pool))) / math.Log(float64(len(ok)))
			if even > top {
				best, top = &Question{Q: q, Choices: ok}, even
			}
		}
		if !asked["length"] {
			offer("length", []string{"short", "medium", "long"})
		}
		if !asked["voice"] {
			offer("voice", voices(pool, t))
		}
		if !asked["familiar"] {
			offer("familiar", []string{"familiar", "new"})
		}
		if !asked["mood"] {
			offer("mood", []string{"calm", "lively"})
		}
		if tags < 2 {
			if pair := tagPair(pool, used); pair != nil {
				offer("tags", pair)
			}
		}
	}
	if best != nil {
		best.Examples = examples(pool, t, best)
		return best, nil
	}
	return nil, pool[:min(Picks, len(pool))]
}

// examples finds works for each choice of q. One that fits several choices
// tells nothing apart, so it is used only for a choice that has no other.
func examples(pool []Pick, t Taste, q *Question) [][]string {
	out := make([][]string, len(q.Choices))
	for i, c := range q.Choices {
		var only, shared []string
		for _, p := range keep(pool, t, q.Q, c) {
			if slices.ContainsFunc(q.Choices, func(o string) bool { return o != c && fits(p.Work, t, q.Q, o) }) {
				shared = append(shared, p.Work.Key)
			} else {
				only = append(only, p.Work.Key)
			}
		}
		if len(only) == 0 {
			only = shared
		}
		out[i] = only[:min(maxExamples, len(only))]
	}
	return out
}

// voices are up to three voices worth asking about: liked ones first, then
// those with the most works.
func voices(pool []Pick, t Taste) []string {
	n := map[string]int{}
	for _, p := range pool {
		for _, v := range p.Work.Voices {
			n[v]++
		}
	}
	var out []string
	for v, k := range n {
		if k >= choiceMin {
			out = append(out, v)
		}
	}
	slices.SortFunc(out, func(a, b string) int {
		return cmp.Or(cmp.Compare(t.Own[Term{Voice, b}], t.Own[Term{Voice, a}]), cmp.Compare(n[b], n[a]), strings.Compare(a, b))
	})
	return out[:min(3, len(out))]
}

// tagPair is the two tags that best divide the pool between them: each with
// many works the other does not have.
func tagPair(pool []Pick, used map[string]bool) []string {
	has := map[string]map[int]bool{}
	for i, p := range pool {
		for _, t := range p.Work.Tags {
			if used[t] || AboutFile(t) {
				continue
			}
			if has[t] == nil {
				has[t] = map[int]bool{}
			}
			has[t][i] = true
		}
	}
	var names []string
	for t, l := range has {
		if len(l) >= choiceMin {
			names = append(names, t)
		}
	}
	slices.SortFunc(names, func(a, b string) int { return cmp.Or(cmp.Compare(len(has[b]), len(has[a])), strings.Compare(a, b)) })
	names = names[:min(20, len(names))]
	var pair []string
	most := 0
	for i, a := range names {
		for _, b := range names[i+1:] {
			both := 0
			for w := range has[b] {
				if has[a][w] {
					both++
				}
			}
			if d := min(len(has[a])-both, len(has[b])-both); d > most {
				pair, most = []string{a, b}, d
			}
		}
	}
	return pair
}
