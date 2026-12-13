// Package fold makes text comparable however its characters are written:
// simplified Chinese, traditional Chinese and Japanese forms become one.
package fold

import (
	_ "embed"
	"strings"
)

// Forms lists the characters: every line holds all the forms of one, and
// lines starting with "#" are comments. The web app uses the same list.
//
// The name index and the details are stored folded: a change to the list needs
// a migration that folds them again, as schema_v9.sql does.
//
//go:embed forms.txt
var Forms string

var to = func() map[rune]rune {
	m := map[rune]rune{}
	for line := range strings.Lines(Forms) {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}
		var first rune
		for i, r := range line {
			if i == 0 {
				first = r
			} else {
				m[r] = first
			}
		}
	}
	return m
}()

// String replaces each character by the one form that stands for all of its
// forms. The number of characters stays the same.
func String(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x3400 {
			return r
		}
		if f, ok := to[r]; ok {
			return f
		}
		return r
	}, s)
}
