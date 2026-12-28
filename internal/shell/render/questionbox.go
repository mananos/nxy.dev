package render

import (
	"slices"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// noCursor is the row of the cursor where nothing is written: it is not shown.
const noCursor = -1 << 20

// questionFrame is the box of the open question, as it is drawn.
type questionFrame struct {
	above     []row // the rows over it that did not give way
	box       []row
	cursorRow int // in box, noCursor where nothing is written
	cursorCol int
	scroll    askScroll
}

// askBox is the box of the open question while it is put together.
type askBox struct {
	framed    bool
	wide, pad int // the width of what is inside, and its space at each side
	room      int // the rows left for the box

	head   row   // what is on its line
	body   []row // what is asked, gone through if it does not fit
	warned []row // what is to be known before choosing
	pinned []row // the warning and the options in view, which stay
	foot   []row // how to answer
	keys   row   // the ones under the box, nil for none

	options  []row
	after    []row // the options under the one that is being written on
	from, to int   // the rows of the chosen option
	tallest  int   // the rows of the longest option
	how      *line

	writes  bool
	inline  bool  // it is written on the row of the option that says so
	input   []row // where the answer is written
	at, col int   // the cursor in input
}

// questionBox is the box of the open question: all of what is asked, which is
// gone through if it does not fit, and in the place of the box of messages the
// options to choose from, or where the answer is written. above are the rows
// over it, which give way to it.
func questionBox(v View, it chat.Item, above []row, room int, noColor bool) questionFrame {
	b := &askBox{framed: v.Height >= compactBelow, wide: v.Width, room: room}
	// inside the frame what is asked has a space on each side
	if b.framed {
		b.wide, b.pad = max(v.Width-6, 2), talkMargin
		b.room = max(room-1, 1) // the line under it
	}
	b.asking(v, it, noColor)
	b.answering(v, noColor)
	b.giveWay(v, len(above), noColor)
	above, free := b.fit(above)
	rest, under, scroll := b.through(v, free, noColor)
	out := b.assemble(v, rest, under, noColor)
	out.above, out.scroll = above, scroll
	return out
}

// asking puts what is asked in the box, and its title on the line.
func (b *askBox) asking(v View, it chat.Item, noColor bool) {
	permission, listed := it.Question.Kind == chat.AskPermission, it.Question.Kind == chat.AskSelect
	repeats := it.Question.Kind == chat.AskStuck
	name := v.Words.Say("shell.box.waiting")
	switch {
	case listed:
		name = v.Words.Say("shell.box.asks")
	case repeats:
		name = v.Words.Say("shell.stuck.title")
	}
	if !permission { // the options of a list are under it, to be chosen
		q := *it.Question
		q.Options = nil
		it.Question = &q
	}
	asked := questionLines(v.Words, it)
	if q := it.Question; permission {
		name = v.Words.Say("shell.box.permission")
		switch {
		case q.Search != nil: // inside its box it is not indented
			asked = searchLines(v.Words, *q, "", plain)
		case q.Site != "":
			asked = readLines(v.Words, *q, "", plain)
		case q.Title == "bash":
			asked = commandLines(v.Words, asked, *q)
		case q.Risk != "" && q.Review == nil:
			asked = slices.Insert(asked, 1, riskLine(v.Words, *q))
		}
		// a command has its own place for it
		if q.Review != nil && (q.Title != "bash" || q.Search != nil || q.Site != "") {
			asked = slices.Insert(asked, 1, reviewLine(v.Words, *q.Review))
		}
	}
	if repeats { // inside its box the step is not indented
		asked = stuckLines(v.Words, *it.Question, "")
	}
	var said []span
	if n := counted(v); n != "" {
		said = []span{{n, dim}}
	}
	// a list and a permission say inside what they ask; what another question asks
	// goes on the line of the box if it fits there
	switch {
	case listed && len(asked) > 0:
		asked[0] = text(asked[0].spans[0].text, bold)
	case !permission && !repeats:
		said, asked = onTheLine(name, said, asked, v.Width-6)
	}
	title := titleOf(name, false, true, said, noColor)
	b.head = row(canvas.Truncate(title, v.Width))
	if b.framed {
		b.head = frameTop(title, nil, v.Width, edge(true, noColor))
	}
	b.body = wrapAll(asked, b.wide, noColor)
}

// onTheLine moves the first of asked to what is said on the line of the box, if
// with the name it has at most width cells.
func onTheLine(name string, said []span, asked []line, width int) ([]span, []line) {
	if len(asked) == 0 {
		return said, asked
	}
	used := Width(name) + 2 + Width(asked[0].spans[0].text)
	for _, s := range said {
		used += Width(s.text) + 2
	}
	if used > width {
		return said, asked
	}
	if said != nil {
		said = append(said, span{"  ", plain})
	}
	return append(said, asked[0].spans...), asked[1:]
}

// answering puts in the box the options to choose from, or where the answer is
// written.
func (b *askBox) answering(v View, noColor bool) {
	warning, options, about, how := askParts(v)
	b.how = how
	b.warned = wrapAll(warning, b.wide, noColor)
	chosen := v.Ask.Selected - 1
	b.writes, b.inline = writing(v), writingOwn(v)
	if b.inline { // its row is where the answer is written
		if rest := options[chosen+1:]; len(rest) > 0 {
			b.after, _, _, _ = optionRows(rest, -1, b.wide, noColor, about[chosen+1:]...)
		}
		options, chosen = options[:chosen], -1
	}
	b.options, b.from, b.to, b.tallest = optionRows(options, chosen, b.wide, noColor, about...)
	if b.inline { // the window of the options is the one next to what is written
		b.from, b.to = max(len(b.options)-1, 0), len(b.options)
	}
	if b.writes {
		b.write(v, noColor)
	}
}

// write puts in the box where the answer is written.
func (b *askBox) write(v View, noColor bool) {
	inner, width, before := textWidth(v.Width, b.framed), b.wide+b.pad, "  "
	if b.inline { // it starts where the text of the options does
		inner, width, before = max(b.wide-2, 2), b.wide, ""
	}
	b.input, b.at, b.col = boxRows(v.Ask.Text, v.Ask.Cursor, inner, noColor || !b.framed)
	if hint := writeHint(v); hint != "" {
		said := canvas.Cells(before+hint, theme(noColor)[dim])
		b.input[0] = canvas.Truncate(append(slices.Clip(b.input[0]), said...), width)
	}
	if !b.inline {
		return
	}
	lead := row(cellsOf([]span{chosenLead}, theme(noColor)))
	b.input[0] = append(lead, b.input[0][1:]...) // boxRows leads with one cell of two
	if !noColor {
		b.input = striped(b.input, selectedBehind, b.wide)
	}
}

// giveWay leaves out or cuts what goes first when there is no room, in this
// order: how to answer, and what is written. over are the rows above the box.
func (b *askBox) giveWay(v View, over int, noColor bool) {
	// the keys go under the box, if there is room for them
	if b.framed && b.room >= len(b.warned)+min(len(b.options), 3)+len(b.input)+len(b.after)+4 {
		b.keys = keyRow(askKeys(v), max(v.Width-talkMargin, 1), noColor)
		b.room--
	}
	switch {
	case b.how != nil:
		b.foot = wrapAll([]line{*b.how}, b.wide, noColor)
	case !b.framed:
		b.foot = []row{keyRow(askKeys(v), b.wide, noColor)}
	}
	if 1+min(len(b.body), 3)+len(b.warned)+min(len(b.options), 3)+len(b.foot)+max(len(b.input), 1)+len(b.after) > b.room {
		b.foot = nil
	}
	if b.writes {
		need := min(len(b.body), 2)
		avail := max(b.room-over-1-len(b.warned)-len(b.options)-len(b.after)-len(b.foot)-need, min(b.room-len(b.options)-len(b.after)-2, 2), 1)
		width := b.wide + b.pad
		if b.inline {
			width = b.wide
		}
		b.input, b.at = capped(v, b.input, b.at, avail, width, noColor)
	}
}

// fit settles what stays in view and what is gone through, and drops the rows
// above that give way. free are the rows left for what is asked.
func (b *askBox) fit(above []row) (kept []row, free int) {
	// a warning that leaves no room is gone through with the text
	if len(b.warned) > max(b.room-3, 0) {
		b.body, b.warned = append(b.body, b.warned...), nil
	}
	// too many options to be all in view are seen through a window that follows
	// the chosen one; one that does not fit in it is also gone through with the
	// text
	most := max(b.room-3-len(b.warned)-len(b.input)-len(b.after), 1)
	if b.tallest > most {
		b.body = append(b.body, b.options...)
	}
	b.pinned = append(slices.Clip(b.warned), following(b.options, b.from, b.to, most)...)

	free = b.room - len(above) - 1 - len(b.pinned) - len(b.foot) - len(b.input) - len(b.after)
	if short := min(len(b.body), 3) - free; short > 0 {
		drop := min(short, len(above))
		above, free = above[drop:], free+drop
	}
	return above, free
}

// through are the rows over where the answer is written, with what is asked from
// where the person got to, and the ones under it, in free rows for what is asked.
func (b *askBox) through(v View, free int, noColor bool) (rest, under []row, scroll askScroll) {
	// what is left over is air: before the options, and around it all
	var gap, top []row
	if spare := free - len(b.body); b.framed {
		if spare >= 1 && len(b.pinned)+len(b.after) > 0 {
			gap = []row{{}}
		}
		if spare >= 3 && v.Height >= tallFrom {
			top, under = []row{{}}, []row{{}}
		}
	}
	body := b.body
	if len(body) > free {
		shown := max(free-1, 1)
		scroll.most, scroll.page = len(body)-shown, max(shown-1, 1)
		scroll.top = min(max(v.top, 0), scroll.most)
		cut := slices.Clip(body[scroll.top : scroll.top+shown])
		if free >= 2 { // saying there is more gives way to what is asked
			more := v.Words.Say("shell.box.more", "above", scroll.top, "below", scroll.most-scroll.top)
			cut = append(cut, wrap(line{spans: []span{{more, attention}}, cut: true}, b.wide, noColor)[0])
		}
		body = cut
	}
	foot := b.foot
	if b.inline { // nothing parts it from the options
		foot = nil
	}
	for _, r := range slices.Concat(top, body, gap, b.pinned, foot) {
		rest = append(rest, indented(r, b.pad))
	}
	return rest, under, scroll
}

// assemble puts the box together, with its frame if it has one, and says where
// the cursor is.
func (b *askBox) assemble(v View, rest, under []row, noColor bool) questionFrame {
	st := edge(true, noColor)
	cursorRow, col := 1+len(rest)+b.at, b.col
	input := b.input
	if b.inline {
		input, col = nil, col+b.pad
		for _, r := range b.input {
			input = append(input, indented(r, b.pad))
		}
		for _, r := range slices.Concat(b.after, b.foot) {
			under = append(under, indented(r, b.pad))
		}
	}
	rest = append(append(rest, input...), under...)
	out := []row{b.head}
	for _, r := range rest {
		if b.framed {
			r = sided(r, v.Width, st)
		}
		out = append(out, r)
	}
	if len(out) > b.room {
		out = out[:max(b.room, 1)]
	}
	cursorRow = min(cursorRow, len(out)-1)
	if !b.writes {
		cursorRow = noCursor
	}
	if b.framed {
		out = append(out, frameBottom(v.Width, st))
		col++
	}
	if b.keys != nil {
		out = append(out, indented(b.keys, talkMargin))
	}
	return questionFrame{box: out, cursorRow: cursorRow, cursorCol: col}
}

// commandLines are those of the permission to run a command: the question, and
// the command after its sign. One that harms says what it does, and the command
// alone; one with a risk says which, and one left by a review what it said.
func commandLines(w *words.Words, asked []line, q chat.Ask) []line {
	out := slices.Clone(asked)
	out[0] = text(w.Say("shell.permission.command"), bold)
	for i := range len(lines(visible(wanted(q)))) {
		l := out[i+1].spans[0].text[2:]
		if q.Harm != "" {
			out[i+1] = line{spans: []span{{l, bold}}}
			continue
		}
		sign := span{"  ", plain}
		if i == 0 {
			sign = span{"$ ", live}
		}
		out[i+1] = line{spans: []span{sign, {l, bold}}, hang: 2}
	}
	if q.Harm != "" {
		out[0] = text(HarmWords(w, q.Harm), harmful)
	}
	switch {
	case q.Review != nil && q.Harm != "":
		out = slices.Insert(out, 1, reviewLine(w, *q.Review))
	case q.Review != nil: // in the place of the risk
		out[0] = reviewLine(w, *q.Review)
	case q.Risk == "":
	case q.Harm != "": // both are said
		out = slices.Insert(out, 1, riskLine(w, q))
	default:
		out[0] = riskLine(w, q)
	}
	return out
}
