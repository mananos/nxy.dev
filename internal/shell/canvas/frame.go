package canvas

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	// the terminal shows what is between these two at once, if it knows them
	syncStart = "\x1b[?2026h"
	syncEnd   = "\x1b[?2026l"
)

// Frame draws whole screens, one after another, sending of each row only the
// part that changed and never erasing the screen. The zero Frame has drawn
// nothing. It is not safe for concurrent use.
type Frame struct {
	Level Level

	drawn                []drawnRow // the rows on the screen
	width, height        int
	cursorRow, cursorCol int
}

// drawnRow is a row as it is on the screen, a cell for each column: one of two
// columns is followed by one of none, and after used they are blank.
type drawnRow struct {
	cells []Cell
	used  int
}

// Reset forgets what is on the screen, for the next frame to be sent whole.
func (f *Frame) Reset() { f.drawn = nil }

// Paint returns what has to be written for a screen of width by height cells to
// show rows, with the cursor at cursorRow and cursorCol, or hidden if cursorRow
// is negative. It is "" if the screen already shows that. What does not fit is
// left out.
func (f *Frame) Paint(rows [][]Cell, width, height, cursorRow, cursorCol int) string {
	width, height = max(width, 0), max(height, 0)
	if width != f.width || height != f.height {
		f.drawn = nil // the terminal moved what it showed
		f.width, f.height = width, height
	}
	all := len(f.drawn) != height
	if all {
		f.drawn = make([]drawnRow, height)
	}
	var changed strings.Builder
	for y := range height {
		var cells []Cell
		if y < len(rows) {
			cells = fit(rows[y], width)
		}
		now := columns(cells, width)
		from, to := 0, width
		if !all {
			var differs bool
			if from, to, differs = f.span(f.drawn[y], now); !differs {
				continue
			}
		}
		f.drawn[y] = now
		// past what is used there is nothing to write: it is erased
		text, _ := Draw(now.cells[from:max(from, min(to, now.used))], f.Level)
		if to > now.used {
			text += "\x1b[K" // at full width it would erase the last cell
		}
		fmt.Fprintf(&changed, "\x1b[%d;%dH%s", y+1, from+1, text)
	}
	if !all && changed.Len() == 0 && cursorRow == f.cursorRow && cursorCol == f.cursorCol {
		return ""
	}
	f.cursorRow, f.cursorCol = cursorRow, cursorCol

	var out strings.Builder
	// without autowrap a width measured short cuts a row instead of moving others
	out.WriteString(syncStart + "\x1b[?25l\x1b[?7l")
	out.WriteString(changed.String())
	out.WriteString("\x1b[?7h")
	if cursorRow >= 0 {
		fmt.Fprintf(&out, "\x1b[%d;%dH\x1b[?25h", cursorRow+1, cursorCol+1)
	}
	out.WriteString(syncEnd)
	return out.String()
}

// span are the columns of a row to be sent, from from to to, and whether any
// is. A wide letter goes whole. Terminals do not agree on the width of the
// characters made of several runes, so what would come after one is not placed
// by it: such a row goes whole.
func (f *Frame) span(old, now drawnRow) (from, to int, differs bool) {
	same := func(a, b Cell) bool {
		return a.Text == b.Text && a.Width == b.Width && (a.Style == b.Style || a.Style.codes(f.Level) == b.Style.codes(f.Level))
	}
	width := len(now.cells)
	for from < width && same(old.cells[from], now.cells[from]) {
		from++
	}
	if from == width {
		return 0, 0, false
	}
	to = width
	for same(old.cells[to-1], now.cells[to-1]) {
		to--
	}
	several := func(c Cell) bool { return utf8.RuneCountInString(c.Text) > 1 }
	if slices.ContainsFunc(old.cells, several) || slices.ContainsFunc(now.cells, several) {
		return 0, width, true
	}
	for from > 0 && (old.cells[from].Width == 0 || now.cells[from].Width == 0) {
		from--
	}
	for to < width && (old.cells[to].Width == 0 || now.cells[to].Width == 0) {
		to++
	}
	return from, to, true
}

// columns puts the cells of a row, which fit in it, each on its column.
func columns(cells []Cell, width int) drawnRow {
	out := make([]Cell, 0, width)
	last, before := -1, "" // the one of the last letter, and what is over none yet
	for _, c := range cells {
		if c.Width == 0 {
			if last < 0 {
				before += c.Text
			} else {
				out[last].Text += c.Text
			}
			continue
		}
		c.Text, before = before+c.Text, ""
		last = len(out)
		out = append(out, c)
		for range c.Width - 1 {
			out = append(out, Cell{Style: c.Style})
		}
	}
	used := len(out)
	for len(out) < width {
		out = append(out, Cell{Text: " ", Width: 1})
	}
	return drawnRow{out, used}
}

// fit leaves out the cells that do not fit in a row.
func fit(cells []Cell, width int) []Cell {
	used := 0
	for i, c := range cells {
		if used+c.Width > width {
			return cells[:i]
		}
		used += c.Width
	}
	return cells
}
