package render

import (
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
)

// The leash goes down the side of the conversation, holds each section of the
// panel and turns into the plate of the box.

// leashLook are the glyphs of the leash and their style: thick and lit while
// there is work or a question, thin and grey at rest.
type leashLook struct {
	down, section, turn, rule string
	style                     canvas.Style
}

func lookOfLeash(live, noColor bool) leashLook {
	look := looks(noColor)
	if live {
		return leashLook{"┃", "┣", "┛", "━", look(canvas.Yellow, 0, true)}
	}
	l := leashLook{"│", "├", "┘", "─", look(canvas.Border, 0, false)}
	l.style.Dim = noColor
	return l
}

// leashed puts the panel beside the rows of a screen of height rows. The dog is
// on top of it if the sections fit under it, and the leash starts below. It
// turns into the plate of the box, on row plate; with no plate, -1, it ends over
// the box, which starts on row at. The sections are cut where the leash ends.
func leashed(rows []row, sections []section, s sides, plate, at, height int, live, noColor bool) []row {
	l := lookOfLeash(live, noColor)
	ground := looks(noColor)(canvas.Text, canvas.Panel, false)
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

	dog := dogRows(s, live, noColor)
	if len(dog)+len(content) > last+1 {
		dog = nil
	}
	if dog == nil && len(content) > 0 { // a row of air over it
		content = append([]row{{}}, content...)
		under := map[int]bool{}
		for i := range heads {
			under[i+1] = true
		}
		heads = under
	}

	blank := func(n int, st canvas.Style) []canvas.Cell { return canvas.Cells(strings.Repeat(" ", max(n, 0)), st) }
	out := make([]row, max(height, len(rows)))
	for y := range out {
		var r row
		if y < len(rows) {
			r = canvas.Truncate(rows[y], s.main)
		}
		if y < len(dog) {
			r = append(append(row(nil), r...), blank(s.main+2-r.width(), canvas.Style{})...)
			out[y] = append(r, dog[y]...)
			continue
		}
		lead := " " // between the leash and what hangs from it
		var held row
		mark, st := " ", ground
		if y <= last {
			mark, st = l.down, l.style
			st.Bg = ground.Bg
			if i := y - len(dog); i < len(content) && y != plate {
				held = content[i]
				if heads[i] {
					mark, lead = l.section, "─"
				}
			}
		}
		if y == plate {
			mark = l.turn
			// the rule of the plate is the end of the leash
			r = append(row(nil), r...)
			for i := len(r) - 1; i >= 0 && r[i].Text == "─"; i-- {
				r[i] = canvas.Cell{Text: l.rule, Width: 1, Style: l.style}
			}
			r = append(r, canvas.Cells(strings.Repeat(l.rule, max(s.main+2-r.width(), 0)), l.style)...)
		} else {
			r = append(append(row(nil), r...), blank(s.main-r.width(), canvas.Style{})...)
			r = append(r, blank(2, canvas.Style{})...)
		}
		r = append(r, canvas.Cells(mark, st)...)
		leadStyle := ground
		if lead == "─" {
			leadStyle = st
		}
		r = append(r, canvas.Cells(lead, leadStyle)...)
		r = append(r, blank(1, ground)...)
		// what hangs keeps the ground of the panel where it has none of its own
		for _, c := range held {
			if c.Style.Bg == 0 && !noColor {
				c.Style.Bg = canvas.Panel
			}
			r = append(r, c)
		}
		out[y] = append(r, blank(s.main+s.panel-r.width(), ground)...)
	}
	return out
}
