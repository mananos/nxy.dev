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
	// Images are those of the box, each placed in Text.
	Images []input.Placed
	// Sent is a message on its way that Chat does not have yet: it is seen as its
	// last block, at work.
	Sent Sending
	// NoRetry: a failed turn is not offered to be tried again.
	NoRetry bool
	Width   int       // cells of the terminal
	Height  int       // rows of the terminal
	Mode    chat.Mode // said if it is not chat.ModeManual; empty is that one
	Hint    string    // a line of whoever runs the shell, above the box
	Trial   string    // the version in use, if it is not a final one
	Ask     *AskView
	Menu    *Menu     // nil if there is none
	List    *List     // of commands over the box, nil if not open
	Pane    Pane      // another view in place of the conversation, nil if none
	Find    *FindView // the search under way, nil if none
	// SummingSince is when the summing up under way started, zero if not known
	SummingSince time.Time
	Now          time.Time // by which what is running is timed; zero leaves it without
	// Title is that of the conversation; Project and Branch are where the person
	// is. Without a Project there is no header, and Branch is empty without git.
	Title, Project, Branch string
	// ModelName is what the model in use is called, empty if it is not known.
	ModelName string
	// Recents are the saved conversations offered at the start.
	Recents Recents
	// Editing: a message was taken out of the queue to be changed.
	Editing Editing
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

// Recents are the saved conversations offered at the start, and Marked the
// number of the one Enter would go on with, 0 for none.
type Recents struct {
	List   []Recent
	Marked int
}

// Editing is where the message being changed waited, if one is.
type Editing int

const (
	NotEditing   Editing = iota
	EditingNow           // among those that go now
	EditingLater         // among those that wait for the turn to end
)

// bottomRows is what goes below the conversation.
type bottomRows struct {
	rows []row
	// where the cursor is in rows, cursorRow being noCursor if nowhere
	cursorRow, cursorCol int
	plate                int       // the row of the plate of the box, -1 if it has none
	scroll               askScroll // how the question in it is gone through
	shown                int       // the rows seen of a view in the place of the box
}

// boxArea is the box, or what takes its place, with what is said over it. Its
// cursor is counted from the first row of the box.
type boxArea struct {
	above, box           []row
	cursorRow, cursorCol int
	plated               bool // the box has a plate
	scroll               askScroll
	shown                int
}

// bottom is what goes below the conversation, leaving it at least a row.
func bottom(v View, noColor bool) bottomRows {
	foot, room := footRows(v, noColor)
	a := areaOfBox(v, room, noColor)
	a.cut(room)
	out := bottomRows{rows: append(append(a.above, a.box...), foot...), cursorRow: a.cursorRow,
		cursorCol: a.cursorCol, plate: -1, scroll: a.scroll, shown: a.shown}
	if a.plated {
		out.plate = len(a.above)
	}
	if out.cursorRow != noCursor {
		out.cursorRow += len(a.above)
	}
	return out
}

// footRows are the rows of the foot, and those it leaves to what is over it.
func footRows(v View, noColor bool) (foot []row, room int) {
	room = max(v.Height-2*v.margin-1, 1)
	// a question in a low window takes all of it: it is not answered unseen
	if low := v.Menu == nil && asked(v) != nil && v.Height < compactBelow; low {
		room = max(v.Height, 1)
	} else {
		lines, wide, pad := footerLines(v), v.Width, 0
		if v.home { // in the column of the box, with its frame
			wide, pad = boxColumn(v, noColor)
			wide = v.Width - pad // what does not fit in it goes on to the right
		} else {
			lines = margined(lines)
		}
		for _, l := range lines {
			l.cut = true
			for _, r := range wrap(l, wide, noColor) {
				if pad > 0 {
					r = indented(r, pad)
				}
				foot = append(foot, r)
			}
		}
	}
	if len(foot) >= room {
		foot = foot[:room-1]
	}
	return foot, room - len(foot)
}

