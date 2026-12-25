package match

import (
	"slices"
	"testing"
)

func TestMatch(t *testing.T) {
	for _, c := range []struct {
		query, text string
		ok          bool
		at          []int
	}{
		{"", "model", true, nil},
		{"mdl", "model", true, []int{0, 2, 4}},
		{"MDL", "Model", true, []int{0, 2, 4}},
		{"ldm", "model", false, nil},
		{"modelo", "model", false, nil},
		{"no", "skill:notas", true, []int{6, 7}},
		{"sn", "skill:notas", true, []int{0, 6}},
		{"án", "Árbol grande, Ándale", true, []int{14, 15}},
	} {
		got, ok := Match(c.query, c.text)
		if ok != c.ok || !slices.Equal(got.At, c.at) {
			t.Errorf("Match(%q, %q) = %v %v, want %v %v", c.query, c.text, got.At, ok, c.at, c.ok)
		}
	}

	// exact, then the start, then the start of a word, then the rest
	last, before := 0, ""
	for i, text := range []string{"help", "helper", "nxy:help", "the-loop"} {
		got, ok := Match("help", text)
		if !ok {
			t.Fatalf("%q does not match", text)
		}
		if i > 0 && got.Score >= last {
			t.Errorf("%q (%d) is not under %q (%d)", text, got.Score, before, last)
		}
		last, before = got.Score, text
	}
}
