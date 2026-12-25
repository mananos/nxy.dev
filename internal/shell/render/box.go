package render

import (
	"slices"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// The box at the bottom of the screen is framed, with whose turn it is and what
// it says on the line, what it holds inside and the keys for it under it.

// MenuKind is what a list is of, which the title of the box says.
type MenuKind int

const (
	MenuPlain MenuKind = iota
	MenuModel
	MenuSessions
	MenuLogin
	MenuUpdate
	MenuSupply
)

var plates = map[MenuKind]string{
	MenuPlain:    "shell.box.nxy",
	MenuModel:    "shell.box.model",
	MenuSessions: "shell.box.sessions",
	MenuLogin:    "shell.box.login",
	MenuUpdate:   "shell.box.update",
	MenuSupply:   "shell.box.supply",
}

// compactBelow are the rows of a screen under which the box of messages is only
// what is written: the conversation needs the rest.
const compactBelow = 10

// askScroll is how the text of a question that does not fit whole is gone
// through.
type askScroll struct {
	top  int // the first of its rows that is shown
	most int // the last that top can be: 0 if all of it is seen
	page int // the rows a page moves
}

// titleOf is what a frame says on its line: the name, lit if something goes on
// and yellow if the person is awaited, and what is said of it.
func titleOf(name string, lit, waits bool, said []span, noColor bool) []canvas.Cell {
	st := canvas.Style{Bold: lit || waits}
	switch {
	case noColor:
	case waits:
		st.Fg = canvas.Yellow
	case lit:
		st.Fg = canvas.Text
	default:
		st.Fg = canvas.Secondary
	}
	styles := theme(noColor)
	cells := canvas.Cells(name, st)
	if len(said) > 0 {
		cells = append(cells, canvas.Cells("  ", canvas.Style{})...)
		for _, s := range said {
			cells = append(cells, canvas.Cells(s.text, styles[s.style])...)
		}
	}
	return cells
}

// waiting reports whether a question is open: it is the person who is awaited.
func waiting(v View) bool {
	if v.known {
		return len(v.open) > 0
	}
	return slices.ContainsFunc(v.Chat.Items, func(it chat.Item) bool { return it.Kind == chat.KindQuestion && it.Open })
}

// doing says what is being done now and for how long, if something is and it is
// not said apart.
func doing(v View) []span {
	c := v.Chat
	if !c.Turn.Running && !c.Compacting || c.Retry != nil || waiting(v) {
		return nil
	}
	said, from := v.Words.Say("shell.status.working"), c.Turn.Began
	if c.Compacting {
		said, from = v.Words.Say("shell.status.compacting"), v.SummingSince
	}
	for i := len(c.Items) - 1; !c.Compacting && i >= c.Turn.Start && i >= 0; i-- {
		if c.Items[i].Kind != chat.KindTool {
			continue
		}
		if t := stepOf(c, i); t.running() {
			what := summary(t.Input)
			head := oneLine(t.Tool)
			if verb, ok := verbs[t.Action]; ok {
				head, what = v.Words.Say(verb.present), t.what()
			}
			said, from = strings.TrimSpace(head+" "+what), t.began()
			break
		}
	}
	out := []span{{said, bold}}
	if !from.IsZero() && !v.Now.IsZero() {
		out = append(out, span{"  " + elapsed(v.Words, v.Now.Sub(from), true), dim})
	}
	return out
}

// idle says how the box stands when nothing goes on.
func idle(v View) []span {
	c := v.Chat
	if c.Turn.Running || c.Retry != nil || c.Compacting || waiting(v) {
		return nil
	}
	key := "shell.box.done"
	switch {
	case c.Turn.Result == chat.Failed:
		key = "shell.box.failed"
	case c.Turn.Result != chat.Done || c.Turn.Ended.IsZero():
		return []span{{v.Words.Say("shell.box.ready"), plain}}
	}
	out := []span{{v.Words.Say(key), plain}}
	if ago := agoWords(v.Words, v.Now, c.Turn.Ended); ago != "" {
		out = append(out, span{"  " + ago, dim})
	}
	return out
}

// keyRow is a row of keys and what each does, told apart by " · " in said; a key
// ends at a tab, or at the first space.
func keyRow(said string, width int, noColor bool) row {
	look := looks(noColor)
	key := look(canvas.Text, 0, false)
	action := look(canvas.Faint, 0, false)
	action.Dim = noColor
	draw := func(apart string, bare int) (out row) {
		for i, part := range strings.Split(said, " · ") {
			if i > 0 {
				out = append(out, canvas.Cells(apart, canvas.Style{})...)
			}
			name, does, found := strings.Cut(part, "\t")
			if !found {
				name, does, _ = strings.Cut(part, " ")
			}
			out = append(out, canvas.Cells(name, key)...)
			if does != "" && i >= bare {
				out = append(out, canvas.Cells(" "+does, action)...)
			}
		}
		return out
	}
	out := draw("    ", 0)
	// without room for all of it the keys come closer, and then the first ones,
	// which are the arrows, go without saying what they do
	for bare := 0; out.width() > width && bare < 3; bare++ {
		out = draw("  ", bare)
	}
	return canvas.Truncate(out, width)
}

// window are at most `most` rows of the box of what is written, around the one
// of the cursor, and where the cursor is in them.
func window(box []row, at, most int) ([]row, int) {
	if len(box) <= most {
		return box, at
	}
	from := min(max(at-most+1, 0), len(box)-most)
	return box[from : from+most], at - from
}

// The box takes up to a part of the height of the screen, and never under these
// rows.
const (
	boxPercent = 30
	boxLeast   = 5
)

// capped are the rows of what is written that are shown, at most avail of them,
// and where the cursor is in them. When some are left out, a last one, of at most
// width cells, says how many.
func capped(v View, box []row, at, avail, width int, noColor bool) ([]row, int) {
	most := max(v.Height*boxPercent/100, boxLeast)
	if len(box) <= min(most, avail) {
		return box, at
	}
	if avail < 2 {
		return window(box, at, avail)
	}
	shown, in := window(box, at, min(most, avail-1))
	above := at - in
	said := v.Words.Say("shell.box.hidden", "above", above, "below", len(box)-above-len(shown))
	note := wrap(line{spans: []span{{"  ", plain}, {said, dim}}, cut: true}, width, noColor)[0]
	return append(slices.Clip(shown), note), in
}

// writeBox is the box of the message being written, in at most room rows if it
// can, of which over are taken by what is above it.
func writeBox(v View, room, over int, noColor bool) (out []row, cursorRow, cursorCol int) {
	framed := v.Height >= compactBelow
	pad := 0 // at the start the box is narrower, in the middle
	if v.home {
		v.Width, pad = homeColumn(v.Width)
	}
	// a low box has no frame, so it goes with its sign
	input, at, col := boxRows(v.Text, v.Cursor, textWidth(v.Width, framed), noColor || !framed)
	if !framed {
		input, at = capped(v, input, at, max(room-over, min(room, 3), 1), v.Width, noColor)
		if said := doing(v); len(said) > 0 && room > len(input) {
			top := wrap(line{spans: said, cut: true}, v.Width, noColor)[0]
			return append([]row{top}, input...), at + 1, col
		}
		return input, at, col
	}
	inner := max(v.Width-2, 1)
	input, at = capped(v, input, at, max(room-over-3, min(room-2, 3), 1), inner, noColor)
	keys := v.Words.Say("shell.box.keys")
	hint := "shell.box.hint.next"
	if Start(v.Chat) {
		hint = "shell.box.hint.start"
	}
	if _, ok := Retryable(v.Chat); ok && !v.NoRetry {
		keys = v.Words.Say("shell.box.keys_failed")
	}
	switch {
	case v.Chat.Turn.Running:
		keys = v.Words.Say("shell.box.keys_busy")
		hint = "shell.box.hint.busy"
	case v.Chat.Compacting: // what is written waits for it
		keys = v.Words.Say("shell.box.keys_summing")
	}
	if v.home {
		keys = homeKeys(v)
	}
	if v.List != nil {
		keys = v.Words.Say("shell.list.keys")
	}
	if v.Text == "" && len(input) > 0 {
		said := canvas.Cells("  "+v.Words.Say(hint), theme(noColor)[dim])
		input[0] = canvas.Truncate(append(slices.Clip(input[0]), said...), inner)
	}
	// what it does is on the line, and for how long at its end
	said, took := doing(v), []canvas.Cell(nil)
	if len(said) > 1 {
		took = canvas.Cells(strings.TrimSpace(said[1].text), theme(noColor)[dim])
		said = said[:1]
	}
	if said == nil {
		said = idle(v)
	}
	st := edge(false, noColor)
	title := titleOf(v.Words.Say(plates[MenuPlain]), v.Chat.Turn.Running || v.Chat.Compacting, false, said, noColor)
	if v.home {
		title, took = homeTitle(v, noColor)
	}
	out = []row{frameTop(title, took, v.Width, st)}
	for _, r := range input {
		out = append(out, sided(r, v.Width, st))
	}
	out = append(out, frameBottom(v.Width, st))
	if len(out) < room {
		under := keyRow(keys, max(v.Width-talkMargin, 1), noColor)
		at := talkMargin
		if v.home {
			at = max(v.Width-under.width(), 0) / 2
		}
		out = append(out, indented(under, at))
	}
	if pad > 0 {
		for i := range out {
			out[i] = indented(out[i], pad)
		}
	}
	return out, at + 1, col + 1 + pad
}

// questionBox is the box of the open question: all of what is asked, which is
// gone through if it does not fit, how to answer it and what is written. above
// are the rows over it, which give way to it.
func questionBox(v View, it chat.Item, above []row, room int, noColor bool) (kept, out []row, cursorRow, cursorCol int, scroll askScroll) {
	framed := v.Height >= compactBelow
	// inside the frame what is asked has a space on each side
	wide, pad := v.Width, 0
	if framed {
		wide, pad = max(v.Width-6, 2), talkMargin
		room = max(room-1, 1) // the line under it
	}
	permission := it.Question.Kind == chat.AskPermission
	name := v.Words.Say("shell.box.waiting")
	asked := questionLines(v.Words, it)
	if q := it.Question; permission {
		name = v.Words.Say("shell.box.permission")
		if q.Title == "bash" {
			asked = commandLines(v.Words, asked, *q)
		}
	}
	var said []span
	if n := counted(v); n != "" {
		said = []span{{n, dim}}
	}
	// what another question asks goes on the line of the box if it fits there; a
	// permission says it inside
	if !permission && len(asked) > 0 {
		used := Width(name) + 2 + Width(asked[0].spans[0].text)
		for _, s := range said {
			used += Width(s.text) + 2
		}
		if used <= v.Width-6 {
			if said != nil {
				said = append(said, span{"  ", plain})
			}
			said, asked = append(said, asked[0].spans...), asked[1:]
		}
	}
	st := edge(true, noColor)
	title := titleOf(name, false, true, said, noColor)
	head := row(canvas.Truncate(title, v.Width))
	if framed {
		head = frameTop(title, nil, v.Width, st)
	}
	body := wrapAll(asked, wide, noColor)
	options, chosen, how := askParts(v)
	// the row of a no that is chosen is where its reason is written
	reasoning := why(v)
	var reason []row
	reasonAt, reasonCol := 0, 0
	if reasoning {
		options, chosen = options[:len(options)-1], -1
	}
	pinned := wrapAll(options, wide, noColor)
	if reasoning {
		reason, reasonAt, reasonCol = reasonRows(v, wide, noColor)
		reason, reasonAt = window(reason, reasonAt, max(min(v.Height*boxPercent/100, room-3-len(pinned)), 1))
		reasonAt += len(pinned)
		pinned = append(pinned, reason...)
	}
	// the keys of a permission go under the box, as those of the others
	var keys row
	if framed && permission && !v.Ask.Message && room >= len(pinned)+5 {
		keys = keyRow(askKeys(v), max(v.Width-talkMargin, 1), noColor)
		room--
	}
	// too many options to be kept in view are gone through with the text, and
	// only the one chosen stays in view
	if len(pinned) > max(room-3, 0) {
		if reasoning { // the row of the cursor stays
			body = append(body, pinned[:reasonAt]...)
			pinned, reasonAt = pinned[reasonAt:reasonAt+1], 0
		} else {
			body, pinned = append(body, pinned...), nil
		}
		if chosen >= 0 {
			pinned = wrap(options[chosen], wide, noColor)[:1]
		}
	}
	typed, cursor := v.Text, v.Cursor
	if writing(v) {
		typed, cursor = v.Ask.Text, v.Ask.Cursor
	}
	// what gives way, in this order: how to answer, and what is written
	var foot []row
	if permission && !framed && !v.Ask.Message {
		foot = []row{keyRow(askKeys(v), wide, noColor)}
	}
	if how != nil {
		foot = wrapAll([]line{*how}, wide, noColor)
	}
	if 1+min(len(body), 3)+len(pinned)+len(foot)+1 > room {
		foot = nil
	}
	input, at, col := boxRows(typed, cursor, textWidth(v.Width, framed), noColor || !framed)
	need := min(len(body), 2)
	input, at = capped(v, input, at, max(room-len(above)-1-len(pinned)-len(foot)-need, min(room-len(pinned)-2, 2), 1), wide+pad, noColor)
	// the cursor is on the reason: what was written of a message waits out of sight
	if reasoning || typed == "" && !writing(v) && room < len(pinned)+3 {
		input, at, col = nil, 0, 0
	}

	free := room - len(above) - 1 - len(pinned) - len(foot) - len(input)
	if short := min(len(body), 3) - free; short > 0 {
		drop := min(short, len(above))
		above, free = above[drop:], free+drop
	}
	// what is left over is air: before the options, and around it all
	var gap, top, under []row
	if spare := free - len(body); framed {
		if spare >= 1 && len(pinned) > 0 {
			gap = []row{{}}
		}
		if spare >= 3 && v.Height >= dogFromHeight {
			top, under = []row{{}}, []row{{}}
		}
	}
	if len(body) > free {
		shown := max(free-1, 1)
		scroll.most, scroll.page = len(body)-shown, max(shown-1, 1)
		scroll.top = min(max(v.top, 0), scroll.most)
		cut := slices.Clip(body[scroll.top : scroll.top+shown])
		if free >= 2 { // saying there is more gives way to what is asked
			more := v.Words.Say("shell.box.more", "above", scroll.top, "below", scroll.most-scroll.top)
			cut = append(cut, wrap(line{spans: []span{{more, attention}}, cut: true}, wide, noColor)[0])
		}
		body = cut
	}
	var rest []row
	before := len(top) + len(body) + len(gap)
	for _, r := range slices.Concat(top, body, gap, pinned, foot) {
		rest = append(rest, indented(r, pad))
	}
	cursorRow = 1 + len(rest) + at
	if reasoning {
		cursorRow, col = 1+before+reasonAt, pad+reasonCol
	}
	rest = append(append(rest, input...), under...)
	out = []row{head}
	for _, r := range rest {
		if framed {
			r = sided(r, v.Width, st)
		}
		out = append(out, r)
	}
	if len(out) > room {
		out = out[:max(room, 1)]
	}
	cursorRow = min(cursorRow, len(out)-1)
	if framed {
		out = append(out, frameBottom(v.Width, st))
		col++
	}
	if keys != nil {
		out = append(out, indented(keys, talkMargin))
	}
	return above, out, cursorRow, col, scroll
}

// commandLines are those of the permission to run a command: the question, and
// the command after its sign.
func commandLines(w *words.Words, asked []line, q chat.Ask) []line {
	out := slices.Clone(asked)
	out[0] = text(w.Say("shell.permission.command"), bold)
	for i := range len(lines(visible(wanted(q)))) {
		l := out[i+1].spans[0].text[2:]
		sign := span{"  ", plain}
		if i == 0 {
			sign = span{"$ ", live}
		}
		out[i+1] = line{spans: []span{sign, {l, bold}}, hang: 2}
	}
	return out
}

// findBox is the box of the search, in at most room rows if it can: what is
// written, on the row of the cursor, how many were found and the keys for it.
func findBox(v View, room int, noColor bool) (out []row, cursorRow, cursorCol int) {
	framed := v.Height >= compactBelow
	pad := 0
	if v.home {
		v.Width, pad = homeColumn(v.Width)
	}
	f := *v.Find
	input, at, col := boxRows(f.Text, f.Cursor, textWidth(v.Width, framed), noColor || !framed)
	input, _ = window(input, at, 1)
	var said []span
	switch {
	case f.Text == "":
	case f.Total == 0:
		said = []span{{v.Words.Say("shell.find.none"), attention}}
	default:
		said = []span{{v.Words.Say("shell.find.at", "number", f.Number, "total", f.Total), plain}}
	}
	name := v.Words.Say("shell.box.find")
	if !framed {
		if len(said) > 0 && room > 1 {
			top := wrap(line{spans: said, cut: true}, v.Width, noColor)[0]
			return append([]row{top}, input...), 1, col
		}
		return input, 0, col
	}
	st := edge(false, noColor)
	out = []row{frameTop(titleOf(name, true, false, said, noColor), nil, v.Width, st),
		sided(input[0], v.Width, st), frameBottom(v.Width, st)}
	if len(out) < room {
		keys := keyRow(v.Words.Say("shell.find.keys"), max(v.Width-talkMargin, 1), noColor)
		out = append(out, indented(keys, talkMargin))
	}
	if pad > 0 {
		for i := range out {
			out[i] = indented(out[i], pad)
		}
	}
	return out, 1, col + 1 + pad
}
