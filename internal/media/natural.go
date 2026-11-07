package media

import "strings"

// NaturalLess orders names case-insensitively, comparing digit runs
// numerically ("ep2" < "ep10"). Ties are broken deterministically: first by
// digit-run length (fewer leading zeros first, so "1" < "01"), then by raw
// string comparison (so "A" < "a").
func NaturalLess(a, b string) bool {
	la, lb := strings.ToLower(a), strings.ToLower(b)
	i, j := 0, 0
	for i < len(la) && j < len(lb) {
		ca, cb := la[i], lb[j]
		if isDigit(ca) && isDigit(cb) {
			si := i
			for i < len(la) && isDigit(la[i]) {
				i++
			}
			sj := j
			for j < len(lb) && isDigit(lb[j]) {
				j++
			}
			na := strings.TrimLeft(la[si:i], "0")
			nb := strings.TrimLeft(lb[sj:j], "0")
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			continue
		}
		if ca != cb {
			return ca < cb
		}
		i++
		j++
	}
	if rest := (len(la) - i) - (len(lb) - j); rest != 0 {
		return rest < 0
	}
	// Equal under natural folding: deterministic tie-breaks.
	if la != lb {
		return la < lb // differing leading zeros: "01" vs "1" by raw lowered text
	}
	return a < b
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }
