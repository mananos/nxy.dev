package render

import (
	"slices"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// Question is a text to read with the options that answer it, on a whole screen
// of its own, before any conversation.
type Question struct {
	Words   *words.Words // of the keys and of what is not shown
	NoColor bool         // the terminal is given no color
	// Text are its rows before cutting them to the width, an empty one blank; one
	// that starts with "·" is of a list.
	Text    [][]canvas.Cell
	Options []string
	Chosen  int // from 0
	// EscKeys are the keys told after those that choose, as keyRow takes them.
	EscKeys string

	top  int // the first row of the text that is shown, when it does not fit
	page int // the rows a page of it moves
}

// Scroll moves the text pages pages and rows rows down, or up if negative.
func (q *Question) Scroll(pages, rows int) {
	q.top = max(q.top+rows+pages*q.page, 0)
}

// Rows are the screen on width by height cells: beside all the biggest dog that
// fits whole, or else the name over the text, or else the text alone, which is gone
// through with the options in sight if it does not fit.
func (q *Question) Rows(width, height int) [][]canvas.Cell {
	margin := 1
	if width >= marginFrom {
		margin = questionMargin
	}
	column := func(left int) int { return max(min(width-left-1, readingWidth), 2) }
	q.page = 0

	for _, dog := range Dogs(q.NoColor) {
		left := 2*margin + row(dog[0]).width()
		inner := column(left)
		if inner < questionColumn {
			continue
		}
		beside := slices.Concat(Logo(q.NoColor), [][]canvas.Cell{nil}, q.body(inner), q.below(inner, false, true))
		tall := max(len(beside), len(dog))
		if tall+1 > height {
			continue
		}
		out := [][]canvas.Cell{nil}
		for i := range tall {
			side := canvas.Cells(strings.Repeat(" ", left), canvas.Style{})
			if i < len(dog) {
				side = slices.Concat(indent(margin), dog[i], indent(margin))
			}
			if i < len(beside) {
				side = append(side, beside[i]...)
			}
			out = append(out, side)
		}
		return out
	}

	inner := column(margin)
	body, below := q.body(inner), q.below(inner, false, true)
	placed := func(rows ...[][]canvas.Cell) [][]canvas.Cell {
		all := slices.Concat(rows...)
		var out [][]canvas.Cell
		if len(all) < height {
			out = append(out, nil) // a blank row above
		}
		for _, r := range all {
			if len(r) > 0 {
				r = slices.Concat(indent(margin), r)
			}
			out = append(out, r)
		}
		return out
	}
	name := Logo(q.NoColor)
	if row(name[len(name)-1]).width() <= inner && 1+len(name)+1+len(body)+len(below) <= height {
		return placed(name, [][]canvas.Cell{nil}, body, below)
	}
	if len(body)+len(below) <= height {
		return placed(body, below)
	}

	below = q.below(inner, true, true)
	if len(below) > height-2 {
		below = q.below(inner, true, false)
	}
	room := max(height-len(below), 0)
	switch {
	case room == 0:
		return placed(below[max(len(below)-height, 0):])
	case room == 1:
		q.top = min(q.top, len(body)-1)
		q.page = 1
		return placed(body[q.top:q.top+1], below)
	}
	shown := room - 1 // the last says what is not shown
	q.page = max(shown-1, 1)
	q.top = min(q.top, max(len(body)-shown, 0))
	end := min(q.top+shown, len(body))
	note := q.Words.Say("shell.box.hidden", "above", q.top, "below", len(body)-end)
	said := wrap(line{spans: []span{{note, dim}}, cut: true}, inner, q.NoColor)[0]
	return placed(body[q.top:end], [][]canvas.Cell{said}, below)
}

func indent(n int) []canvas.Cell { return canvas.Cells(strings.Repeat(" ", n), canvas.Style{}) }

// body is the text cut in rows of at most width cells, between words.
func (q *Question) body(width int) [][]canvas.Cell {
	var out [][]canvas.Cell
	for _, l := range q.Text {
		if len(l) == 0 {
			out = append(out, nil)
			continue
		}
		if q.NoColor { // not even bold
			l = slices.Clone(l)
			for i := range l {
				l[i].Style = canvas.Style{}
			}
		}
		hang := 0
		if l[0].Text == "·" {
			hang = 2
		}
		rows, _ := canvas.WrapGaps(l, width, hang)
		out = append(out, rows...)
	}
	return out
}

// below are the options and the keys, in rows of at most width cells: scrolls
// tells the keys that go through the text, and airy leaves blank rows.
func (q *Question) below(width int, scrolls, airy bool) [][]canvas.Cell {
	said := optionKeys(q.Words) + " · " + q.EscKeys
	if scrolls {
		said += " · " + q.Words.Say("shell.trust.keys_scroll")
	}
	var out [][]canvas.Cell
	if airy {
		out = append(out, nil)
	}
	options, _, _, _ := optionRows(q.Options, q.Chosen, width, q.NoColor)
	for _, r := range options {
		out = append(out, r)
	}
	if airy {
		out = append(out, nil)
	}
	for _, r := range keyRows(said, width, q.NoColor) {
		out = append(out, r)
	}
	return out
}