// statusRows are what is said over the box, at the start from where its frame
// does.
func statusRows(v View, noColor bool) []row {
	if !v.home {
		return wrapAll(margined(statusLines(v)), v.Width, noColor)
	}
	_, pad := homeColumn(v.Width)
	out := wrapAll(statusLines(v), v.Width-pad, noColor)
	for i := range out {
		out[i] = indented(out[i], pad)
	}
	return out
}

// areaOfBox draws what takes the place of the box, for room rows.
func areaOfBox(v View, room int, noColor bool) boxArea {
	a := boxArea{above: append([]row{{}}, statusRows(v, noColor)...), plated: true}
	switch q := asked(v); {
	case v.Find != nil && v.Menu == nil && v.Pane == nil && q == nil:
		a.box, a.cursorRow, a.cursorCol = findBox(v, max(room-len(a.above), 1), noColor)
		a.plated = v.Height >= compactBelow
	case v.Menu != nil || v.Pane != nil: // at the start; over a conversation it is a window
		a.inPlace(v, room, noColor)
	case q != nil:
		f := questionBox(v, v.Chat.Items[askedAt(v)], a.above, room, noColor)
		a.above, a.box, a.cursorRow, a.cursorCol, a.scroll = f.above, f.box, f.cursorRow, f.cursorCol, f.scroll
	default:
		a.writing(v, room, noColor)
	}
	return a
}

// inPlace draws the list or the view that is in the place of the box, in its
// column.
func (a *boxArea) inPlace(v View, room int, noColor bool) {
	wide, pad := boxColumn(v, noColor)
	most := max(room-len(a.above), min(room, boxListLeast))
	most = max(most-len(logo), min(most, menuLeast)) // the name keeps its place over it
	if paneOf(v) != nil {
		quiet := v
		quiet.Hint = "" // it is said over it
		a.box, a.cursorRow, a.cursorCol, a.shown = paneRows(quiet, wide, most, v.Height >= compactBelow, false, noColor)
	} else {
		a.box, a.cursorRow, a.cursorCol = menuRows(v.Words, *v.Menu, wide, most, v.Height >= compactBelow, noColor)
	}
	if pad > 0 {
		a.cursorCol += pad
		for i := range a.box {
			a.box[i] = indented(a.box[i], pad)
		}
	}
}

// writing draws the box the message is written in, and the list over it.
func (a *boxArea) writing(v View, room int, noColor bool) {
	listed := 0 // the rows the list asks for
	if v.List != nil {
		listed = min(len(v.List.Entries), listMost) + 2
		if v.home { // its place is kept whatever it has, so nothing moves
			listed = listMost + 2
		}
	}
	a.box, a.cursorRow, a.cursorCol = writeBox(v, room, len(a.above)+listed, noColor)
	switch {
	case v.List == nil:
	case v.home:
		a.above = append(a.above, homeList(v, room-len(a.box), len(a.above), noColor)...)
	default: // what is going on gives way to it
		a.above = append(a.above, listOver(v, v.Width, room-len(a.box), noColor)...)
	}
	a.plated = v.Height >= compactBelow
}

// cut leaves what fits in room rows: with no room for all of it, what is above
// the box goes first.
func (a *boxArea) cut(room int) {
	if over := len(a.above) + len(a.box) - room; over > 0 {
		a.above = a.above[min(over, len(a.above)):]
	}
	if over := len(a.above) + len(a.box) - room; over > 0 {
		a.box = a.box[over:]
		if a.cursorRow != noCursor {
			a.cursorRow = max(a.cursorRow-over, 0)
		}
		a.plated = false
	}
}

// homeList is the place of the list over the box at the start, in at most free
// rows of which over are taken: the list is at its end, and the name keeps its
// place over it.
func homeList(v View, free, over int, noColor bool) []row {
	kept := max(min(listMost+2, max(free-over-len(logo), min(free, homeListLeast))), 0)
	wide, pad := homeColumn(v.Width)
	list := listOver(v, wide, kept, noColor)
	out := make([]row, kept-len(list), kept)
	for _, r := range list {
		out = append(out, indented(r, pad))
	}
	return out
}

