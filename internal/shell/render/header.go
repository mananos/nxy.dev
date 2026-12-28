package render

import (
	"slices"
	"strconv"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// ModeName is what a mode is called.
func ModeName(w *words.Words, m chat.Mode) string {
	switch m {
	case chat.ModeDynamic:
		return w.Say("shell.mode.dynamic")
	case chat.ModeYolo:
		return w.Say("shell.mode.yolo")
	case chat.ModeAuto:
		return w.Say("shell.mode.auto")
	}
	return w.Say("shell.mode.manual")
}

// modeSaid is what the screen says of the mode of v, empty in Manual.
func modeSaid(v View) string {
	if v.Mode != chat.ModeDynamic && v.Mode != chat.ModeYolo && v.Mode != chat.ModeAuto {
		return ""
	}
	return v.Words.Say("shell.footer.mode", "mode", ModeName(v.Words, v.Mode))
}

// headed reports whether the screen has the header: where the person is. At the
// start the line of the box says it.
func headed(v View) bool { return !v.home && v.Project != "" && v.Height >= compactBelow }

// answering is who answers and how full the conversation is, part by part, as the
// end of the header says it: left is what is left until it sums up. A part that
// is not known is empty.
type answering struct {
	model, effort, context, spent, left row
	// total is the spend without what of it was of reviewing: it takes the
	// place of spent when that one does not fit.
	total row
}

// headerModel are those parts, for where there is no panel to say them: none if
// the model is not known or does not fit beside the project.
func headerModel(v View, noColor bool) (parts answering) {
	if v.paneled || !headed(v) {
		return parts
	}
	look := looks(noColor)
	_, model := modelName(v)
	// it leaves the project its place
	if model == "" || Width(model) > v.Width-Width(oneLine(v.Project))-2 {
		return parts
	}
	// after are the cells of said, apart from what goes before them
	after := func(gap, said string, style canvas.Style) row {
		if said == "" {
			return nil
		}
		return canvas.Cells(gap+said, style)
	}
	full := contextWords(v.Words, v.Chat.Context)
	if u := v.Chat.Context; u != nil && u.Used != nil && u.Window != nil && *u.Window > 0 {
		full = strconv.Itoa(int(int64(*u.Used)*100/int64(*u.Window))) + "%"
	}
	second := look(canvas.Secondary, 0, false)
	parts.model = canvas.Cells(model, look(canvas.Text, 0, true))
	parts.effort = after("  ", oneLine(v.Chat.Effort), second)
	parts.context = after("   ", full, look(canvas.Text, 0, false))
	parts.spent = after("   ", spentSaid(v.Words, v.Chat), second)
	if v.Chat.Reviewing != nil {
		parts.total = after("   ", spentWords(v.Words, v.Chat.Usage), second)
	}
	parts.left = after("   ", leftWords(v.Words, v.Chat.Context), second)
	return parts
}

// headerRows are the header, which stays over the conversation: the mark, the
// project, the branch, who answers and, if the version is one of trial or the
// mode is not Manual, what says so. Without room for both warnings, the version
// goes on the row under.
func headerRows(v View, noColor bool) []row {
	rows, _ := header(v, noColor)
	return rows
}

// header is headerRows and whether who answers found its place in them: if not,
// the line under the box keeps the spend. What does not fit is taken out, what
// matters least first; the warnings stay and the project is cut at the end.
func header(v View, noColor bool) (rows []row, answers bool) {
	look := looks(noColor)
	var warnings, under row
	if mode := modeSaid(v); mode != "" {
		color := canvas.Text
		if v.Mode == chat.ModeYolo {
			color = canvas.Warning
		}
		warnings = canvas.Truncate(canvas.Cells(mode, look(color, 0, true)), v.Width)
	}
	if v.Trial != "" {
		trial := row(canvas.Cells(v.Words.Say("shell.trial", "version", oneLine(v.Trial)), look(canvas.Gold, 0, true)))
		both := trial
		if len(warnings) > 0 {
			both = slices.Concat(trial, canvas.Cells("   ", canvas.Style{}), warnings)
		}
		if both.width() <= v.Width {
			warnings = both
		} else {
			under = canvas.Truncate(trial, v.Width)
		}
	}

	mark := append(markRow(v.Words, noColor), canvas.Cells(strings.Repeat(" ", markGap), canvas.Style{})...)
	project := row(canvas.Cells(oneLine(v.Project), look(canvas.Text, 0, true)))
	var branch row
	if name := oneLine(v.Branch); name != "" {
		branch = canvas.Cells("  ·  ", look(canvas.Faint, 0, false))
		branch = append(branch, canvas.Cells(name, look(canvas.Gold, 0, false))...)
	}
	parts := headerModel(v, noColor)

	// ends are what goes at the start and at the end of the row
	ends := func() (left, right row) {
		left = slices.Concat(mark, project, branch)
		right = slices.Concat(parts.model, parts.effort, parts.context, parts.spent, parts.left)
		if len(right) > 0 && len(warnings) > 0 {
			right = append(right, canvas.Cells("   ", canvas.Style{})...)
		}
		return left, append(right, warnings...)
	}
	// apart are the cells the two ends take at the least
	apart := func(left, right row) int {
		if len(right) == 0 {
			return left.width()
		}
		return left.width() + 2 + right.width()
	}
	// in the order they are taken out
	drop := []*row{&parts.left, &parts.spent, &parts.effort, &parts.context, &mark, &branch, &parts.model}
	left, right := ends()
	for ; len(drop) > 0 && apart(left, right) > v.Width; left, right = ends() {
		if drop[0] == &parts.spent && parts.total != nil {
			parts.spent, parts.total = parts.total, nil
			continue
		}
		*drop[0], drop = nil, drop[1:]
	}
	if apart(left, right) > v.Width { // only the project and the warnings are left
		room := v.Width - right.width()
		if len(right) > 0 {
			room -= 2
		}
		if left = nil; room > 1 {
			left = canvas.Truncate(project, room)
		}
	}
	out := left
	if len(right) > 0 {
		out = append(out, canvas.Cells(strings.Repeat(" ", max(v.Width-right.width()-left.width(), 0)), canvas.Style{})...)
		out = append(out, right...)
	}
	return []row{out, under}, len(parts.model) > 0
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
