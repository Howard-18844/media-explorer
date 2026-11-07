package media

import "testing"

func TestNaturalLess(t *testing.T) {
	if !NaturalLess("ep2", "ep10") || NaturalLess("ep10", "ep2") {
		t.Error("ep2 < ep10")
	}
	if !NaturalLess("file 9", "file 10") {
		t.Error("file 9 < file 10")
	}
	// case-insensitive: differing only by case must not flip relative to others
	if !NaturalLess("a", "B") || !NaturalLess("A", "b") || NaturalLess("B", "a") {
		t.Error("case-insensitive ordering")
	}
	// A/a deterministic and antisymmetric
	if NaturalLess("A", "a") == NaturalLess("a", "A") {
		t.Error("A/a must be strictly ordered one way")
	}
	if NaturalLess("A", "A") {
		t.Error("irreflexive")
	}
	// leading zeros deterministic
	if NaturalLess("01", "1") == NaturalLess("1", "01") {
		t.Error("01 vs 1 must be strictly ordered one way")
	}
	if !NaturalLess("01", "2") || NaturalLess("2", "01") {
		t.Error("01 < 2")
	}
}
