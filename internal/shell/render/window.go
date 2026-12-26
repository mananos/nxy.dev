package render

import (
	"math"
	"slices"

	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
)

// What the person opens over a conversation is a window: the conversation, its
// box and its panel stay behind, faded. On a small screen it takes all of it. At
// the start the same is under the name.

// paneOf is the view of v that is in a frame: nil if there is none, or if a list
// has its place. A page with what it asks shares the frame with it.
func paneOf(v View) Pane {
	if v.Menu == nil {
		return v.Pane
	}
	if _, page := v.Pane.(*Page); page && (v.Menu.Kind == MenuUpdate || v.Menu.Kind == MenuSupply) {
		return v.Pane
	}
	return nil
}

// roomy reports whether a window leaves air around it on a screen.
func roomy(width, height int) bool { return width >= roomyWidth && height >= roomyHeight }

// windowed is the window of what v has open on a screen of width by height
// cells, the cell it is put at, how wide it is, where the cursor is in it and how
// many rows of its view are seen.
func windowed(v View, width, height int, noColor bool) (out []row, x, y, wide, cursorRow, cursorCol, shown int) {
	framed := height >= compactBelow
	wide = min(windowWidth, width-2*windowSide)
	pane := paneOf(v)
	draw := func(width, tall int) {
		if pane == nil {
			out, cursorRow, cursorCol = windowRows(v, width, tall, framed, noColor)
			return
		}
		out, cursorRow, cursorCol, shown = paneRows(v, width, tall, framed, true, noColor)
	}
	if roomy(width, height) {
		most := height - 2*windowAir
		// the draw that measures sees all of the memory: it would lose how far
		// its list was gone through
		memory, _ := pane.(*Memory)
		top := 0
		if memory != nil {
			top = memory.top
		}
		if draw(wide, math.MaxInt); len(out) > most { // the rest is gone through
			if memory != nil {
				memory.top = top
			}
			draw(wide, most)
		}
		return out, (width - wide) / 2, (height - len(out)) / 2, wide, cursorRow, cursorCol, shown
	}
	draw(width, height)
	return out, 0, 0, width, cursorRow, cursorCol, shown
}

// windowRows are the rows of the window of the list of v, width cells wide: all
// it says if tall is math.MaxInt, and else tall of them.
func windowRows(v View, width, tall int, framed, noColor bool) (out []row, cursorRow, cursorCol int) {
	m := *v.Menu
	around, inner := 1, width // the title, over it, and the line under it
	if framed {
		around, inner = 2, max(width-2, 0)
	}
	indent := 1
	if m.Kind == MenuModel && !m.Info {
		indent = 2
	}

	// under the entries: air, what the shell has to say and the keys
	var said []row
	for _, l := range hintLines(v) {
		for _, r := range wrap(l, max(inner-2*indent, 2), noColor) {
			said = append(said, indented(r, indent))
		}
	}
	var keys []row
	for _, r := range menuKeys(v.Words, m, max(inner-2*indent, 2), noColor) {
		keys = append(keys, indented(r, indent))
	}
	tail := slices.Concat([]row{{}}, said, keys)
	// in a very low one they give way to the search and an entry
	if over := len(tail) - max(tall-around-2, 0); over > 0 {
		tail = tail[min(over, len(tail)):]
	}

	n := math.MaxInt
	if tall != math.MaxInt {
		n = max(tall-around-len(tail), 1)
	}
	title, body, cursorRow, cursorCol, through := menuBody(v.Words, m, width, n, framed, noColor)
	if tall != math.MaxInt {
		for len(body) < n { // the keys stay at the end
			body = append(body, row{})
		}
	}
	st := edge(true, noColor)
	out = enclosed(title, append(body, tail...), width, framed, st)
	if framed {
		sidebar(out, through, width, st)
	}
	out, cursorRow = clipped(out, width, tall, cursorRow, true, noColor)
	return out, cursorRow, min(cursorCol, max(width-1, 0))
}

