// Package canvas is what a screen of a terminal is drawn with: how wide a text
// is, cells with their styles, rows cut to a width and frames. It is pure.
//
// The texts it takes are clean: without control characters.
package canvas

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

// Cluster is what s starts with that is seen as one character, and its cells.
func Cluster(s string) (string, int) {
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
		c, w := Cluster(s)
		total += w
		s = s[len(c):]
	}
	return total
}

// Style is how a cell looks. The zero Style is that of the terminal.
type Style struct {
	Fg, Bg            Color
	Bold, Dim, Italic bool
	Reverse           bool // the two colors change places
}

// Cell is one character seen, on Width cells of the terminal.
type Cell struct {
	Text  string
	Width int
	Style Style
}

// Cells cuts a clean text, without "\n", in cells of a style.
func Cells(s string, st Style) []Cell {
	var out []Cell
	for s != "" {
		g, w := Cluster(s)
		out = append(out, Cell{g, w, st})
		s = s[len(g):]
	}
	return out
}

// WrapGaps cuts cells in rows of at most width cells, between words when it can.
// The rows after the first are indented hang cells. gaps are the spaces left out
// between each row and the one before it, to put them together again.
func WrapGaps(cells []Cell, width, hang int) (out [][]Cell, gaps []string) {
	width = max(width, 2)
	indent := hang
	if indent > width/2 {
		indent = 0
	}
	var cur []Cell
	used := 0
	gap := "" // left out before cur
	for i := 0; i < len(cells); i++ {
		c := cells[i]
		if used+c.Width <= width || len(cur) == 0 {
			cur, used = append(cur, c), used+c.Width
			continue
		}
		// break at the last space, unless it is part of the indent
		at := len(cur)
		if c.Text != " " {
			for j := len(cur) - 1; j > 0 && j >= hang; j-- {
				if cur[j].Text == " " {
					at = j
					break
				}
			}
		}
		rest := slices.Clone(cur[at:])
		out, gaps = append(out, cur[:at]), append(gaps, gap)
		gap = ""
		for len(rest) > 0 && rest[0].Text == " " {
			rest, gap = rest[1:], gap+" "
		}
		cur, used = nil, indent
		for range indent {
			cur = append(cur, Cell{Text: " ", Width: 1})
		}
		for _, r := range rest {
			cur, used = append(cur, r), used+r.Width
		}
		if c.Text == " " && len(rest) == 0 {
			gap += " "
			continue
		}
		i-- // place it on the new row
	}
	if len(cur) > 0 || len(out) == 0 {
		out, gaps = append(out, cur), append(gaps, gap)
	}
	return out, gaps
}

// Truncate cuts cells to one row of width cells, ending in an ellipsis if
// something is left out.
func Truncate(cells []Cell, width int) []Cell {
	used := 0
	for _, c := range cells {
		used += c.Width
	}
	if used <= width {
		return cells
	}
	used = 0
	for i, c := range cells {
		if used+c.Width > width-1 {
			return append(slices.Clip(cells[:i]), Cell{"…", 1, c.Style})
		}
		used += c.Width
	}
	return cells
}

// Draw returns what writes cells with their styles at a level of color, leaving
// the terminal with its own style, and the cells it takes.
func Draw(cells []Cell, level Level) (string, int) {
	var out strings.Builder
	width, open := 0, ""
	for _, c := range cells {
		if want := c.Style.codes(level); want != open {
			if open != "" {
				out.WriteString("\x1b[0m")
			}
			if want != "" {
				out.WriteString("\x1b[" + want + "m")
			}
			open = want
		}
		out.WriteString(c.Text)
		width += c.Width
	}
	if open != "" {
		out.WriteString("\x1b[0m")
	}
	return out.String(), width
}
