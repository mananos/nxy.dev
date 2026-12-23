package render

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// View is what there is to draw.
type View struct {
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
		menu, col := menuRows(*v.Menu, v.Width, max(room-len(foot)-len(above), min(room-len(foot), 4)), noColor)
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
		out = append(out, retryLine(*c.Retry))
	}
	if c.Compacting {
		out = append(out, text("Compactando la charla…", dim))
	}
	// while a question is open it is the person who is awaited
	waits := slices.ContainsFunc(c.Items, func(it chat.Item) bool { return it.Kind == chat.KindQuestion && it.Open })
	if len(out) == 0 && c.Turn.Running && !waits {
		out = append(out, text("Trabajando…", dim))
	}
	for _, queued := range [][]string{c.Queue.Steering, c.Queue.FollowUp} {
		for _, m := range queued {
			out = append(out, line{spans: []span{{"en cola: " + oneLine(m), dim}}, cut: true})
		}
	}
	for _, l := range strings.Split(v.Hint, "\n") {
		if words := oneLine(strings.TrimPrefix(l, chat.Command)); words != "" {
			out = append(out, text(words, attention))
		}
	}
	return out
}

func retryLine(a chat.Attempt) line {
	s := fmt.Sprintf("Reintento %d", a.Number)
	if a.Max > 0 {
		s += fmt.Sprintf(" de %d", a.Max)
	}
	if a.DelayMS > 0 {
		s += fmt.Sprintf(" en %ds", (a.DelayMS+999)/1000)
	}
	words := TroubleWords(a.Trouble)
	first, n := utf8.DecodeRuneInString(words)
	s += ": " + strings.ToLower(string(first)) + words[n:]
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
	unknown := func(words string) string {
		if missed {
			return words
		}
		return ""
	}
	provider, model, found := strings.Cut(oneLine(c.Model), "/")
	who := provider
	switch {
	case found:
		who += " · " + model
	case who == "":
		who = unknown("modelo sin informar")
	}
	effort := unknown("effort sin informar")
	if c.Effort != "" {
		effort = "effort " + oneLine(c.Effort)
	}
	// the context is asked for when a turn ends or the conversation is compacted:
	// before that, its absence says nothing
	asked := c.Context != nil || !c.Turn.Running && c.Turn.Result != ""
	said := slices.DeleteFunc([]string{who, effort, contextWords(c.Context, missed && asked), spentWords(c.Usage, missed)},
		func(s string) bool { return s == "" })
	var l line
	if len(said) > 0 {
		l = text(strings.Join(said, " · "), dim)
	}
	if v.NoAsk {
		lead := []span{{"no pide permisos", attention}}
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

func contextWords(u *chat.ContextUse, missed bool) string {
	switch {
	case u == nil || u.Used == nil && u.Window == nil:
		if !missed {
			return ""
		}
		return "contexto sin informar"
	case u.Used == nil:
		if !missed {
			return "contexto máx. " + tokens(*u.Window)
		}
		return "contexto sin informar (máx. " + tokens(*u.Window) + ")"
	case u.Window == nil || *u.Window <= 0:
		return "contexto " + tokens(*u.Used)
	}
	return fmt.Sprintf("contexto %s/%s (%d%%)", tokens(*u.Used), tokens(*u.Window), *u.Used*100 / *u.Window)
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

func spentWords(s chat.Spend, missed bool) string {
	if s.Cost == nil {
		if !missed {
			return ""
		}
		return "gasto sin informar"
	}
	decimals := 2
	if *s.Cost > 0 && *s.Cost < 0.01 {
		decimals = 4
	}
	words := "$" + strconv.FormatFloat(*s.Cost, 'f', decimals, 64)
	if s.Partial {
		return "gasto al menos " + words
	}
	return "gasto " + words
}
