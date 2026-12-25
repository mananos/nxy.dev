package render

import (
	"slices"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// The box at the bottom of the screen has a plate that says whose turn it is,
// what it says there, what it holds and the keys for it.

// MenuKind is what a list is of, which the plate of the box says.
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

// plateRow is the first row of the box: the plate, lit if it is to be looked at,
// what is said there and a rule. end is the cell after what is said.
func plateRow(name string, lit bool, said []span, width int, noColor bool) (out row, end int) {
	st := canvas.Style{Bold: true}
	switch {
	case noColor:
	case lit:
		st.Fg, st.Bg = canvas.Background, canvas.Yellow
	default:
		st.Fg, st.Bg = canvas.Gold, canvas.Card
	}
	styles := theme(noColor)
	cells := canvas.Cells(" "+name+" ", st)
	if len(said) > 0 {
		cells = append(cells, canvas.Cells(" ", canvas.Style{})...)
		for _, s := range said {
			cells = append(cells, canvas.Cells(s.text, styles[s.style])...)
		}
	}
	out = canvas.Truncate(cells, width)
	end = out.width()
	if len(said) > 0 && end+2 <= width {
		out = append(out, canvas.Cells(" ", canvas.Style{})...)
	}
	return append(out, canvas.Cells(strings.Repeat("─", max(width-out.width(), 0)), styles[dim])...), end
}

// waiting reports whether a question is open: it is the person who is awaited.
func waiting(c chat.Chat) bool {
	return slices.ContainsFunc(c.Items, func(it chat.Item) bool { return it.Kind == chat.KindQuestion && it.Open })
}

// doing says what is being done now and for how long, if something is and it is
// not said apart.
func doing(v View) []span {
	c := v.Chat
	if !c.Turn.Running || c.Retry != nil || c.Compacting || waiting(c) {
		return nil
	}
	said, from := v.Words.Say("shell.status.working"), c.Turn.Began
	for i := len(c.Items) - 1; i >= c.Turn.Start && i >= 0; i-- {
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
	if c.Turn.Running || c.Retry != nil || c.Compacting || waiting(c) {
		return nil
	}
	if c.Turn.Result != chat.Done || c.Turn.Ended.IsZero() {
		return []span{{v.Words.Say("shell.box.ready"), plain}}
	}
	out := []span{{v.Words.Say("shell.box.done"), plain}}
	if ago := agoWords(v.Words, v.Now, c.Turn.Ended); ago != "" {
		out = append(out, span{"  " + ago, dim})
	}
	return out
}

// What is behind the box: at rest, and while there is work or a question.
var (
	boxGround = canvas.Card
	litGround = canvas.RGB(0x17150f)
)

// grounded fills rows to the width with what is behind the box, under the cells
// that have nothing of their own.
func grounded(rows []row, bg canvas.Color, width int, noColor bool) []row {
	if noColor {
		return rows
	}
	out := make([]row, len(rows))
	for y, r := range rows {
		r = slices.Clone(r)
		for used := r.width(); used < width; used++ {
			r = append(r, canvas.Cell{Text: " ", Width: 1})
		}
		for i := range r {
			if r[i].Style.Bg == 0 {
				r[i].Style.Bg = bg
			}
		}
		out[y] = r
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

// writeBox is the box of the message being written, in at most room rows if it
// can, of which over are taken by what is above it.
func writeBox(v View, room, over int, noColor bool) (out []row, cursorRow, cursorCol int) {
	// a low box has no ground of its own, so it goes with its sign
	input, at, col := boxRows(v.Text, v.Cursor, v.Width, noColor || v.Height < compactBelow)
	if v.Height < compactBelow {
		input, at = window(input, at, max(room-over, min(room, 3), 1))
		if said := doing(v); len(said) > 0 && room > len(input) {
			top := wrap(line{spans: said, cut: true}, v.Width, noColor)[0]
			return append([]row{top}, input...), at + 1, col
		}
		return input, at, col
	}
	input, at = window(input, at, max(room-over-2, min(room, 3), 1))
	name := v.Words.Say(plates[MenuPlain])
	keys := v.Words.Say("shell.box.keys")
	hint, ground := "shell.box.hint.next", boxGround
	if Start(v.Chat) {
		hint = "shell.box.hint.start"
	}
	if v.Chat.Turn.Running {
		keys = v.Words.Say("shell.box.keys_busy")
		hint, ground = "shell.box.hint.busy", litGround
	}
	if n := len(v.Recent); n > 0 && v.Pane == nil && Start(v.Chat) {
		keys += " · " + v.Words.Say("shell.home.keys", "n", n)
	}
	if v.Text == "" && len(input) > 0 {
		said := canvas.Cells("  "+v.Words.Say(hint), theme(noColor)[dim])
		input[0] = canvas.Truncate(append(slices.Clip(input[0]), said...), v.Width)
	}
	said := doing(v)
	if said == nil {
		said = idle(v)
	}
	head, _ := plateRow(name, v.Chat.Turn.Running, said, v.Width, noColor)
	cursorRow = at + 1
	// a row of air over and under what is written, on a tall screen
	if v.Height >= dogFromHeight && room-over >= len(input)+4 {
		input = append(append([]row{{}}, input...), row{})
		cursorRow++
	}
	out = append([]row{head}, grounded(input, ground, v.Width, noColor)...)
	if len(out) < room {
		out = append(out, keyRow(keys, v.Width, noColor))
	}
	return out, cursorRow, col
}

// questionBox is the box of the open question: all of what is asked, which is
// gone through if it does not fit, how to answer it and what is written. above
// are the rows over it, which give way to it.
func questionBox(v View, it chat.Item, above []row, room int, noColor bool) (kept, out []row, cursorRow, cursorCol int, scroll askScroll) {
	name := v.Words.Say("shell.box.waiting")
	asked := questionLines(v.Words, it)
	if q := it.Question; q.Kind == chat.AskPermission && q.Title == "bash" {
		asked = commandLines(v.Words, asked, *q)
	}
	var said []span
	if len(asked) > 0 && Width(name)+3+Width(asked[0].spans[0].text) <= v.Width {
		said, asked = asked[0].spans, asked[1:]
	}
	head, _ := plateRow(name, true, said, v.Width, noColor)
	body := wrapAll(asked, v.Width, noColor)
	options, chosen, how := askParts(v)
	pinned := wrapAll(options, v.Width, noColor)
	// too many options to be kept in view are gone through with the text, and
	// only the one chosen stays in view
	if len(pinned) > max(room-3, 0) {
		body, pinned = append(body, pinned...), nil
		if chosen >= 0 {
			pinned = wrap(options[chosen], v.Width, noColor)[:1]
		}
	}
	typed, cursor := v.Text, v.Cursor
	if writing(v) {
		typed, cursor = v.Ask.Text, v.Ask.Cursor
	}
	// what gives way, in this order: how to answer, and what is written
	var foot []row
	if how != nil {
		foot = wrapAll([]line{*how}, v.Width, noColor)
	}
	if 1+min(len(body), 3)+len(pinned)+len(foot)+1 > room {
		foot = nil
	}
	input, at, col := boxRows(typed, cursor, v.Width, noColor || v.Height < compactBelow)
	need := min(len(body), 2)
	input, at = window(input, at, max(room-len(above)-1-len(pinned)-len(foot)-need, min(room-len(pinned)-2, 2), 1))
	if typed == "" && !writing(v) && room < len(pinned)+3 {
		input, at, col = nil, 0, 0
	}

	free := room - len(above) - 1 - len(pinned) - len(foot) - len(input)
	if short := min(len(body), 3) - free; short > 0 {
		drop := min(short, len(above))
		above, free = above[drop:], free+drop
	}
	// what is left over is air: before the options, and around it all
	var gap, top, under []row
	if spare := free - len(body); v.Height >= compactBelow {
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
			cut = append(cut, wrap(line{spans: []span{{more, attention}}, cut: true}, v.Width, noColor)[0])
		}
		body = cut
	}
	rest := slices.Concat(top, body, gap, pinned, foot)
	cursorRow = 1 + len(rest) + at
	rest = append(append(rest, input...), under...)
	out = append([]row{head}, grounded(rest, litGround, v.Width, noColor)...)
	if len(out) > room {
		out = out[:max(room, 1)]
	}
	return above, out, min(cursorRow, len(out)-1), col, scroll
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
