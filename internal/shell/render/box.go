package render

import (
	"math"
	"slices"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
)

// The box at the bottom of the screen is framed, with whose turn it is and what
// it says on the line, what it holds inside and the keys for it under it.

// MenuKind is what a list is of.
type MenuKind int

const (
	MenuPlain MenuKind = iota
	MenuModel
	MenuSessions
	MenuLogin
	MenuUpdate
	MenuSupply
	MenuMode
)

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

// keyRows are the keys of said in rows of at most width cells: what has no room
// on a row goes on in the next one.
func keyRows(said string, width int, noColor bool) []row {
	var keys []string
	for _, k := range strings.Split(said, " · ") {
		if n := len(keys) - 1; n >= 0 && keyRow(keys[n]+" · "+k, math.MaxInt, noColor).width() <= width {
			keys[n] += " · " + k
			continue
		}
		keys = append(keys, k)
	}
	var out []row
	for _, k := range keys {
		out = append(out, keyRow(k, width, noColor))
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

// unseen reports whether there are images that the model in use does not see.
func unseen(v View) bool { return len(v.Images) > 0 && v.Images[0].Unseen }

// imageKeys are the keys under a box with images, which name the one that pastes
// in that terminal.
func imageKeys(v View) string {
	if v.Images[0].CtrlVTaken {
		return v.Words.Say("shell.box.keys_image_alt")
	}
	return v.Words.Say("shell.box.keys_image")
}

// boxKeys are the keys under the box of messages, and the key of what it says
// while it is empty.
func boxKeys(v View) (keys, hint string) {
	keys = v.Words.Say("shell.box.keys")
	if len(v.Images) > 0 {
		keys = imageKeys(v)
	}
	hint = "shell.box.hint.next"
	if Start(v.Chat) {
		hint = "shell.box.hint.start"
	}
	if _, ok := Retryable(v.Chat); ok && !v.NoRetry {
		keys = v.Words.Say("shell.box.keys_failed")
	}
	if unseen(v) {
		keys = v.Words.Say("shell.box.keys_blind")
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
	if v.Editing != NotEditing {
		keys = v.Words.Say("shell.box.keys_edit")
	}
	if v.List != nil {
		keys = v.Words.Say("shell.list.keys")
	}
	return keys, hint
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
	input, at, col := boxRows(v.Text, v.Cursor, textWidth(v.Width, framed), noColor || !framed, tagMarks(v, noColor)...)
	if !framed {
		var images []row // in a low window they take one row
		if len(v.Images) > 0 && room > 1 {
			images = []row{imagesRow(v, v.Width, noColor)}
		}
		input, at = capped(v, input, at, max(max(room-over, min(room, 3))-len(images), 1), v.Width, noColor)
		input, at = append(images, input...), at+len(images)
		if said := doing(v); len(said) > 0 && room > len(input) {
			top := wrap(line{spans: said, cut: true}, v.Width, noColor)[0]
			if task := boxTask(v, v.Width, said[1:]); task != nil {
				top = wrap(line{spans: append(task, said[1:]...), cut: true}, v.Width, noColor)[0]
			}
			return append([]row{top}, input...), at + 1, col
		}
		return input, at, col
	}
	inner := max(v.Width-2, 1)
	most := max(room-over-3, min(room-2, 3), 1)
	images := boxImages(v, inner, most, noColor)
	input, at = capped(v, input, at, max(most-len(images), 1), inner, noColor)
	keys, hint := boxKeys(v)
	if v.Text == "" && len(input) > 0 {
		said := canvas.Cells("  "+v.Words.Say(hint), theme(noColor)[dim])
		input[0] = canvas.Truncate(append(slices.Clip(input[0]), said...), inner)
	}
	// what it does is on the line, and for how long at its end
	said, took := doing(v), []canvas.Cell(nil)
	if len(said) > 0 {
		rest := said[1:]
		if len(rest) > 0 {
			took = canvas.Cells(strings.TrimSpace(rest[0].text), theme(noColor)[dim])
		}
		// beside the name, the corners and the end of the line
		if task := boxTask(v, v.Width-Width(v.Words.Say("shell.box.nxy"))-11, rest); task != nil {
			said = task
		} else {
			said = said[:1]
		}
	}
	if said == nil {
		said = idle(v)
	}
	st := edge(false, noColor)
	title := titleOf(v.Words.Say("shell.box.nxy"), v.Chat.Turn.Running || v.Chat.Compacting, false, said, noColor)
	if v.home {
		title, took = homeTitle(v, noColor)
	}
	out = []row{frameTop(title, took, v.Width, st)}
	for _, r := range append(images, input...) {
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
	return out, at + 1 + len(images), col + 1 + pad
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
