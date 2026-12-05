package tools

import (
	"strings"
	"unicode/utf8"
)

func isBoxRune(r rune) bool { return r >= 0x2500 && r <= 0x259F }

// CleanD2Text fixes the txt d2 returns. d2 adds a space after every multi-byte letter ("Má quina");
// the space is dropped and put back before the next box character or gap, so the borders stay
// aligned. Rows of only blanks and vertical bars that start with a bar (padding inside the boxes)
// are removed. Trailing blanks are trimmed.
func CleanD2Text(lines []string) []string {
	out := make([]string, 0, len(lines))
	rows := make([][]rune, len(lines))
	for i, l := range lines {
		rows[i] = []rune(strings.TrimRight(l, " \t"))
	}
	for i, l := range rows {
		if isD2Padding(rows, i) {
			continue
		}
		out = append(out, fixD2Row(string(l)))
	}
	return out
}

func onlyBars(r []rune) (first, last, bars int, ok bool) {
	first, last = -1, -1
	for i, c := range r {
		switch c {
		case '│':
			if first < 0 {
				first = i
			}
			last = i
			bars++
		case ' ':
		default:
			return 0, 0, 0, false
		}
	}
	return first, last, bars, bars > 0
}

func isBoxEdge(r []rune, col int) bool {
	if col >= len(r) {
		return false
	}
	switch r[col] {
	case '│', '┌', '┐', '└', '┘':
		return true
	}
	return false
}

// isD2Padding: a row of only bars is padding when it starts with a bar, or when its outer bars sit
// on box sides (the nearest row above or below has a side or corner at both columns). Edges between
// boxes (a lone bar, or parallel ones under the box bottoms) stay.
func isD2Padding(rows [][]rune, i int) bool {
	first, last, bars, ok := onlyBars(rows[i])
	if !ok {
		return false
	}
	if first == 0 {
		return true
	}
	if bars < 2 {
		return false
	}
	for _, d := range []int{-1, 1} {
		for j := i + d; j >= 0 && j < len(rows); j += d {
			if _, _, _, pad := onlyBars(rows[j]); pad {
				continue
			}
			if isBoxEdge(rows[j], first) && isBoxEdge(rows[j], last) {
				return true
			}
			break
		}
	}
	return false
}

func fixD2Row(l string) string {
	rs := []rune(l)
	var b strings.Builder
	pending := 0
	flush := func() {
		b.WriteString(strings.Repeat(" ", pending))
		pending = 0
	}
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case isBoxRune(r):
			flush()
			b.WriteRune(r)
		case r == ' ':
			if pending > 0 && (i+1 >= len(rs) || rs[i+1] == ' ' || isBoxRune(rs[i+1])) {
				flush()
			}
			b.WriteRune(r)
		default:
			b.WriteRune(r)
			if utf8.RuneLen(r) > 1 && i+1 < len(rs) && rs[i+1] == ' ' {
				pending++
				i++
			}
		}
	}
	return strings.TrimRight(b.String(), " \t")
}
