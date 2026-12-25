package render

import (
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
)

// headed reports whether the screen has the header: where the person is.
func headed(v View) bool { return v.Project != "" && v.Height >= compactBelow }

// headerRows are the header, which stays over the conversation: the project,
// the branch on its plate and, if the version is one of trial or tools run
// without asking, what says so, which is the last thing to be cut. Without room
// for both, the version goes on the row under.
func headerRows(v View, noColor bool) []row {
	look := looks(noColor)
	on := func(fg canvas.Color, bold bool) canvas.Style { return look(fg, canvas.Panel, bold) }
	var warning []canvas.Cell
	if v.NoAsk {
		warning = canvas.Truncate(canvas.Cells(v.Words.Say("shell.footer.no_ask")+"  ", on(canvas.Warning, true)), v.Width)
	}
	plate := look(canvas.Yellow, canvas.RGB(0x33280a), true)
	right, under := row(warning), row{}
	if v.Trial != "" {
		trial := canvas.Cells(" "+v.Words.Say("shell.trial", "version", oneLine(v.Trial))+" ", plate)
		if row(trial).width()+right.width() <= v.Width {
			right = append(row(trial), right...)
		} else {
			under = canvas.Truncate(trial, v.Width)
		}
	}
	cells := canvas.Cells("  "+oneLine(v.Project), on(canvas.Text, true))
	if branch := oneLine(v.Branch); branch != "" {
		cells = append(cells, canvas.Cells("   "+v.Words.Say("shell.header.branch")+"  ", on(canvas.Faint, false))...)
		cells = append(cells, canvas.Cells(" "+branch+" ", plate)...)
	}
	room := v.Width - right.width()
	out := row(nil)
	if room > 1 {
		out = canvas.Truncate(cells, room)
	}
	out = append(out, canvas.Cells(strings.Repeat(" ", max(room-out.width(), 0)), on(canvas.Text, false))...)
	return []row{append(out, right...), under}
}

// looks gives the styles of the header and the panel, which without color keep
// only what is bold.
func looks(noColor bool) func(fg, bg canvas.Color, bold bool) canvas.Style {
	return func(fg, bg canvas.Color, bold bool) canvas.Style {
		if noColor {
			return canvas.Style{Bold: bold}
		}
		return canvas.Style{Fg: fg, Bg: bg, Bold: bold}
	}
}
