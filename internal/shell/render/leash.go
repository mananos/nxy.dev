package render

import (
	"slices"
	"strings"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
)

// The leash is a thin line that goes down the side of the conversation, holds
// each section of the panel and joins the frame of the box.

// leashStyle is grey at rest, a dim yellow while there is work and a livelier one
// while a question waits.
func leashStyle(working, waits, noColor bool) canvas.Style {
	switch {
	case noColor:
		return canvas.Style{Bold: working || waits, Dim: !working && !waits}
	case waits:
		return canvas.Style{Fg: waitingColor}
	case working:
		return canvas.Style{Fg: workingColor}
	}
	return canvas.Style{Fg: canvas.Border}
}

// leashed puts the panel beside the rows of a screen of height rows. On top of
// it goes the dog that fits over the sections, none if dogless, and the leash
// starts below, with a row of air before them. It
// joins the frame of the box, on row plate; with no plate, -1, it ends over the
// box, which starts on row at. The sections are cut where the leash ends.
func leashed(rows []row, sections []section, s sides, plate, at, height int, working, waits, dogless, noColor bool) []row {
	st := leashStyle(working, waits, noColor)
	last := plate
	if plate < 0 {
		last = at - 1
	}
	// the rows of the panel: those of the sections, with one between them
	var content []row
	heads := map[int]bool{}
	for _, sec := range sections {
		heads[len(content)] = true
		content = append(append(content, sec...), row{})
	}

	if len(content) > 0 { // a row of air over it, also under the dog
		content = append([]row{{}}, content...)
		under := map[int]bool{}
		for i := range heads {
			under[i+1] = true
		}
		heads = under
	}
	free := last + 1 - len(content)
	if dogless {
		free = 0
	}
	dog := dogRows(s.panel, free, working || waits, noColor)

	blank := func(n int) []canvas.Cell { return canvas.Cells(strings.Repeat(" ", max(n, 0)), canvas.Style{}) }
	out := make([]row, max(height, len(rows)))
	for y := range out {
		var r row
		if y < len(rows) {
			r = append(r, canvas.Truncate(rows[y], s.main)...)
		}
		if y < len(dog) {
			r = append(r, blank(s.main+2-r.width())...)
			out[y] = append(r, dog[y]...)
			continue
		}
		mark, lead := " ", " " // lead is between the leash and what hangs from it
		var held row
		if y <= last {
			mark = "│"
			if i := y - len(dog); i < len(content) && y != plate {
				held = content[i]
				if heads[i] {
					mark, lead = "├", "─"
				}
			}
		}
		if y == plate {
			mark = "╯"
			// the frame of the box goes on to the leash
			if n := len(r); n > 0 && r[n-1].Text == "╮" {
				r[n-1] = canvas.Cell{Text: "┬", Width: 1, Style: st}
			}
			r = append(r, canvas.Cells(strings.Repeat("─", max(s.main+panelGap-r.width(), 0)), st)...)
		} else {
			r = append(r, blank(s.main+panelGap-r.width())...)
		}
		r = append(r, canvas.Cells(mark, st)...)
		r = append(r, canvas.Cells(lead, st)...)
		r = append(r, blank(1)...)
		out[y] = append(r, held...)
	}
	return out
}

// While there is work a light runs down the leash and along the line of the box
// to its start. It goes by the clock: a cell every lightStep, lighting the cells
// up to lightReach from where it is, and some time out of sight between two
// runs.
const (
	lightStep  = 20 * time.Millisecond
	lightReach = 9
	lightAway  = 15
)

// litCell is a cell of a screen.
type litCell struct{ y, x int }

// lightPath are the cells the light runs over: those of the leash, on column
// leash, over row line, and those of the line of the box on that row, from its
// end to column left. With no leash, -1, or no line, -1, it is only the other.
func lightPath(rows [][]canvas.Cell, leash, line, left int) (out []litCell) {
	// cells calls f with each cell of row y and its column
	cells := func(y int, f func(x int, c canvas.Cell)) {
		x := 0
		for _, c := range rows[y] {
			f(x, c)
			x += c.Width
		}
	}
	end := len(rows)
	if line >= 0 && line < len(rows) {
		end = line
	}
	for y := 0; leash >= 0 && y < end; y++ {
		cells(y, func(x int, c canvas.Cell) {
			if x == leash && (c.Text == "│" || c.Text == "├") {
				out = append(out, litCell{y, x})
			}
		})
	}
	if end == len(rows) {
		return out
	}
	var along []litCell
	cells(end, func(x int, c canvas.Cell) {
		if x > left && (c.Text == "─" || leash >= 0 && (c.Text == "┬" || c.Text == "╯")) {
			along = append(along, litCell{end, x})
		}
	})
	for _, p := range slices.Backward(along) {
		out = append(out, p)
	}
	return out
}

// light colors the cells of path by where the light is at now.
func light(rows [][]canvas.Cell, path []litCell, now time.Time) {
	at := int(now.UnixMilli()/lightStep.Milliseconds()%int64(len(path)+2*lightAway)) - lightAway
	for i, p := range path {
		away := max(i-at, at-i)
		if away >= lightReach {
			continue
		}
		x := 0
		for k, c := range rows[p.y] {
			if x == p.x {
				rows[p.y][k].Style.Fg = canvas.Mix(canvas.Yellow, c.Style.Fg, away, lightReach)
				break
			}
			x += c.Width
		}
	}
}
