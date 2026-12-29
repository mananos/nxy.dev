package render

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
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
	return slices.DeleteFunc([]section{modelSection(v, width, noColor), chatSection(v, width, noColor),
		planSection(v, width, noColor), tasksSection(v, width, noColor)},
		func(s section) bool { return len(s) == 0 })
}

// dogRows is the biggest dog that fits whole, up to that of panelDogFrom, over
// the sections of a panel of panel cells, in at most free rows, centered from
// the column next to the conversation to the end: lit while there is work or a
// question, off at rest. Without colors it has that of the terminal. It is nil
// if none fits.
func dogRows(panel, free int, live, noColor bool) []row {
	dogs := Dogs(noColor)
	if !live && !noColor {
		dogs = offDogs()
	}
	width := panel - 2
	for _, art := range dogs[panelDogFrom:] {
		dog := row(art[0]).width()
		if len(art) > free || dog > width {
			continue
		}
		out := make([]row, len(art))
		for y, cells := range art {
			out[y] = indented(cells, (width-dog)/2)
		}
		return out
	}
	return nil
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
		return w.Weekday(then.Weekday())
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

// modelName are the provider of who answers and what its model is called, as far
// as they are known.
func modelName(v View) (provider, model string) {
	provider, model, found := strings.Cut(oneLine(v.Chat.Model), "/")
	if !found {
		return "", provider
	}
	if name := oneLine(v.ModelName); name != "" {
		model = name
	}
	return provider, model
}

// modelSection is who answers: the model and the effort, the provider and what
// was spent.
func modelSection(v View, width int, noColor bool) section {
	look := looks(noColor)
	c := v.Chat
	provider, model := modelName(v)
	var who []canvas.Cell
	if model != "" {
		who = canvas.Cells(model, look(canvas.Text, 0, true))
	}
	effort := canvas.Cells(oneLine(c.Effort), look(canvas.Secondary, 0, false))
	var out section
	if len(who) > 0 || len(effort) > 0 {
		out = section(ends(who, effort, width))
	}
	said := slices.DeleteFunc([]string{provider, spentWords(v.Words, c.Usage)}, func(s string) bool { return s == "" })
	under := canvas.Cells(strings.Join(said, "   "), look(canvas.Secondary, 0, false))
	var hint []canvas.Cell
	if len(out) > 0 {
		hint = canvas.Cells("/"+"model", look(canvas.Faint, 0, false))
		if row(under).width()+2+row(hint).width() > width {
			hint = nil
		}
	}
	if len(under) > 0 || len(hint) > 0 {
		out = append(out, ends(under, hint, width)...)
	}
	return out
}

// chatSection is the conversation: its title with how full the context is, the
// line that fills up with it, since when it goes on and how much is left.
func chatSection(v View, width int, noColor bool) section {
	look := looks(noColor)
	faint := look(canvas.Faint, 0, false)
	title := oneLine(v.Title)
	var used, window *int
	if u := v.Chat.Context; u != nil {
		used, window = u.Used, u.Window
	}
	if window != nil && *window <= 0 {
		window = nil
	}
	cache := cacheWords(v.Words, v.Chat.Cache)
	if title == "" && used == nil && window == nil && v.Chat.Reviewing == nil && cache == "" {
		return nil
	}

	head := canvas.Cells(title, look(canvas.RGB(0xffffff), 0, true))
	var gauge, share []canvas.Cell
	left, st := "", faint
	switch {
	case used != nil && window != nil:
		percent := int(int64(*used) * 100 / int64(*window))
		fill := canvas.Gold
		if percent >= fullFrom {
			fill, st = canvas.Warning, look(canvas.Warning, 0, false)
		}
		share = canvas.Cells(strconv.Itoa(percent)+"%", look(fill, 0, false))
		// the title leaves it its place
		head = canvas.Truncate(head, max(width-row(share).width()-2, 1))
		full := min((width*percent+50)/100, width)
		if *used > 0 {
			full = max(full, min(1, width))
		}
		gauge = canvas.Cells(strings.Repeat("━", full), look(fill, 0, false))
		gauge = append(gauge, canvas.Cells(strings.Repeat("─", width-full), look(canvas.Border, 0, false))...)
		left = leftWords(v.Words, v.Chat.Context)
	case window != nil:
		left = v.Words.Say("shell.footer.context_max", "max", tokens(v.Words, *window))
	case used != nil:
		left = v.Words.Say("shell.footer.context_used", "used", tokens(v.Words, *used))
	}
	var out section
	if len(head) > 0 || len(share) > 0 {
		out = section(ends(head, share, width))
	}
	if len(gauge) > 0 {
		out = append(out, gauge)
	}
	since := canvas.Cells(sinceWords(v, v.Chat.Items), faint)
	rest := canvas.Cells(left, st)
	if len(since) > 0 || len(rest) > 0 {
		out = append(out, ends(since, rest, width)...)
	}
	var estimated string
	if u := v.Chat.Usage; u.Estimated && spentWords(v.Words, u) != "" {
		estimated = v.Words.Say("shell.panel.estimated")
	}
	for _, said := range []string{cache, estimated, reviewingWords(v.Words, v.Chat.Reviewing, v.Chat.Usage.Plan)} {
		if said != "" {
			out = append(out, canvas.Truncate(canvas.Cells(said, faint), width))
		}
	}
	return out
}

// cacheWords says what part of what was sent came from the cache; "" if it was
// not reported.
func cacheWords(w *words.Words, c chat.CacheUse) string {
	if c.Sent == nil || c.Cached == nil || *c.Sent <= 0 {
		return ""
	}
	percent := int(int64(*c.Cached) * 100 / int64(*c.Sent))
	if c.Partial {
		return w.Say("shell.panel.cached_at_least", "percent", percent)
	}
	return w.Say("shell.panel.cached", "percent", percent)
}

// reviewingWords says what reviewing cost, of all that was spent: in tokens if
// no cost was reported or there is a plan. It is "" if nothing was reviewed.
func reviewingWords(w *words.Words, s *chat.Spend, plan bool) string {
	switch {
	case s == nil:
		return ""
	case s.Cost != nil && !plan && s.Partial:
		return w.Say("shell.panel.reviewing_at_least", "cost", costWords(w, *s))
	case s.Cost != nil && !plan:
		return w.Say("shell.panel.reviewing", "cost", costWords(w, *s))
	}
	if n, known := spentTokens(*s); known {
		return w.Say("shell.panel.reviewing_tokens", "tokens", tokens(w, n))
	}
	return w.Say("shell.panel.reviewing_unknown")
}

// spentTokens are all the tokens that were reported, and whether any was.
func spentTokens(s chat.Spend) (n int, known bool) {
	for _, part := range []*int{s.Input, s.Output, s.CacheRead, s.CacheWrite} {
		if part != nil {
			n, known = n+*part, true
		}
	}
	return n, known
}

// leftWords says how much is left until the engine sums up the conversation or,
// if that is not known, how much context is left. It is "" without what is used
// or anything to take it from.
func leftWords(w *words.Words, u *chat.ContextUse) string {
	switch {
	case u == nil || u.Used == nil:
		return ""
	case u.Limit != nil:
		return w.Say("shell.panel.until_summary", "left", tokens(w, max(*u.Limit-*u.Used, 0)))
	case u.Window == nil || *u.Window <= 0:
		return ""
	}
	return w.Say("shell.panel.left", "left", tokens(w, max(*u.Window-*u.Used, 0)))
}

// sinceWords says since when the conversation goes on, if it is known: the time
// of the first item that has one.
func sinceWords(v View, items []chat.Item) string {
	first := slices.IndexFunc(items, func(it chat.Item) bool { return !it.Began.IsZero() })
	if first < 0 {
		return ""
	}
	began := items[first].Began.Local()
	if day := began.Format(time.DateOnly); !v.Now.IsZero() && day != v.Now.Local().Format(time.DateOnly) {
		return v.Words.Say("shell.panel.since_day", "day", day)
	}
	return v.Words.Say("shell.panel.since", "time", began.Format("15:04"))
}