// paneRows are the rows of the frame of the view of v, width cells wide, in at
// most tall rows, all it says if that is math.MaxInt: what the view shows, what
// it asks under it and the keys. A window has its own ground and takes all of
// tall; else only a page takes less. It tells the rows of the view that are
// seen.
func paneRows(v View, width, tall int, framed, window, noColor bool) (out []row, cursorRow, cursorCol, shown int) {
	around, inner := 1, width
	if framed {
		around, inner = 2, max(width-2, 0)
	}
	text := max(inner-2, 2) // a space at each side
	room := math.MaxInt     // for what the view shows and what goes under it
	if tall != math.MaxInt {
		room = max(tall-around, 1)
	}
	beside := func(rows []row) []row {
		for i := range rows {
			rows[i] = indented(rows[i], 1)
		}
		return rows
	}

	var title []canvas.Cell
	var asks []row
	var keysOf func(through bool) []row
	cursorRow = noCursor
	st := edge(true, noColor) // every window has the frame of the lists
	view, width2, pad := paneOf(v), inner, 0
	switch p := view.(type) {
	case *Page:
		title, width2, pad = titleOf(p.Title, false, true, nil, noColor), text, 1
		if m := v.Menu; m != nil {
			n := math.MaxInt
			if room != math.MaxInt {
				n = max(room-2, 1) // the page keeps a row, with air under it
			}
			title, asks, _, _, _ = menuBody(v.Words, *m, width, n, framed, noColor)
		}
		// the keys that go through it are said only if there is something to
		keysOf = func(through bool) []row {
			if m := v.Menu; m != nil {
				out := menuKeys(v.Words, *m, text, noColor)
				if through && p.Foot != "" {
					out = append(out, wrapAll([]line{{spans: []span{{p.Foot, dim}}}}, text, noColor)...)
				}
				return beside(out)
			}
			said := p.Foot
			if said == "" {
				said = p.Words.Say("shell.menu.help_info")
				if through {
					said = p.Words.Say("shell.page.scroll") + " · " + said
				}
			}
			return beside(keyRows(said, text, noColor))
		}
	case *Memory:
		name := p.Words.Say("shell.box.memory")
		if project := oneLine(p.Project); project != "" {
			name += " · " + project
		}
		title = titleOf(name, false, true, nil, noColor)
		n := math.MaxInt
		if room != math.MaxInt {
			n = max(room-1, 1) // the list keeps a row
		}
		var col int
		asks, col = memoryAsks(p, inner, n, noColor)
		if col != noCursor {
			cursorRow, cursorCol = 0, col
			if framed {
				cursorCol++ // the side of the frame
			}
		}
		keysOf = func(bool) []row { return beside(p.keyRows(text, noColor)) }
	}

	var said []row
	for _, l := range hintLines(v) {
		said = append(said, beside(wrap(l, text, noColor))...)
	}
	// under is what goes under the view, apart from it by air rows, and n the
	// rows left to the view
	under := func(through bool) (out []row, air, n int) {
		var keys []row
		if keysOf != nil {
			keys = keysOf(through)
		}
		apart, between, told := []row{{}}, []row{{}}, said
		if len(asks) == 0 {
			between = nil
		}
		tail := func() []row { return slices.Concat(apart, asks, told, between, keys) }
		// in a low one the air goes first, then the keys and what the shell says
		for _, give := range []*[]row{&between, &apart, &keys, &told} {
			if len(tail()) < room {
				break
			}
			*give = nil
		}
		out, n = tail(), math.MaxInt
		if room != math.MaxInt {
			n = max(room-len(out), 0)
		}
		return out, len(apart), n
	}
	below, air, n := under(true)
	switch p := view.(type) {
	case *Page:
		if n == math.MaxInt || len(p.Rows(width2, math.MaxInt)) <= n {
			below, air, n = under(false)
		}
	case *Memory: // as tall as its longest section
		if !window || roomy(v.Width, v.Height) { // on a small screen it takes all
			n = min(n, max(p.full(width2), memoryLeast))
		}
	}
	var body []row
	for _, r := range view.Rows(width2, n) {
		body = append(body, indented(r, pad))
	}
	shown = len(body)
	if _, page := view.(*Page); n != math.MaxInt && (window || !page) {
		for len(body) < n { // what is under it stays at the end
			body = append(body, row{})
		}
	}
	if cursorRow != noCursor {
		cursorRow = 1 + len(body) + air
	}
	out = enclosed(title, append(body, below...), width, framed, st)
	if framed {
		var through scrolled
		switch p := view.(type) {
		case *Page:
			through = scrolled{rows: shown, above: p.top, below: len(p.Rows(width2, math.MaxInt)) - p.top - shown}
		case *Memory:
			through = p.through
		}
		sidebar(out, through, width, st)
	}
	out, cursorRow = clipped(out, width, tall, cursorRow, window, noColor)
	return out, cursorRow, min(cursorCol, max(width-1, 0)), shown
}

// enclosed puts body under title, in a frame if framed.
func enclosed(title []canvas.Cell, body []row, width int, framed bool, st canvas.Style) []row {
	head := row(canvas.Truncate(title, width))
	if framed {
		head = frameTop(title, nil, width, st)
		for i := range body {
			body[i] = sided(body[i], width, st)
		}
	}
	out := append([]row{head}, body...)
	if framed {
		out = append(out, frameBottom(width, st))
	}
	return out
}

// clipped leaves at most tall rows of out, with the ground of a window if it is one.
func clipped(out []row, width, tall, cursorRow int, window, noColor bool) ([]row, int) {
	if tall != math.MaxInt && len(out) > tall {
		out = out[:tall]
	}
	if cursorRow != noCursor {
		cursorRow = min(cursorRow, len(out)-1)
	}
	if window && !noColor { // it has its own ground
		for i := range out {
			out[i] = striped(out[i:i+1], canvas.Card, width)[0]
		}
	}
	return out, cursorRow
}

// faded makes the rows of a screen be seen behind what is put over them.
func faded(rows [][]canvas.Cell, noColor bool) {
	for y, r := range rows {
		out := slices.Clone(r)
		for i := range out {
			out[i].Style = out[i].Style.Faded(noColor)
		}
		rows[y] = out
	}
}

// overlaid is back with front, width cells wide, put from column x. A wide
// character cut by one of its sides leaves blanks.
func overlaid(back []canvas.Cell, front row, x, width int) []canvas.Cell {
	var out []canvas.Cell
	blanks := func(n int, st canvas.Style) {
		for range n {
			out = append(out, canvas.Cell{Text: " ", Width: 1, Style: st})
		}
	}
	at, i := 0, 0
	for ; i < len(back) && at+back[i].Width <= x; i++ {
		out, at = append(out, back[i]), at+back[i].Width
	}
	var cut canvas.Style
	if i < len(back) {
		cut = back[i].Style
	}
	blanks(x-at, cut)
	out = append(out, front...)
	blanks(width-front.width(), canvas.Style{})
	end := x + max(width, front.width())
	for ; i < len(back) && at < end; i++ {
		at += back[i].Width
		cut = back[i].Style
	}
	blanks(at-end, cut)
	return append(out, back[i:]...)
}
