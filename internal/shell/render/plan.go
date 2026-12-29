package render

import (
	"strconv"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
)

// planWindows are the keys of the names of the windows shown.
var planWindows = map[string]string{
	chat.WindowFiveHours: "shell.plan.five_hour",
	chat.WindowWeek:      "shell.plan.seven_day",
}

// planSection are the limits of the plan of the chosen provider: a row for each
// window, with its used part and when it renews, in the color of a warning when
// it is close. A window without all its data, or already renewed, is not there.
func planSection(v View, width int, noColor bool) section {
	look := looks(noColor)
	limits := v.Chat.Limits
	if provider, _ := modelName(v); limits == nil || limits.Provider != provider {
		return nil
	}
	named := 0
	for _, key := range planWindows {
		named = max(named, row(canvas.Cells(v.Words.Say(key), canvas.Style{})).width())
	}
	var rows section
	for _, w := range limits.Windows {
		key, known := planWindows[w.Window]
		if !known || w.Percent == nil || w.Resets == nil || !v.Now.IsZero() && !v.Now.Before(*w.Resets) {
			continue
		}
		name, share, when := look(canvas.Secondary, 0, false), look(canvas.Text, 0, false), look(canvas.Faint, 0, false)
		if *w.Percent >= chat.NearLimit {
			name = look(canvas.Warning, 0, false)
			share, when = name, name
		}
		said := v.Words.Say(key)
		left := canvas.Cells(said, name)
		left = append(left, canvas.Cells(strings.Repeat(" ", named+3-row(left).width()), canvas.Style{})...)
		left = append(left, canvas.Cells(strconv.Itoa(*w.Percent)+"%", share)...)
		rows = append(rows, ends(left, canvas.Cells(v.Words.Clock(v.Now, *w.Resets), when), width)...)
	}
	if len(rows) == 0 {
		return nil
	}
	head := ends(canvas.Cells(v.Words.Say("shell.plan.title"), look(canvas.Text, 0, false)),
		canvas.Cells(v.Words.Say("shell.plan.renews"), look(canvas.Faint, 0, false)), width)
	return append(section(head), rows...)
}