// boxColumn is the column of the box at the start, or of the list in its place:
// how wide it is and the cells before it.
func boxColumn(v View, noColor bool) (wide, pad int) {
	wide, _ = homeColumn(v.Width)
	if v.Menu != nil { // wider only for what does not fit in it
		wide = min(max(wide, menuWidth(v.Words, *v.Menu, noColor)), v.Width)
	}
	return wide, (v.Width - wide) / 2
}

// statusLines is what is going on: retrying, compacting, the queue and the hint.
func statusLines(v View) []line {
	c := v.Chat
	var out []line
	if c.Retry != nil {
		out = append(out, retryLine(v.Words, *c.Retry))
	}
	// the line of the box of messages says it, where that box is seen
	if c.Compacting && (c.Retry != nil || waiting(v) || v.Menu != nil || v.Find != nil) {
		out = append(out, text(v.Words.Say("shell.status.compacting"), dim))
	}
	out = append(out, queueLines(v, v.Words.Say("shell.status.steering"), c.Queue.Steering, EditingNow)...)
	out = append(out, queueLines(v, v.Words.Say("shell.status.follow_up"), c.Queue.FollowUp, EditingLater)...)
	return append(out, hintLines(v)...)
}

// queueLines is a group of the messages that wait, under its name, with a bar
// each; the one being changed is told in its place, if it was of this group.
func queueLines(v View, name string, messages []string, group Editing) []line {
	edited := v.Editing == group
	if len(messages) == 0 && !edited {
		return nil
	}
	out := []line{text(name, dim)}
	barred := func(said string, s style) {
		out = append(out, line{spans: []span{{"│ ", s}, {said, s}}, cut: true})
	}
	for _, m := range messages {
		barred(oneLine(m), dim)
	}
	if edited {
		barred(v.Words.Say("shell.status.editing"), attention)
	}
	return out
}

