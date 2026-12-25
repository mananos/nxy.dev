package render

import (
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
	"github.com/mananos/nxy.dev/v2/internal/shell/input"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// View is what there is to draw.
type View struct {
	Words  *words.Words // of the language the person reads
	Chat   chat.Chat
	Text   string // of the box
	Cursor int    // byte of Text the cursor is before
	// Sent is a message on its way that Chat does not have yet, given at SentAt:
	// it is seen as its last block, at work. Empty if there is none.
	Sent   string
	SentAt time.Time
	Width  int    // cells of the terminal
	Height int    // rows of the terminal
	NoAsk  bool   // tools run without asking
	Hint   string // a line of whoever runs the shell, above the box
	Trial  string // the version in use, if it is not a final one
	Ask    *AskView
	Menu   *Menu     // nil if there is none
	List   *List     // of commands over the box, nil if not open
	Pane   Pane      // another view in place of the conversation, nil if none
	Now    time.Time // by which what is running is timed; zero leaves it without
	// Title is that of the conversation; Project and Branch are where the person
	// is. Without a Project there is no header, and Branch is empty without git.
	Title, Project, Branch string
	// ModelName is what the model in use is called, empty if it is not known.
	ModelName string
	// Recent are the saved conversations offered at the start, and Marked the
	// number of the one Enter would go on with, 0 for none.
	Recent []Recent
	Marked int
	// Animate: while there is work, a light runs by the clock of Now. It takes
	// colors.
	Animate bool

	// top is the first row shown of the question, if it does not fit whole
	top int
	// margin are the rows left empty over the screen, and as many under it
	margin int
	// paneled: the panel is beside, which says who answers
	paneled bool
	// home: the start has the screen
	home bool
	// open are the items that are open questions, if known: the Painter follows
	// them, and they are not looked for
	open  []int
	known bool
}

// bottom is what goes below the conversation, leaving it at least a row, where
// the cursor is in it, the row of the plate of the box, -1 if it has none, and
// how the question in it is gone through.
func bottom(v View, noColor bool) (out []row, cursorRow, cursorCol, plate int, scroll askScroll) {
	room := max(v.Height-2*v.margin-1, 1)

	var foot []row
	// a question in a low window takes all of it: it is not answered unseen
	if low := v.Menu == nil && asked(v) != nil && v.Height < compactBelow; low {
		room = max(v.Height, 1)
	} else {
		for _, l := range margined(footerLines(v)) {
			l.cut = true
			foot = append(foot, wrap(l, v.Width, noColor)...)
		}
	}
	if len(foot) >= room {
		foot = foot[:room-1]
	}
	room -= len(foot)

	above := append([]row{{}}, wrapAll(margined(statusLines(v)), v.Width, noColor)...)
	var box []row
	plated := true
	switch q := asked(v); {
	case v.Menu != nil:
		wide, pad := v.Width, 0
		if v.home { // in the column of the box, which it takes the place of
			wide, _ = homeColumn(v.Width) // wider only for what does not fit in it
			wide = min(max(wide, menuWidth(v.Words, *v.Menu, noColor)), v.Width)
			pad = (v.Width - wide) / 2
		}
		box, cursorCol = menuRows(v.Words, *v.Menu, wide, max(room-len(above), min(room, 4)), v.Height >= compactBelow, noColor)
		if pad > 0 {
			cursorCol += pad
			for i := range box {
				box[i] = indented(box[i], pad)
			}
		}
	case q != nil:
		above, box, cursorRow, cursorCol, scroll = questionBox(v, v.Chat.Items[askedAt(v)], above, room, noColor)
	default:
		listed := 0                   // the rows the list asks for
		if v.List != nil && !v.home { // at the start it is drawn over, moving nothing
			listed = min(len(v.List.Entries), listMost) + 2
		}
		box, cursorRow, cursorCol = writeBox(v, room, len(above)+listed, noColor)
		if v.List != nil && !v.home { // what is going on gives way to it
			above = append(above, listOver(v, v.Width, room-len(box), noColor)...)
		}
		plated = v.Height >= compactBelow
	}
	// with no room for all of it, what is above the box goes first
	if over := len(above) + len(box) - room; over > 0 {
		above = above[min(over, len(above)):]
	}
	if over := len(above) + len(box) - room; over > 0 {
		box, cursorRow = box[over:], max(cursorRow-over, 0)
		plated = false
	}
	out = append(append(above, box...), foot...)
	plate = -1
	if plated {
		plate = len(above)
	}
	return out, len(above) + cursorRow, cursorCol, plate, scroll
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
	return text(Retrying(w, a), attention)
}

// Retrying is a retry the engine waits on, told in a line.
func Retrying(w *words.Words, a chat.Attempt) string {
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
	return s
}

// textWidth are the cells of a row of what is written, in a column of width: a
// framed box leaves them to its sides and to a space before the end.
func textWidth(width int, framed bool) int {
	if framed {
		return max(width-5, 2)
	}
	return max(width, 4) - 2
}

// boxRows draws the message being written, and finds the cursor in it. Its rows
// are those the cursor moves by.
func boxRows(s string, cursor, inner int, noColor bool) (out []row, cursorRow, cursorCol int) {
	cursor = min(max(cursor, 0), len(s))
	styles := theme(noColor)
	clean := Clean(s)
	at := len(Clean(s[:cursor]))
	lead := "  "
	if noColor { // without the ground of the box, a sign says where it is written
		lead = "> "
	}
	rows := input.Lay(clean, inner)
	for i, l := range rows {
		cur, used := row{{Text: lead, Width: 2, Style: styles[bold]}}, 0
		lead = "  "
		// the last row that starts at or before the cursor has it
		here := at >= l.Start && (i+1 == len(rows) || at < rows[i+1].Start)
		for j := l.Start; j < l.End; {
			g, w := canvas.Cluster(clean[j:l.End])
			if here && j == at {
				cursorRow, cursorCol = len(out), min(used, inner-1)+2
			}
			j += len(g)
			if used+w <= inner { // the spaces a row ends with are not seen
				cur, used = append(cur, canvas.Cell{Text: g, Width: w}), used+w
			} else {
				used = inner
			}
		}
		out = append(out, cur)
		if here && at >= l.End {
			if used >= inner { // the cursor goes to the next row
				out = append(out, row{{Text: lead, Width: 2, Style: styles[bold]}})
				used = 0
			}
			cursorRow, cursorCol = len(out)-1, used+2
		}
	}
	return out, cursorRow, cursorCol
}

// footerLines say, where there is no panel, who answers, how full the
// conversation is and what it spent, as far as it is known: what did not come
// with an answer is left out, never shown as 0. They also warn that permissions
// are not asked for and that the version is one of trial, if the header does
// not; the latter has its own line when both do not fit in one. There is none
// when there is nothing to say.
func footerLines(v View) []line {
	c := v.Chat
	var said []string
	if v.home {
		// the line of the box says who answers
	} else if !v.paneled && headerModel(v, false) != nil { // the header says the rest
		if spent := spentWords(v.Words, c.Usage); spent != "" {
			said = []string{spent}
		}
	} else if !v.paneled {
		provider, model, found := strings.Cut(oneLine(c.Model), "/")
		if name := oneLine(v.ModelName); found && name != "" {
			model = name
		}
		who := provider
		if found {
			who += " · " + model
		}
		effort := ""
		if c.Effort != "" {
			effort = v.Words.Say("shell.footer.effort", "effort", oneLine(c.Effort))
		}
		said = slices.DeleteFunc([]string{who, effort, contextWords(v.Words, c.Context), spentWords(v.Words, c.Usage)},
			func(s string) bool { return s == "" })
	}
	var warnings []string
	if v.NoAsk && !headed(v) {
		warnings = append(warnings, v.Words.Say("shell.footer.no_ask"))
	}
	if v.Trial != "" && !headed(v) {
		warnings = append(warnings, v.Words.Say("shell.trial", "version", oneLine(v.Trial)))
	}
	var out []line
	if len(warnings) == 2 && row(canvas.Cells(strings.Join(warnings, " · "), canvas.Style{})).width() >= v.Width-talkMargin {
		out, warnings = []line{{spans: []span{{warnings[0], attention}}}}, warnings[1:]
	}
	var l line
	for _, s := range warnings {
		if len(l.spans) > 0 {
			l.spans = append(l.spans, span{" · ", dim})
		}
		l.spans = append(l.spans, span{s, attention})
	}
	if len(said) > 0 {
		if len(l.spans) > 0 {
			l.spans = append(l.spans, span{" · ", dim})
		}
		l.spans = append(l.spans, text(strings.Join(said, " · "), dim).spans...)
	}
	if len(l.spans) > 0 { // with nothing to say it takes no row
		out = append(out, l)
	}
	return out
}

func contextWords(w *words.Words, u *chat.ContextUse) string {
	switch {
	case u == nil || u.Used == nil && u.Window == nil:
		return ""
	case u.Used == nil:
		return w.Say("shell.footer.context_max", "max", tokens(*u.Window))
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

func spentWords(w *words.Words, s chat.Spend) string {
	if s.Cost == nil {
		return ""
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
