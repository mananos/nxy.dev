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
	pane := paneOf(v)
	most := windowWidth
	if _, settings := pane.(*Settings); settings {
		most = settingsWidth
	}
	wide = min(most, width-2*windowSide)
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
		kept := keptTop(pane)
		if draw(wide, math.MaxInt); len(out) > most { // the rest is gone through
			kept()
			draw(wide, most)
		}
		return out, (width - wide) / 2, (height - len(out)) / 2, wide, cursorRow, cursorCol, shown
	}
	draw(width, height)
	return out, 0, 0, width, cursorRow, cursorCol, shown
}

// keptTop remembers how far the list of a view was gone through, and gives what
// puts it back.
func keptTop(pane Pane) func() {
	switch p := pane.(type) {
	case *Memory:
		top := p.top
		return func() { p.top = top }
	case *Settings:
		top := p.top
		return func() { p.top = top }
	}
	return func() {}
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
	if m.airy() {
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
	room := math.MaxInt // for what the view shows and what goes under it
	if tall != math.MaxInt {
		room = max(tall-around, 1)
	}
	view := paneOf(v)
	chrome := chromeOf(v, view, width, inner, room, framed, noColor)
	under := sharedRows(v, view, chrome, max(inner-2, 2), room, window, noColor)

	var body []row
	for _, r := range view.Rows(chrome.width, under.left) {
		body = append(body, indented(r, chrome.pad))
	}
	shown = len(body)
	if _, page := view.(*Page); under.left != math.MaxInt && (window || !page) {
		for len(body) < under.left { // what is under it stays at the end
			body = append(body, row{})
		}
	}
	cursorRow = noCursor
	if chrome.typing {
		cursorRow, cursorCol = 1+len(body)+under.air, chrome.cursorCol
		if chrome.atTop {
			cursorRow = 1
		}
	}
	st := edge(true, noColor) // every window has the frame of the lists
	out = enclosed(chrome.title, append(body, under.rows...), width, framed, st)
	if framed {
		sidebar(out, paneThrough(view, chrome.width, shown), width, st)
	}
	out, cursorRow = clipped(out, width, tall, cursorRow, window, noColor)
	return out, cursorRow, min(cursorCol, max(width-1, 0)), shown
}

// paneChrome is what goes around the rows of a view: its title, what it asks
// under them and its keys.
type paneChrome struct {
	title []canvas.Cell
	asks  []row
	// keys are the rows of the keys; through tells that the view is not all seen
	keys       func(through bool) []row
	width, pad int // the cells of the rows of the view and those before them
	// typing: what it asks has the cursor, in the column cursorCol; atTop, it is
	// the first row of the view that has it
	typing, atTop bool
	cursorCol     int
}

// chromeOf is what goes around view in a frame of width cells, inner of them
// inside it, with room rows for the view and what is under it.
func chromeOf(v View, view Pane, width, inner, room int, framed, noColor bool) paneChrome {
	switch p := view.(type) {
	case *Page:
		return pageChrome(v, p, width, inner, room, framed, noColor)
	case *Memory:
		return memoryChrome(p, inner, room, framed, noColor)
	case *Settings:
		return settingsChrome(p, inner, framed, noColor)
	}
	return paneChrome{width: inner}
}

// pageChrome is what goes around a page, which may have a list under it.
func pageChrome(v View, p *Page, width, inner, room int, framed, noColor bool) paneChrome {
	text := max(inner-2, 2) // a space at each side
	out := paneChrome{title: titleOf(p.Title, false, true, nil, noColor), width: text, pad: 1}
	if m := v.Menu; m != nil {
		n := math.MaxInt
		if room != math.MaxInt {
			n = max(room-2, 1) // the page keeps a row, with air under it
		}
		out.title, out.asks, _, _, _ = menuBody(v.Words, *m, width, n, framed, noColor)
	}
	// the keys that go through it are said only if there is something to
	out.keys = func(through bool) []row {
		if m := v.Menu; m != nil {
			keys := menuKeys(v.Words, *m, text, noColor)
			if through && p.Foot != "" {
				keys = append(keys, wrapAll([]line{{spans: []span{{p.Foot, dim}}}}, text, noColor)...)
			}
			return beside(keys)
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
	return out
}

// memoryChrome is what goes around the memory.
func memoryChrome(p *Memory, inner, room int, framed, noColor bool) paneChrome {
	name := p.Words.Say("shell.box.memory")
	if project := oneLine(p.Project); project != "" {
		name += " · " + project
	}
	out := paneChrome{title: titleOf(name, false, true, nil, noColor), width: inner}
	n := math.MaxInt
	if room != math.MaxInt {
		n = max(room-1, 1) // the list keeps a row
	}
	asks, col := memoryAsks(p, inner, n, noColor)
	out.asks = asks
	if col != noCursor {
		out.typing, out.cursorCol = true, col
		if framed {
			out.cursorCol++ // the side of the frame
		}
	}
	out.keys = func(bool) []row { return beside(p.keyRows(max(inner-2, 2), noColor)) }
	return out
}

// beside puts a space before each of rows.
func beside(rows []row) []row {
	for i := range rows {
		rows[i] = indented(rows[i], 1)
	}
	return rows
}

// underPane is what goes under a view: its rows, apart from it by air rows, and
// the rows left to the view.
type underPane struct {
	rows      []row
	air, left int
}

// sharedRows parts room rows between view and what goes under it, where what
// the shell says takes text cells.
func sharedRows(v View, view Pane, chrome paneChrome, text, room int, window, noColor bool) underPane {
	var said []row
	for _, l := range hintLines(v) {
		said = append(said, beside(wrap(l, text, noColor))...)
	}
	out := underRows(chrome, said, true, room)
	switch p := view.(type) {
	case *Page:
		if out.left == math.MaxInt || len(p.Rows(chrome.width, math.MaxInt)) <= out.left {
			out = underRows(chrome, said, false, room)
		}
	case *Memory: // as tall as its longest section
		if !window || roomy(v.Width, v.Height) { // on a small screen it takes all
			out.left = min(out.left, max(p.full(chrome.width), memoryLeast))
		}
	case *Settings: // as tall as all of them
		if !window || roomy(v.Width, v.Height) {
			out.left = min(out.left, max(p.full(chrome.width), memoryLeast))
		}
	}
	return out
}

// underRows puts under a view what it asks, what the shell says and the keys, of
// room rows.
func underRows(chrome paneChrome, said []row, through bool, room int) underPane {
	var keys []row
	if chrome.keys != nil {
		keys = chrome.keys(through)
	}
	apart, between, told := []row{{}}, []row{{}}, said
	if len(chrome.asks) == 0 {
		between = nil
	}
	tail := func() []row { return slices.Concat(apart, chrome.asks, told, between, keys) }
	// in a low one the air goes first, then the keys and what the shell says
	for _, give := range []*[]row{&between, &apart, &keys, &told} {
		if len(tail()) < room {
			break
		}
		*give = nil
	}
	out := underPane{rows: tail(), air: len(apart), left: math.MaxInt}
	if room != math.MaxInt {
		out.left = max(room-len(out.rows), 0)
	}
	return out
}

// paneThrough is what of view is not seen, with shown of its rows of width cells.
func paneThrough(view Pane, width, shown int) scrolled {
	switch p := view.(type) {
	case *Page:
		return scrolled{rows: shown, above: p.top, below: len(p.Rows(width, math.MaxInt)) - p.top - shown}
	case *Memory:
		return p.through
	case *Settings:
		return p.through
	}
	return scrolled{}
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