// hintLines is what whoever runs the shell has to say.
func hintLines(v View) []line {
	var out []line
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
	// what a provider says of its limits is in its own language and words
	ofUse := a.Trouble == chat.TroubleLimit || a.Trouble == chat.TroubleCredits
	if why := oneLine(a.Error); why != "" && !ofUse {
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
func boxRows(s string, cursor, inner int, noColor bool, marks ...mark) (out []row, cursorRow, cursorCol int) {
	cursor = min(max(cursor, 0), len(s))
	styles := theme(noColor)
	clean := Clean(s)
	at := len(Clean(s[:cursor]))
	lead := "  "
	if noColor { // without the ground of the box, a sign says where it is written
		lead = "> "
	}
	var whole []input.Line // the tags of the images
	for _, m := range marks {
		whole = append(whole, input.Line{Start: m.from, End: m.to})
	}
	rows := input.Lay(clean, inner, whole...)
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
			cell := canvas.Cell{Text: g, Width: w}
			for _, m := range marks {
				if j >= m.from && j < m.to {
					cell.Style = m.style
				}
			}
			j += len(g)
			if used+w <= inner { // the spaces a row ends with are not seen
				cur, used = append(cur, cell), used+w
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
// with an answer is left out, never shown as 0. They also say the mode, if it is
// not Manual, and that the version is one of trial, if the header does
// not; the latter has its own line when both do not fit in one. There is none
// when there is nothing to say.
func footerLines(v View) []line {
	c := v.Chat
	var said []string
	if v.home {
		// the line of the box says who answers
	} else if !v.paneled && len(headerModel(v, false).model) > 0 { // the header says the rest
		// the spend goes there, or nowhere if it does not fit; only a header
		// without a place even for the model leaves it here
		if _, answers := header(v, false); !answers {
			if spent := spentSaid(v.Words, c); spent != "" {
				said = []string{spent}
			}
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
		said = slices.DeleteFunc([]string{who, effort, contextWords(v.Words, c.Context), spentSaid(v.Words, c)},
			func(s string) bool { return s == "" })
	}
	var warnings []span
	if mode := modeSaid(v); mode != "" && !headed(v) {
		look := plain
		if v.Mode == chat.ModeYolo {
			look = attention
		}
		warnings = append(warnings, span{mode, look})
	}
	if v.Trial != "" && !headed(v) {
		warnings = append(warnings, span{v.Words.Say("shell.trial", "version", oneLine(v.Trial)), attention})
	}
	var out []line
	room := v.Width - talkMargin
	if v.home { // it starts where the box does
		_, pad := homeColumn(v.Width)
		room = v.Width - pad
	}
	if len(warnings) == 2 && row(canvas.Cells(warnings[0].text+" · "+warnings[1].text, canvas.Style{})).width() >= room {
		out, warnings = []line{{spans: warnings[:1]}}, warnings[1:]
	}
	var l line
	for _, s := range warnings {
		if len(l.spans) > 0 {
			l.spans = append(l.spans, span{" · ", dim})
		}
		l.spans = append(l.spans, s)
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
		return w.Say("shell.footer.context_max", "max", tokens(w, *u.Window))
	case u.Window == nil || *u.Window <= 0:
		return w.Say("shell.footer.context_used", "used", tokens(w, *u.Used))
	}
	return w.Say("shell.footer.context_of", "used", tokens(w, *u.Used), "window", tokens(w, *u.Window), "percent", *u.Used*100 / *u.Window)
}

// tokens says a count of them short, with a decimal under 100k and from a
// million, as the language writes it.
func tokens(w *words.Words, n int) string {
	short := func(f float64) string {
		whole, tenth, _ := strings.Cut(strconv.FormatFloat(f, 'f', 1, 64), ".")
		if tenth == "0" {
			return whole
		}
		return w.Say("shell.number.tenths", "whole", whole, "tenth", tenth)
	}
	switch {
	case n >= 999_500:
		return short(float64(n)/1e6) + "M"
	case n >= 99_950:
		return strconv.Itoa((n+500)/1000) + "k"
	case n >= 1000:
		return short(float64(n)/1e3) + "k"
	}
	return strconv.Itoa(n)
}

// money says an amount of dollars, with more decimals under a cent.
func money(cost float64) string {
	decimals := 2
	if cost > 0 && cost < 0.01 {
		decimals = 4
	}
	return "$" + strconv.FormatFloat(cost, 'f', decimals, 64)
}

// spentSaid is what was spent as it is said where there is no panel: with how
// much of it was of reviewing, if any was.
func spentSaid(w *words.Words, c chat.Chat) string {
	spent, r := spentWords(w, c.Usage), c.Reviewing
	if spent == "" || r == nil {
		return spent
	}
	var review string
	switch n, known := spentTokens(*r); {
	case r.Cost != nil && r.Partial:
		review = w.Say("shell.footer.at_least", "cost", costWords(w, *r))
	case r.Cost != nil:
		review = costWords(w, *r)
	case known:
		review = w.Say("shell.footer.tokens", "tokens", tokens(w, n))
	default:
		return spent
	}
	return w.Say("shell.footer.spent_reviewing", "spent", spent, "review", review)
}

// costWords is the cost of s, marked if it is estimated.
func costWords(w *words.Words, s chat.Spend) string {
	if s.Estimated {
		return w.Say("shell.footer.estimated", "cost", money(*s.Cost))
	}
	return money(*s.Cost)
}

// spentWords is the price of what was spent: "" if none is known, or with a
// plan.
func spentWords(w *words.Words, s chat.Spend) string {
	if s.Cost == nil || s.Plan {
		return ""
	}
	cost := costWords(w, s)
	if s.Partial {
		return w.Say("shell.footer.spent_at_least", "cost", cost)
	}
	return w.Say("shell.footer.spent", "cost", cost)
}
