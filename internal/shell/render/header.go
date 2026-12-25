package render

import (
	"strconv"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
)

// headed reports whether the screen has the header: where the person is. At the
// start the line of the box says it.
func headed(v View) bool { return !v.home && v.Project != "" && v.Height >= compactBelow }

// headerModel is who answers and how full the conversation is, for the end of the
// header where there is no panel to say it: nil if there is nothing to say or no
// room for it.
func headerModel(v View, noColor bool) row {
	if v.paneled || !headed(v) {
		return nil
	}
	look := looks(noColor)
	_, model := modelName(v)
	if model == "" {
		return nil
	}
	out := row(canvas.Cells(model, look(canvas.Text, 0, true)))
	if effort := oneLine(v.Chat.Effort); effort != "" {
		out = append(out, canvas.Cells("  "+effort, look(canvas.Secondary, 0, false))...)
	}
	full := contextWords(v.Words, v.Chat.Context)
	if u := v.Chat.Context; u != nil && u.Used != nil && u.Window != nil && *u.Window > 0 {
		full = strconv.Itoa(int(int64(*u.Used)*100/int64(*u.Window))) + "%"
	}
	if full != "" {
		out = append(out, canvas.Cells("   "+full, look(canvas.Text, 0, false))...)
	}
	// it leaves the project its place
	if out.width()+Width(oneLine(v.Project))+2 > v.Width {
		return nil
	}
	return out
}

// headerRows are the header, which stays over the conversation: the project, the
// branch and, if the version is one of trial or tools run without asking, what
// says so, which is the last thing to be cut. Without room for both, the version
// goes on the row under.
func headerRows(v View, noColor bool) []row {
	look := looks(noColor)
	var warning []canvas.Cell
	if v.NoAsk {
		warning = canvas.Truncate(canvas.Cells(v.Words.Say("shell.footer.no_ask"), look(canvas.Warning, 0, true)), v.Width)
	}
	right, under := row(warning), row{}
	// add puts cells before what is at the end, apart from it
	add := func(cells row) bool {
		if len(right) > 0 {
			cells = append(append(row(nil), cells...), canvas.Cells("   ", canvas.Style{})...)
		}
		if cells.width()+right.width() > v.Width {
			return false
		}
		right = append(append(row(nil), cells...), right...)
		return true
	}
	if v.Trial != "" {
		trial := row(canvas.Cells(v.Words.Say("shell.trial", "version", oneLine(v.Trial)), look(canvas.Gold, 0, true)))
		if !add(trial) {
			under = canvas.Truncate(trial, v.Width)
		}
	}
	if model := headerModel(v, noColor); model != nil && !add(model) && len(under) == 0 {
		under = append(row(canvas.Cells(strings.Repeat(" ", v.Width-model.width()), canvas.Style{})), model...)
	}
	cells := canvas.Cells(oneLine(v.Project), look(canvas.Text, 0, true))
	if branch := oneLine(v.Branch); branch != "" {
		cells = append(cells, canvas.Cells("  ·  ", look(canvas.Faint, 0, false))...)
		cells = append(cells, canvas.Cells(branch, look(canvas.Gold, 0, false))...)
	}
	room := v.Width - right.width()
	if len(right) > 0 {
		room -= 2
	}
	out := row(nil)
	if room > 1 {
		out = canvas.Truncate(cells, room)
	}
	if len(right) > 0 {
		out = append(out, canvas.Cells(strings.Repeat(" ", max(v.Width-right.width()-out.width(), 0)), canvas.Style{})...)
	}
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
