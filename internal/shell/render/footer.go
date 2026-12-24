package render

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// View is what there is to draw.
type View struct {
	Words  *words.Words // of the language the person reads
	Chat   chat.Chat
	Text   string // of the box
	Cursor int    // byte of Text the cursor is before
	Width  int    // cells of the terminal
	Height int    // rows of the terminal
	NoAsk  bool   // tools run without asking
	Hint   string // a line of whoever runs the shell, above the box
	Ask    *AskView
	Menu   *Menu // nil if there is none

	// inHistory: the permission that is asked did not fit, and the painter left
	// it whole in the history
	inHistory bool
}

// bottom is what goes below the conversation, never more than a row short of the
// screen, and where the cursor is in it.
func bottom(v View, noColor bool) (out []row, cursorRow, cursorCol int) {
	room := max(v.Height-1, 1)

	var foot []row
	if l := footerLine(v); len(l.spans) > 0 { // with nothing to say it takes no row
		foot = wrap(l, v.Width, noColor)
		if len(foot) > max(v.Height/4, 1) {
			l.cut = true
			foot = wrap(l, v.Width, noColor)
		}
	}
	if len(foot) >= room {
		foot = foot[:room-1]
	}

	above := []row{{}}
	for _, l := range append(statusLines(v), askLines(v)...) {
		above = append(above, wrap(l, v.Width, noColor)...)
	}

	if v.Menu != nil {
		menu, col := menuRows(v.Words, *v.Menu, v.Width, max(room-len(foot)-len(above), min(room-len(foot), 4)), noColor)
		if over := len(above) + len(menu) + len(foot) - room; over > 0 {
			above = above[min(over, len(above)):]
		}
		return append(append(above, menu...), foot...), len(above), col
	}

	typed, cursor := v.Text, v.Cursor
	if writing(v) {
		typed, cursor = v.Ask.Text, v.Ask.Cursor
	}
	box, at, col := boxRows(typed, cursor, v.Width, noColor)
	// a box taller than its room shows the rows around the cursor
	if most := max(room-len(foot)-len(above), min(room-len(foot), 3)); len(box) > most {
		from := min(max(at-most+1, 0), len(box)-most)
		box, at = box[from:from+most], at-from
	}
	if over := len(above) + len(box) + len(foot) - room; over > 0 {
		above = above[min(over, len(above)):]
	}
	out = append(append(above, box...), foot...)
	return out, len(above) + at, col
}

// statusLines is what is going on: retrying, compacting, the queue and the hint.
func statusLines(v View) []line {
	c := v.Chat
	var out []line
	if c.Retry != nil {
		out = append(out, retryLine(v.Words, *c.Retry))
	}
	if c.Compacting {
		out = append(out, text(v.Words.Say("shell.status.compacting"), dim))
	}
	// while a question is open it is the person who is awaited
	waits := slices.ContainsFunc(c.Items, func(it chat.Item) bool { return it.Kind == chat.KindQuestion && it.Open })
	if len(out) == 0 && c.Turn.Running && !waits {
		out = append(out, text(v.Words.Say("shell.status.working"), dim))
	}
	for _, queued := range [][]string{c.Queue.Steering, c.Queue.FollowUp} {
		for _, m := range queued {
			out = append(out, line{spans: []span{{v.Words.Say("shell.status.queued", "message", oneLine(m)), dim}}, cut: true})
		}
	}
	for _, l := range strings.Split(v.Hint, "\n") {
		if said := oneLine(strings.TrimPrefix(l, chat.Command)); said != "" {
			out = append(out, text(said, attention))
		}
	}
	return out
}

func retryLine(w *words.Words, a chat.Attempt) line {
	name := TroubleWords(w, a.Trouble)
	first, n := utf8.DecodeRuneInString(name)
	trouble := strings.ToLower(string(first)) + name[n:]
	seconds := (a.DelayMS + 999) / 1000
	var s string
	switch {
	case a.Max > 0 && a.DelayMS > 0:
		s = w.Say("shell.retry.of_in", "number", a.Number, "max", a.Max, "seconds", seconds, "trouble", trouble)
	case a.Max > 0:
		s = w.Say("shell.retry.of", "number", a.Number, "max", a.Max, "trouble", trouble)
	case a.DelayMS > 0:
		s = w.Say("shell.retry.in", "number", a.Number, "seconds", seconds, "trouble", trouble)
	default:
		s = w.Say("shell.retry.plain", "number", a.Number, "trouble", trouble)
	}
	if why := oneLine(a.Error); why != "" {
		s += " (" + why + ")"
	}
	return text(s, attention)
}

