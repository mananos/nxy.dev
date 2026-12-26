package input

import (
	"unicode"

	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
)

// Line is a row of a text as it is seen: its bytes from Start to End, without
// the new line that ends it.
type Line struct{ Start, End int }

// Lay shares s out in the rows it is seen in, width cells each, cutting between
// words; only a word longer than a row is cut. The spaces a row ends with stay
// on it even if they do not fit. With no width, only new lines cut. A whole
// stretch of s goes as one character, unless it is wider than a row.
func Lay(s string, width int, whole ...Line) []Line {
	var out []Line
	start, used := 0, 0
	word, before := 0, 0 // where the last word of the row starts, and the cells before it
	spaced := false
	for i := 0; i < len(s); {
		g, _ := canvas.Cluster(s[i:])
		if g[0] == '\n' {
			out = append(out, Line{start, i})
			i++
			start, used, word, spaced = i, 0, i, false
			continue
		}
		w := cells(g)
		tag := false
		for _, span := range whole {
			if span.Start != i {
				continue
			}
			all := 0
			for _, c := range clusters(s[span.Start:span.End]) {
				all += cells(c)
			}
			if width <= 0 || all <= width {
				g, w, tag = s[span.Start:span.End], all, true
			}
		}
		space := g == " " || g == "\t"
		if tag || !space && spaced {
			word, before = i, used
		}
		if !space && width > 0 && used > 0 && used+w > width {
			if word > start {
				out = append(out, Line{start, word})
				start, used = word, used-before
			}
			if used > 0 && used+w > width { // the word alone does not fit either
				out = append(out, Line{start, i})
				start, used = i, 0
			}
			word, before = start, 0
		}
		spaced = space || tag // what follows a whole one may start a row
		used += w
		i += len(g)
	}
	return append(out, Line{start, len(s)})
}

// cells is how much of a row a character takes once drawn: a tab is drawn as
// four spaces, and what would give the terminal an order is not drawn.
func cells(g string) int {
	switch r := []rune(g)[0]; {
	case r == '\t':
		return 4
	case r == 0x2028 || r == 0x2029:
		return 1
	case unicode.IsControl(r), r == 0x200e || r == 0x200f, r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
		return 0
	}
	_, w := canvas.Cluster(g)
	return w
}
