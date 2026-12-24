package render

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/brand"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// fullFrom is the part of the context, in percent, from which it is said to be
// running out.
const fullFrom = 75

// section is a part of the panel. Its first row hangs from the leash.
type section []row

// panelSections are the sections of the panel, in rows of at most width cells.
// One without data is not there.
func panelSections(v View, width int, noColor bool) []section {
	var recent section
	if Start(v.Chat) {
		recent = recentSection(v, width, noColor)
	}
	return slices.DeleteFunc([]section{recent, modelSection(v, width, noColor), chatSection(v, width, noColor)},
		func(s section) bool { return len(s) == 0 })
}

// dogRows is the dog that goes on top of the panel, from the column of the
// leash to the end: lit while there is work or a question, off at rest. There is
// none where there is no room for it, nor without colors.
func dogRows(s sides, live, noColor bool) []row {
	if !s.dog || noColor {
		return nil
	}
	art := brand.Panel()
	if !live {
		art = brand.Off(art, 0x111112) // canvas.Panel
	}
	width := s.panel - 2
	out := make([]row, len(art))
	for y, cells := range art {
		from := (len(cells) - width) / 2 // as much is cut at each side
		out[y] = brandRow(cells, from, from+width)
	}
	return out
}

// brandRow are the cells from one column to another of a row of a drawing of the
// brand; outside the drawing there is the ground of the panel.
func brandRow(cells []brand.Cell, from, to int) row {
	var out row
	for i := from; i < to; i++ {
		c := canvas.Cell{Text: " ", Width: 1, Style: canvas.Style{Bg: canvas.Panel}}
		if i >= 0 && i < len(cells) {
			c.Text, c.Style.Bg = cells[i].Glyph, canvas.RGB(cells[i].Bg)
			if c.Text != " " {
				c.Style.Fg = canvas.RGB(cells[i].Fg)
			}
		}
		out = append(out, c)
	}
	return out
}

// recentSection are the saved conversations to go on with, each with its number
// and how long ago it was. With a list open there are none: the keys are its.
func recentSection(v View, width int, noColor bool) section {
	if len(v.Recent) == 0 || v.Menu != nil || width <= 0 {
		return nil
	}
	look := looks(noColor)
	title := canvas.Cells(v.Words.Say("shell.home.title"), look(canvas.Text, canvas.Panel, true))
	if rule := width - row(title).width() - 1; rule > 0 {
		title = append(title, canvas.Cells(" "+strings.Repeat("─", rule), look(canvas.Border, canvas.Panel, false))...)
	}
	out := section{canvas.Truncate(title, width)}
	for i, r := range v.Recent {
		marked := v.Marked == i+1
		ground, lead := canvas.Panel, "  "
		if marked {
			ground, lead = canvas.Card, " >"
		}
		number := canvas.Cells(strconv.Itoa(i+1)+lead, look(canvas.Yellow, ground, true))
		var age []canvas.Cell
		if said := agoWords(v.Words, v.Now, r.Updated); said != "" {
			age = canvas.Cells("  "+said, look(canvas.Faint, canvas.Panel, false))
		}
		room := max(width-row(number).width()-row(age).width(), 1)
		line := append(row(number), canvas.Truncate(canvas.Cells(oneLine(r.Title), look(canvas.Text, ground, marked)), room)...)
		line = append(line, canvas.Cells(strings.Repeat(" ", max(width-line.width()-row(age).width(), 0)), look(canvas.Text, canvas.Panel, false))...)
		out = append(out, canvas.Truncate(append(line, age...), width))
	}
	return out
}

var weekdays = [...]string{
	time.Sunday: "shell.day.sunday", time.Monday: "shell.day.monday", time.Tuesday: "shell.day.tuesday",
	time.Wednesday: "shell.day.wednesday", time.Thursday: "shell.day.thursday", time.Friday: "shell.day.friday",
	time.Saturday: "shell.day.saturday",
}

// agoWords says how long ago then was: in minutes or hours for a day, then
// yesterday, the day of the week and at last the date.
func agoWords(w *words.Words, now, then time.Time) string {
	if now.IsZero() || then.IsZero() {
		return ""
	}
	now, then = now.Local(), then.Local()
	since := now.Sub(then)
	switch {
	case since < time.Minute:
		return w.Say("shell.ago.now")
	case since < time.Hour:
		return w.Say("shell.ago.minutes", "n", int(since/time.Minute))
	case since < 24*time.Hour:
		return w.Say("shell.ago.hours", "n", int(since/time.Hour))
	}
	// by the calendar, where a day is not always 24 hours
	day := func(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC) }
	switch days := int(day(now).Sub(day(then)) / (24 * time.Hour)); {
	case days <= 1:
		return w.Say("shell.ago.yesterday")
	case days < 7:
		return w.Say(weekdays[then.Weekday()])
	}
	return then.Format(time.DateOnly)
}

