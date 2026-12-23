package render

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// wide are the ranges drawn on two cells: East Asian wide and emoji.
var wide = [][2]rune{
	{0x1100, 0x115f}, {0x231a, 0x231b}, {0x2329, 0x232a}, {0x23e9, 0x23ec}, {0x23f0, 0x23f0}, {0x23f3, 0x23f3},
	{0x25fd, 0x25fe}, {0x2614, 0x2615}, {0x2648, 0x2653}, {0x267f, 0x267f}, {0x2693, 0x2693}, {0x26a1, 0x26a1},
	{0x26aa, 0x26ab}, {0x26bd, 0x26be}, {0x26c4, 0x26c5}, {0x26ce, 0x26ce}, {0x26d4, 0x26d4}, {0x26ea, 0x26ea},
	{0x26f2, 0x26f3}, {0x26f5, 0x26f5}, {0x26fa, 0x26fa}, {0x26fd, 0x26fd}, {0x2705, 0x2705}, {0x270a, 0x270b},
	{0x2728, 0x2728}, {0x274c, 0x274c}, {0x274e, 0x274e}, {0x2753, 0x2755}, {0x2757, 0x2757}, {0x2795, 0x2797},
	{0x27b0, 0x27b0}, {0x27bf, 0x27bf}, {0x2b1b, 0x2b1c}, {0x2b50, 0x2b50}, {0x2b55, 0x2b55}, {0x2e80, 0x303e},
	{0x3041, 0x33ff}, {0x3400, 0x4dbf}, {0x4e00, 0x9fff}, {0xa000, 0xa4cf}, {0xa960, 0xa97f}, {0xac00, 0xd7a3},
	{0xf900, 0xfaff}, {0xfe10, 0xfe19}, {0xfe30, 0xfe6f}, {0xff00, 0xff60}, {0xffe0, 0xffe6}, {0x1f004, 0x1f004},
	{0x1f0cf, 0x1f0cf}, {0x1f18e, 0x1f18e}, {0x1f191, 0x1f19a}, {0x1f200, 0x1f2ff}, {0x1f300, 0x1f64f},
	{0x1f680, 0x1f6ff}, {0x1f7e0, 0x1f7eb}, {0x1f900, 0x1f9ff}, {0x1fa70, 0x1faff}, {0x20000, 0x3fffd},
}

const (
	joiner       = '\u200d'
	emojiVariant = '\ufe0f'
)

// zero reports whether a rune is drawn over the one before it.
func zero(r rune) bool {
	return unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf) ||
		r >= 0x1160 && r <= 0x11ff || r >= 0x1f3fb && r <= 0x1f3ff
}

func runeWidth(r rune) int {
	if zero(r) {
		return 0
	}
	i, found := slices.BinarySearchFunc(wide, r, func(w [2]rune, r rune) int { return int(w[0] - r) })
	if found || i > 0 && r <= wide[i-1][1] {
		return 2
	}
	return 1
}

// cluster is what s starts with that is seen as one character, and its cells.
func cluster(s string) (string, int) {
	r, n := utf8.DecodeRuneInString(s)
	w := runeWidth(r)
	joined := r == joiner
	for n < len(s) {
		next, size := utf8.DecodeRuneInString(s[n:])
		switch {
		case joined:
			joined = false
		case next == joiner:
			joined = true
		case next == emojiVariant:
			if w == 1 {
				w = 2
			}
		case !zero(next):
			return s[:n], w
		}
		n += size
	}
	return s[:n], w
}

// Width is how many cells of a terminal a clean text takes.
func Width(s string) int {
	total := 0
	for s != "" {
		c, w := cluster(s)
		total += w
		s = s[len(c):]
	}
	return total
}

type style int

const (
	plain style = iota
	bold
	dim
	italic
	code
	attention // yellow: what asks to be looked at
)

// sgr are the parameters of each style, with and without color.
var (
	colored   = [...]string{plain: "", bold: "1", dim: "2", italic: "3", code: "36", attention: "33"}
	colorless = [...]string{plain: "", bold: "1", dim: "2", italic: "3", code: "", attention: "1"}
)

type span struct {
	text  string // clean, without "\n"
	style style
}

// line is a logical line: it takes one row or more according to the width.
type line struct {
	spans []span
	hang  int  // indent of the rows after the first
	cut   bool // one row, cut, instead of wrapped
	// whole is one row in the history however long, with no cuts of its own, so
	// that it is copied at once. What is drawn again wraps it.
	whole bool
}

func text(s string, st style) line { return line{spans: []span{{s, st}}} }

type row struct {
	out   string // with its styles
	width int
}

type cell struct {
	g     string
	w     int
	style style
}

// wrap cuts a logical line in rows of at most width cells, between words when it
// can.
func wrap(l line, width int, noColor bool) []row {
	width = max(width, 2)
	var cells []cell
	for _, sp := range l.spans {
		for s := sp.text; s != ""; {
			g, w := cluster(s)
			cells = append(cells, cell{g, w, sp.style})
			s = s[len(g):]
		}
	}
	if l.cut {
		return []row{draw(truncate(cells, width), noColor)}
	}
	hang := l.hang
	if hang > width/2 {
		hang = 0
	}
	var out []row
	var cur []cell
	used := 0
	for i := 0; i < len(cells); i++ {
		c := cells[i]
		if used+c.w <= width || len(cur) == 0 {
			cur, used = append(cur, c), used+c.w
			continue
		}
		// break at the last space, unless it is part of the indent
		at := len(cur)
		if c.g != " " {
			for j := len(cur) - 1; j > 0 && j >= l.hang; j-- {
				if cur[j].g == " " {
					at = j
					break
				}
			}
		}
		rest := slices.Clone(cur[at:])
		out = append(out, draw(cur[:at], noColor))
		for len(rest) > 0 && rest[0].g == " " {
			rest = rest[1:]
		}
		cur, used = nil, hang
		for range hang {
			cur = append(cur, cell{g: " ", w: 1})
		}
		for _, r := range rest {
			cur, used = append(cur, r), used+r.w
		}
		if c.g == " " && len(rest) == 0 {
			continue
		}
		i-- // place it on the new row
	}
	if len(cur) > 0 || len(out) == 0 {
		out = append(out, draw(cur, noColor))
	}
	return out
}

func truncate(cells []cell, width int) []cell {
	used := 0
	for _, c := range cells {
		used += c.w
	}
	if used <= width {
		return cells
	}
	used = 0
	for i, c := range cells {
		if used+c.w > width-1 {
			return append(slices.Clip(cells[:i]), cell{"…", 1, c.style})
		}
		used += c.w
	}
	return cells
}

func draw(cells []cell, noColor bool) row {
	codes := colored
	if noColor {
		codes = colorless
	}
	var out strings.Builder
	width, open := 0, ""
	for _, c := range cells {
		if want := codes[c.style]; want != open {
			if open != "" {
				out.WriteString("\x1b[0m")
			}
			if want != "" {
				out.WriteString("\x1b[" + want + "m")
			}
			open = want
		}
		out.WriteString(c.g)
		width += c.w
	}
	if open != "" {
		out.WriteString("\x1b[0m")
	}
	return row{out.String(), width}
}
