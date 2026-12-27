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
	harmful   // orange: what a command destroys
	live      // what is running
	good      // what was searched for
	mine      // the bar of what the person said
	// the parts of a block of code, and the name of its language
	codeText
	codeKeyword
	codeName
	codeString
	codeNumber
	codeComment
	codeAdded
	codeRemoved
	codeLang
	// headings of the first and second level, and the text of a link
	headingTop
	headingSecond
	linkText
	tableHead // the header of a table
	styleCount
)

// themes are how each style looks, with and without color: with the numbered
// colors, which follow the theme of the terminal.
var (
	colored = [styleCount]canvas.Style{plain: {}, bold: {Bold: true}, dim: {Dim: true}, italic: {Italic: true},
		code: {Fg: canvas.Gold}, attention: {Fg: canvas.Index(3)}, harmful: {Fg: canvas.Warning},
		live: {Bold: true, Fg: canvas.Yellow}, good: {Fg: canvas.Good},
		mine: {Fg: canvas.Gold}, codeText: {Fg: canvas.Text}, codeKeyword: {Fg: canvas.Keyword},
		codeName: {Fg: canvas.Name}, codeString: {Fg: canvas.Literal}, codeNumber: {Fg: canvas.Number},
		codeComment: {Fg: canvas.Faint}, codeAdded: {Fg: canvas.Good}, codeRemoved: {Fg: canvas.Bad},
		codeLang: {Fg: canvas.Faint}, headingTop: {Bold: true, Fg: canvas.Gold},
		headingSecond: {Bold: true, Fg: canvas.Gold}, linkText: {Fg: canvas.Name},
		tableHead: {Fg: canvas.Secondary}}
	// the parts of code are left as the terminal writes
	colorless = [styleCount]canvas.Style{plain: {}, bold: {Bold: true}, dim: {Dim: true}, italic: {Italic: true},
		code: {}, attention: {Bold: true}, harmful: {Bold: true}, live: {Bold: true}, good: {}, mine: {Bold: true}, codeLang: {Dim: true},
		headingTop: {Bold: true}, headingSecond: {Bold: true, Reverse: true},
		tableHead: {Bold: true}}
)

func theme(noColor bool) *[styleCount]canvas.Style {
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
	air bool
	// aside is not copied either, but stays in the terminal
	aside bool
	inset int // cells at the start with nothing behind: the margin
	tail  int // cells at the end of a card that are not text
	// said is the text of a card, by which it is found
	said string
	// apart: its rows are not one text that was cut, and are copied each alone
	apart bool
	// card draws the line by itself, in the rows it takes, in place of all the
	// rest
	card func(width int, noColor bool) []row
	// retry is the advice to try a failed turn again with a key: it is drawn only
	// while the key does
	retry bool
	// table takes the rows its width asks for, in place of the spans after the
	// indent
	table *table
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
	// the rows are told apart without what is behind, which fills them up
	bare := l
	bare.stripe = 0
	rows, gaps := wrapGaps(bare, width, noColor)
	n := math.MaxInt // cells of the text, without what follows it
	if l.card == nil && l.table == nil {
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
		if l.card != nil { // every row of it has what goes around its text
			from = min(l.lead, len(r))
			to = max(to-l.tail, from)
		}
		if n != math.MaxInt {
			to = max(min(to, n-at+indent), from)
		}
		out[i] = piece{cells: r, from: from, to: to, gap: gap, joins: i > 0 && l.table == nil && !l.apart, air: l.air || l.aside}
		at += len(r) - indent
	}
	if l.stripe != 0 && !noColor {
		for i, r := range backed(rows, l, max(width, 2)) {
			out[i].cells = r
		}
	}
	return out
}

// backed puts behind the rows of a line its stripe, from its inset on.
func backed(rows []row, l line, width int) []row {
	rows = striped(rows, l.stripe, width)
	for _, r := range rows {
		for i := range min(l.inset, len(r)) {
			r[i].Style.Bg = 0
		}
	}
	return rows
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

// cellsOf are the cells of spans with the styles of a theme.
func cellsOf(spans []span, styles *[styleCount]canvas.Style) (out []canvas.Cell) {
	for _, sp := range spans {
		out = append(out, canvas.Cells(sp.text, styles[sp.style])...)
	}
	return out
}

// wrapGaps is wrap, with what canvas.WrapGaps leaves out.
func wrapGaps(l line, width int, noColor bool) ([]row, []string) {
	width = max(width, 2)
	if l.stripe != 0 && !noColor {
		bare := l
		bare.stripe = 0
		rows, gaps := wrapGaps(bare, width, noColor)
		return backed(rows, l, width), gaps
	}
	if l.card != nil {
		return l.card(width, noColor), nil
	}
	styles := theme(noColor)
	if l.table != nil {
		indent := l.hang
		if indent > width/2 {
			indent = 0
		}
		rows := l.table.draw(width-indent, noColor)
		margin := canvas.Cells(strings.Repeat(" ", indent), canvas.Style{})
		for i, r := range rows {
			rows[i] = append(slices.Clone(margin), r...)
		}
		return rows, nil
	}
	cells := cellsOf(l.spans, styles)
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
		end := cellsOf(l.right, styles)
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