// ends is a row with left at its start and right at its end, or in two rows if
// they do not fit in one.
func ends(left, right []canvas.Cell, width int) []row {
	gap := width - row(left).width() - row(right).width()
	switch {
	case len(right) == 0:
		return []row{canvas.Truncate(left, width)}
	case len(left) == 0:
		gap = max(gap, 0)
	case gap < 2:
		return []row{canvas.Truncate(left, width), canvas.Truncate(right, width)}
	}
	out := append(slices.Clip(left), canvas.Cells(strings.Repeat(" ", gap), canvas.Style{})...)
	return []row{canvas.Truncate(append(out, right...), width)}
}

// modelSection is who answers: the model and the effort on their plates, the
// provider and what was spent.
func modelSection(v View, width int, noColor bool) section {
	look := looks(noColor)
	c := v.Chat
	provider, model, found := strings.Cut(oneLine(c.Model), "/")
	if !found {
		provider, model = "", provider
	} else if name := oneLine(v.ModelName); name != "" {
		model = name
	}
	var plates []canvas.Cell
	if model != "" {
		plates = canvas.Cells(" "+model+" ", look(canvas.Yellow, canvas.RGB(0x33280a), true))
	}
	if effort := oneLine(c.Effort); effort != "" {
		plates = append(plates, canvas.Cells(" "+effort+" ", look(canvas.Text, canvas.RGB(0x2a2720), false))...)
	}
	var out section
	if len(plates) > 0 {
		hint := canvas.Cells("/"+"model", look(canvas.Faint, canvas.Panel, false))
		if row(plates).width()+2+row(hint).width() > width {
			hint = nil
		}
		out = section(ends(plates, hint, width))
	}
	said := slices.DeleteFunc([]string{provider, spentWords(v.Words, c.Usage)}, func(s string) bool { return s == "" })
	if len(said) > 0 {
		cells := canvas.Cells(strings.Join(said, "   "), look(canvas.Secondary, canvas.Panel, false))
		out = append(out, canvas.Truncate(cells, width))
	}
	return out
}

// chatSection is the conversation: its title with the line that fills up with
// the context, since when it goes on and how much is left.
func chatSection(v View, width int, noColor bool) section {
	look := looks(noColor)
	faint := look(canvas.Faint, canvas.Panel, false)
	title := oneLine(v.Title)
	var used, window *int
	if u := v.Chat.Context; u != nil {
		used, window = u.Used, u.Window
	}
	if window != nil && *window <= 0 {
		window = nil
	}
	if title == "" && used == nil && window == nil {
		return nil
	}

	head := canvas.Cells(title, look(canvas.RGB(0xffffff), canvas.Panel, true))
	left, st := "", faint
	switch {
	case used != nil && window != nil:
		percent := int(int64(*used) * 100 / int64(*window))
		fill := canvas.Gold
		if percent >= fullFrom {
			fill, st = canvas.Warning, look(canvas.Warning, canvas.Panel, false)
		}
		said := " " + strconv.Itoa(percent) + "%"
		// the title leaves the gauge a few cells
		if len(head) > 0 {
			head = append(canvas.Truncate(head, max(width-Width(said)-max(width/8, 4)-1, 1)), canvas.Cell{Text: " ", Width: 1})
		}
		of := max(width-row(head).width()-Width(said), 0)
		full := min((of*percent+50)/100, of)
		if *used > 0 {
			full = max(full, min(1, of))
		}
		head = append(head, canvas.Cells(strings.Repeat("━", full), look(fill, canvas.Panel, false))...)
		head = append(head, canvas.Cells(strings.Repeat("─", of-full), look(canvas.Border, canvas.Panel, false))...)
		head = append(head, canvas.Cells(said, look(fill, canvas.Panel, false))...)
		left = v.Words.Say("shell.panel.left", "left", tokens(max(*window-*used, 0)))
	case window != nil:
		left = v.Words.Say("shell.footer.context_max", "max", tokens(*window))
	case used != nil:
		left = v.Words.Say("shell.footer.context_used", "used", tokens(*used))
	}
	var out section
	if len(head) > 0 {
		out = section{canvas.Truncate(head, width)}
	}
	since := canvas.Cells(sinceWords(v, v.Chat.Items), faint)
	rest := canvas.Cells(left, st)
	if len(since) > 0 || len(rest) > 0 {
		out = append(out, ends(since, rest, width)...)
	}
	return out
}

// sinceWords says since when the conversation goes on, if it is known.
func sinceWords(v View, items []chat.Item) string {
	if len(items) == 0 || items[0].Began.IsZero() {
		return ""
	}
	began := items[0].Began.Local()
	if day := began.Format(time.DateOnly); !v.Now.IsZero() && day != v.Now.Local().Format(time.DateOnly) {
		return v.Words.Say("shell.panel.since_day", "day", day)
	}
	return v.Words.Say("shell.panel.since", "time", began.Format("15:04"))
}