// boxRows draws the message being written, and finds the cursor in it. It cuts
// by character, so that the cursor is exact.
func boxRows(s string, cursor, width int, noColor bool) (out []row, cursorRow, cursorCol int) {
	width = max(width, 4)
	cursor = min(max(cursor, 0), len(s))
	var cur []cell
	used := 0
	start := func(lead string) {
		cur, used = []cell{{lead, 2, bold}}, 2
	}
	end := func() { out = append(out, draw(cur, noColor)) }
	add := func(part string) {
		for part != "" {
			g, w := cluster(part)
			part = part[len(g):]
			switch {
			case g == "\n":
				end()
				start("  ")
				continue
			case used+w > width:
				end()
				start("  ")
			}
			cur, used = append(cur, cell{g: g, w: w}), used+w
		}
	}
	start("> ")
	add(Clean(s[:cursor]))
	after := Clean(s[cursor:])
	if used >= width { // the cursor goes to the next row
		end()
		start("  ")
	}
	cursorRow, cursorCol = len(out), used
	add(after)
	end()
	return out, cursorRow, cursorCol
}

// footerLine says who answers, how full the conversation is and what it spent,
// as far as it is known. What did not come with an answer is said to be missing,
// never shown as 0. It has no spans when there is nothing to say.
func footerLine(v View) line {
	c := v.Chat
	missed := responded(c)
	// unknown is what is said of a datum that is not known
	unknown := func(said string) string {
		if missed {
			return said
		}
		return ""
	}
	provider, model, found := strings.Cut(oneLine(c.Model), "/")
	who := provider
	switch {
	case found:
		who += " · " + model
	case who == "":
		who = unknown(v.Words.Say("shell.footer.model_unknown"))
	}
	effort := unknown(v.Words.Say("shell.footer.effort_unknown"))
	if c.Effort != "" {
		effort = v.Words.Say("shell.footer.effort", "effort", oneLine(c.Effort))
	}
	// the context is asked for when a turn ends or the conversation is compacted:
	// before that, its absence says nothing
	asked := c.Context != nil || !c.Turn.Running && c.Turn.Result != ""
	said := slices.DeleteFunc([]string{who, effort, contextWords(v.Words, c.Context, missed && asked), spentWords(v.Words, c.Usage, missed)},
		func(s string) bool { return s == "" })
	var l line
	if len(said) > 0 {
		l = text(strings.Join(said, " · "), dim)
	}
	if v.NoAsk {
		lead := []span{{v.Words.Say("shell.footer.no_ask"), attention}}
		if len(said) > 0 {
			lead = append(lead, span{" · ", dim})
		}
		l.spans = append(lead, l.spans...)
	}
	return l
}

// responded reports whether the model already answered: with a tool, or with a
// text that is whole. While the first one comes nothing is missing yet.
func responded(c chat.Chat) bool {
	for i, it := range c.Items {
		if it.Kind == chat.KindTool || it.Kind == chat.KindText && final(c, i) {
			return true
		}
	}
	return false
}

func contextWords(w *words.Words, u *chat.ContextUse, missed bool) string {
	switch {
	case u == nil || u.Used == nil && u.Window == nil:
		if !missed {
			return ""
		}
		return w.Say("shell.footer.context_unknown")
	case u.Used == nil:
		if !missed {
			return w.Say("shell.footer.context_max", "max", tokens(*u.Window))
		}
		return w.Say("shell.footer.context_unknown_max", "max", tokens(*u.Window))
	case u.Window == nil || *u.Window <= 0:
		return w.Say("shell.footer.context_used", "used", tokens(*u.Used))
	}
	return w.Say("shell.footer.context_of", "used", tokens(*u.Used), "window", tokens(*u.Window), "percent", *u.Used*100 / *u.Window)
}

func tokens(n int) string {
	short := func(f float64) string { return strings.TrimSuffix(strconv.FormatFloat(f, 'f', 1, 64), ".0") }
	switch {
	case n >= 1_000_000:
		return short(float64(n)/1e6) + "M"
	case n >= 1000:
		return short(float64(n)/1e3) + "k"
	}
	return strconv.Itoa(n)
}

func spentWords(w *words.Words, s chat.Spend, missed bool) string {
	if s.Cost == nil {
		if !missed {
			return ""
		}
		return w.Say("shell.footer.spent_unknown")
	}
	decimals := 2
	if *s.Cost > 0 && *s.Cost < 0.01 {
		decimals = 4
	}
	cost := "$" + strconv.FormatFloat(*s.Cost, 'f', decimals, 64)
	if s.Partial {
		return w.Say("shell.footer.spent_at_least", "cost", cost)
	}
	return w.Say("shell.footer.spent", "cost", cost)
}
