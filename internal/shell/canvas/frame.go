package canvas

import (
	"fmt"
	"strings"
)

const (
	// the terminal shows what is between these two at once, if it knows them
	syncStart = "\x1b[?2026h"
	syncEnd   = "\x1b[?2026l"
)

// Frame draws whole screens, one after another, sending only the rows that
// changed and never erasing the screen. The zero Frame has drawn nothing. It is
// not safe for concurrent use.
type Frame struct {
	Level Level

	drawn                []string // the rows on the screen, as they were sent
	width, height        int
	cursorRow, cursorCol int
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
		f.drawn = make([]string, height)
	}
	var changed strings.Builder
	for y := range height {
		var cells []Cell
		if y < len(rows) {
			cells = fit(rows[y], width)
		}
		row, used := Draw(cells, f.Level)
		if used < width {
			row += "\x1b[K" // at full width it would erase the last cell
		}
		if !all && row == f.drawn[y] {
			continue
		}
		f.drawn[y] = row
		fmt.Fprintf(&changed, "\x1b[%d;1H%s", y+1, row)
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
