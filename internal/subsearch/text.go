// Package subsearch keeps the words of subtitles and lyrics and finds the
// moment in a song or video where they are said.
package subsearch

import (
	"slices"
	"strings"
	"unicode"

	"github.com/davidho/media-explorer/internal/fold"
)

// Norm is text as it is compared: one form of each Chinese character, hiragana
// for katakana, small letters, narrow for full-width. It has exactly as many
// characters as s, so a place found in it is the same place in s.
func Norm(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r) || unicode.IsControl(r):
			return ' '
		case r >= 0xFF01 && r <= 0xFF5E: // full-width letters and signs
			r -= 0xFEE0
		case r >= 0x30A1 && r <= 0x30F6: // katakana
			return r - 0x60
		}
		return unicode.ToLower(r)
	}, fold.String(s))
}

const (
	maxWords = 8
	maxQuery = 200 // characters
)

// Words are the words of what was typed, ready to look for.
func Words(q string) []string {
	if r := []rune(q); len(r) > maxQuery {
		q = string(r[:maxQuery])
	}
	w := strings.Fields(Norm(q))
	return w[:min(len(w), maxWords)]
}

// marks are the places (in characters, end excluded) of words in text.
func marks(text string, words []string) [][2]int {
	have := []rune(Norm(text))
	var all [][2]int
	for _, w := range words {
		want := []rune(w)
		for i := 0; i+len(want) <= len(have); i++ {
			if slices.Equal(have[i:i+len(want)], want) {
				all = append(all, [2]int{i, i + len(want)})
				i += len(want) - 1
			}
		}
	}
	slices.SortFunc(all, func(a, b [2]int) int { return a[0] - b[0] })
	out := [][2]int{}
	for _, m := range all {
		if n := len(out); n > 0 && m[0] <= out[n-1][1] {
			out[n-1][1] = max(out[n-1][1], m[1])
		} else {
			out = append(out, m)
		}
	}
	return out
}
