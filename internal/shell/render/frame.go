package render

import (
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
)

// The one frame of the shell, a thin line with its title on it: of the box, of
// the lists, of the questions and of the cards.

// waitingColor is the yellow of what waits for the person, and workingColor the
// dimmer one of what goes on.
var (
	waitingColor = canvas.Mix(canvas.Yellow, canvas.Background, 30, 100)
	workingColor = canvas.Mix(canvas.Yellow, canvas.Background, 55, 100)
)

// edge is the style of a frame: grey, or yellow if it waits for the person.
func edge(waits, noColor bool) canvas.Style {
	switch {
	case noColor:
		return canvas.Style{}
	case waits:
		return canvas.Style{Fg: waitingColor}
	}
	return canvas.Style{Fg: canvas.Border}
}

// frameTop is the line over what is framed, width cells wide, with title at its
// start and right at its end. A long title is cut before what is at the end.
func frameTop(title, right []canvas.Cell, width int, st canvas.Style) row {
	line := func(n int) []canvas.Cell { return canvas.Cells(strings.Repeat("─", max(n, 0)), st) }
	space := canvas.Cells(" ", canvas.Style{})
	if len(right) > 0 {
		// the corners, the spaces around both and a piece of line between them
		room := width - row(right).width() - 9
		if room < min(row(title).width(), 8) {
			right = nil
		} else if row(title).width() > room {
			title = canvas.Truncate(title, room)
		}
	}
	out := row(canvas.Cells("╭─", st))
	if len(title) > 0 {
		out = append(append(append(out, space...), canvas.Truncate(title, max(width-6, 0))...), space...)
	}
	var end row
	if len(right) > 0 {
		end = append(append(append(end, space...), right...), space...)
	}
	end = append(end, canvas.Cells("─╮", st)...)
	out = append(append(out, line(width-out.width()-end.width())...), end...)
	return canvas.Truncate(out, width)
}

// frameBottom is the line under what is framed.
func frameBottom(width int, st canvas.Style) row {
	return canvas.Truncate(canvas.Cells("╰"+strings.Repeat("─", max(width-2, 0))+"╯", st), width)
}

// sided puts r between the sides of the frame. What it has behind goes up to the
// other side.
func sided(r row, width int, st canvas.Style) row {
	inner := max(width-2, 0)
	side := canvas.Cells("│", st)
	out := append(row(nil), side...)
	out = append(out, canvas.Truncate(r, inner)...)
	for used := out.width() - 1; used < inner; used++ {
		out = append(out, canvas.Cell{Text: " ", Width: 1})
	}
	return canvas.Truncate(append(out, side...), width)
}

// indented is r after n cells of nothing.
func indented(r row, n int) row {
	return append(row(canvas.Cells(strings.Repeat(" ", max(n, 0)), canvas.Style{})), r...)
}
