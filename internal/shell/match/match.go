// Package match is the flexible search of the lists: the letters of what is
// written, in order but not necessarily together.
package match

import (
	"slices"
	"unicode"
)

// Result is how a text matches.
type Result struct {
	Score int   // higher matches better: exact, start, start of a word, letters
	At    []int // the runes of the text that match
}

// The ways of matching, the best last.
const (
	letters = iota + 1
	wordStart
	start
	exact
)

// Match reports whether text has the letters of query in order, without telling
// upper from lower case. Any text matches an empty query.
func Match(query, text string) (Result, bool) {
	q, t := lower(query), lower(text)
	if len(q) == 0 {
		return Result{}, true
	}
	// together, at the start of a word
	for i := 0; i+len(q) <= len(t); i++ {
		if !starts(t, i) || !slices.Equal(t[i:i+len(q)], q) {
			continue
		}
		score := wordStart
		switch {
		case i == 0 && len(q) == len(t):
			score = exact
		case i == 0:
			score = start
		}
		return Result{score, span(i, len(q))}, true
	}
	var at []int
	for i := 0; i < len(t) && len(at) < len(q); i++ {
		if t[i] == q[len(at)] {
			at = append(at, i)
		}
	}
	if len(at) < len(q) {
		return Result{}, false
	}
	return Result{letters, at}, true
}

func lower(s string) []rune {
	out := []rune(s)
	for i, r := range out {
		out[i] = unicode.ToLower(r)
	}
	return out
}

// starts reports whether a word starts at i.
func starts(t []rune, i int) bool {
	return i == 0 || !unicode.IsLetter(t[i-1]) && !unicode.IsDigit(t[i-1])
}

func span(from, n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = from + i
	}
	return out
}
