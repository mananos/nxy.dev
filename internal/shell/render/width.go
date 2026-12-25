package render

import (
	"math"
	"slices"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
)

// Width is how many cells of a terminal a clean text takes.
func Width(s string) int { return canvas.Width(s) }

type style int

const (
	plain style = iota
	bold
	dim
	italic
	code
	attention // yellow: what asks to be looked at
	live      // what is running
	good      // what was searched for
	mine      // the bar of what the person said
)

// themes are how each style looks, with and without color: with the numbered
// colors, which follow the theme of the terminal.
var (
	colored = [...]canvas.Style{plain: {}, bold: {Bold: true}, dim: {Dim: true}, italic: {Italic: true},
		code: {Fg: canvas.Gold}, attention: {Fg: canvas.Index(3)},
		live: {Bold: true, Fg: canvas.Yellow}, good: {Fg: canvas.Good},
		mine: {Fg: canvas.Gold}}
	colorless = [...]canvas.Style{plain: {}, bold: {Bold: true}, dim: {Dim: true}, italic: {Italic: true},
		code: {}, attention: {Bold: true}, live: {Bold: true}, good: {}, mine: {Bold: true}}
)

func theme(noColor bool) *[9]canvas.Style {
	if noColor {
		return &colorless
	}
	return &colored
}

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
	lead  int    // cells at the start that are not text: a bar or an indent
	right []span // at the end of the row, or after the rest if it does not fit
	fill  bool   // a rule goes on to the end of the row, fading
	// stripe is the color behind the rows, up to their end; the zero one is none
	stripe canvas.Color
	// air is a row that only gives room or draws a line: it is not text
	air  bool
	tail int // cells at the end of a card that are not text
	// card draws the line by itself, in one row, in place of all the rest
	card func(width int, noColor bool) row
}

func text(s string, st style) line { return line{spans: []span{{s, st}}} }

// row is one row of a screen.
type row []canvas.Cell

func (r row) width() int {
	n := 0
	for _, c := range r {
		n += c.Width
	}
	return n
}

// String is what writes the row with its styles, with the colors as they are.
func (r row) String() string {
	out, _ := canvas.Draw(r, canvas.TrueColor)
	return out
}

// piece is one row of a logical line, and what of it is text: what is copied.
type piece struct {
	cells    row
	from, to int    // of cells
	gap      string // left out between it and the row before
	joins    bool   // it goes on from the row before
	air      bool   // nothing of it is copied
}

// pieces are the rows of wrap, told apart from what goes around the text.
func pieces(l line, width int, noColor bool) []piece {
	rows, gaps := wrapGaps(l, width, noColor)
	n := math.MaxInt // cells of the text, without what follows it
	if l.card == nil {
		n = 0
		for _, sp := range l.spans {
			n += len(canvas.Cells(sp.text, canvas.Style{}))
		}
	}
	hang := l.hang
	if hang > max(width, 2)/2 {
		hang = 0
	}
	out := make([]piece, len(rows))
	at := 0 // the cell of the line the row starts with
	for i, r := range rows {
		indent, gap := 0, ""
		if i > 0 {
			indent = hang
		}
		if i < len(gaps) {
			gap = gaps[i]
		}
		at += len(gap)
		from := min(max(indent, l.lead-at+indent), len(r))
		to := len(r)
		if l.card != nil {
			to = max(to-l.tail, from)
		}
		if n != math.MaxInt {
			to = max(min(to, n-at+indent), from)
		}
		out[i] = piece{cells: r, from: from, to: to, gap: gap, joins: i > 0, air: l.air}
		at += len(r) - indent
	}
	return out
}

// wrap cuts a logical line in rows of at most width cells, between words when it
// can.
func wrap(l line, width int, noColor bool) []row {
	rows, _ := wrapGaps(l, width, noColor)
	return rows
}

// striped puts the stripe behind rows.
func striped(rows []row, behind canvas.Color, width int) []row {
	for y, r := range rows {
		out := slices.Clone(r)
		for used := out.width(); used < width; used++ {
			out = append(out, canvas.Cell{Text: " ", Width: 1})
		}
		for i, c := range out {
			if c.Style.Bg == 0 {
				out[i].Style.Bg = behind
			}
		}
		rows[y] = out
	}
	return rows
}

// wrapGaps is wrap, with what canvas.WrapGaps leaves out.
func wrapGaps(l line, width int, noColor bool) ([]row, []string) {
	width = max(width, 2)
	if l.stripe != 0 && !noColor {
		from := l.stripe
		l.stripe = 0
		rows, gaps := wrapGaps(l, width, noColor)
		return striped(rows, from, width), gaps
	}
	if l.card != nil {
		return []row{l.card(width, noColor)}, nil
	}
	styles := theme(noColor)
	cellsOf := func(spans []span) (out []canvas.Cell) {
		for _, sp := range spans {
			out = append(out, canvas.Cells(sp.text, styles[sp.style])...)
		}
		return out
	}
	cells := cellsOf(l.spans)
	if l.fill {
		n := max(width-row(cells).width(), 0)
		rule := canvas.Cells(strings.Repeat("─", n), styles[dim])
		if !noColor {
			for i := range rule {
				rule[i].Style = canvas.Style{Fg: canvas.Mix(canvas.Border, canvas.Background, i, n)}
			}
		}
		cells = append(cells, rule...)
	}
	if len(l.right) > 0 {
		end := cellsOf(l.right)
		if gap := width - row(cells).width() - row(end).width(); gap >= 2 {
			cells = append(cells, canvas.Cells(strings.Repeat(" ", gap), canvas.Style{})...)
			return []row{append(cells, end...)}, nil
		}
		cells = append(append(cells, canvas.Cells("  ", canvas.Style{})...), end...)
	}
	if l.cut {
		return []row{canvas.Truncate(cells, width)}, nil
	}
	var out []row
	wrapped, gaps := canvas.WrapGaps(cells, width, l.hang)
	for _, r := range wrapped {
		out = append(out, r)
	}
	return out, gaps
}
