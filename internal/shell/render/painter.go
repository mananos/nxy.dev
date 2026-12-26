package render

import (
	"math"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// Painter draws the screens of a conversation that goes on, and what is left of
// it in the terminal at the end. It is ready once it has Words. It is not safe
// for concurrent use.
type Painter struct {
	Words   *words.Words // of the conversation and the earlier entries
	NoColor bool         // the terminal is given no color
	// Color256: it is given those of the table of 256, not of 24 bits.
	Color256 bool

	talk  talk
	frame canvas.Frame
	// question is the one in the box, and how it is gone through
	question string
	scroll   askScroll
	// width, room and top are those of the main place on the last screen
	width, room, top int
	left             int // cells of the screen before the column
	// cols are the cells of that screen, and box those of a row of what is written
	cols, box int
}

// BoxWidth are the cells of a row of what is written: as on the last screen, or
// as on one of cols with no panel.
func (p *Painter) BoxWidth(cols int) int {
	if p.cols == cols && p.box > 0 {
		return p.box
	}
	return textWidth(alone(cols, dogFromHeight, 0).main, true)
}

// Room are the rows of the main place on the last screen.
func (p *Painter) Room() int { return p.room }

// Scroll moves the conversation n rows down, or up if negative.
func (p *Painter) Scroll(n int) { p.talk.scroll(n, p.width, p.room) }

// Scrolled reports whether the conversation is left above its end.
func (p *Painter) Scrolled() bool { return p.talk.up != nil }

// Bottom goes back to the end of the conversation, and follows it.
func (p *Painter) Bottom() { p.talk.up = nil }

// ToggleLong opens all that is long in the conversation, or folds it again.
func (p *Painter) ToggleLong() {
	p.talk.refold(func(f *folds) { f.long, f.one = !f.long, 0 }, p.width)
}

// ToggleThought opens all that the model thought, or folds it again.
func (p *Painter) ToggleThought() {
	p.talk.refold(func(f *folds) { f.thought, f.one = !f.thought, 0 }, p.width)
}

// Unfold opens item i of the conversation alone, until the next toggle.
func (p *Painter) Unfold(i int) {
	p.talk.refold(func(f *folds) { f.one = i + 1 }, p.width)
}

// ScrollAsk moves what is seen of the question in the box, rows rows and pages
// pages down, or up if negative. It reports false if all of it is seen.
func (p *Painter) ScrollAsk(rows, pages int) bool {
	if p.scroll.most == 0 {
		return false
	}
	p.scroll.top = min(max(p.scroll.top+rows+pages*p.scroll.page, 0), p.scroll.most)
	return true
}

// Reset forgets the conversation, to draw another one.
func (p *Painter) Reset() { p.talk, p.question, p.scroll = talk{}, "", askScroll{} }

// Invalidate forgets what is on the screen, for the next one to be sent whole.
func (p *Painter) Invalidate() { p.frame.Reset() }

// From leaves the first n items out of what is drawn, saying that there are
// more.
func (p *Painter) From(n int) { p.talk.from = n }

// Note takes notice of the conversation. It is to be called after every change,
// also of those that are never painted: how a turn ended is kept.
func (p *Painter) Note(c chat.Chat) {
	p.talk.words, p.talk.noColor = p.Words, p.NoColor
	p.talk.note(c)
}

// Paint returns what has to be written for a screen of v.Width by v.Height to
// show v: only the rows that changed, and "" if none did.
func (p *Painter) Paint(v View) string {
	p.Note(v.Chat)
	v.open, v.known = p.talk.open, true
	if v.Sent != "" {
		v.Chat = p.talk.expect(v.Chat, v.Sent, v.SentAt)
	}
	p.talk.now = v.Now
	_, retryable := Retryable(v.Chat)
	p.talk.offering(retryable && !v.NoRetry)
	current := ""
	if asked(v) != nil {
		current = v.Ask.ID
	}
	if p.talk.current != current { // what is drawn of a question goes by it
		p.talk.current, p.talk.cut = current, nil
	}
	if p.question != current {
		p.question, p.scroll = current, askScroll{}
	}
	if v.Find != nil {
		found := *v.Find
		all, total := p.talk.matched()
		if found.Number, found.Total = 0, total; total > 0 {
			found.Number = p.talk.find.ordinal(all)
		}
		v.Find = &found
	}
	v.top = p.scroll.top
	// the panel takes its column only if it has something to say
	_, edgeRows := margins(v.Width, v.Height)
	full, screen := v.Width, columns(v.Width, v.Height)
	start := v.Pane == nil && untouched(v.Chat)
	screen.dog = screen.dog && !start // the big one is in the main place
	v.home = homed(v)
	var sections []section
	if screen.panel > 0 && !v.home {
		sections = panelSections(v, screen.panel-panelAround, p.NoColor)
	}
	if v.paneled = len(sections) > 0; !v.paneled {
		screen = alone(full, v.Height, 0)
	}
	v.Width, v.margin = screen.main, edgeRows
	height := v.Height - 2*edgeRows
	boxed := v.Width
	if v.home {
		boxed, _ = homeColumn(v.Width)
	}
	p.cols, p.box = full, textWidth(boxed, v.Height >= compactBelow)
	foot, cursorRow, cursorCol, plate, scroll := bottom(v, p.NoColor)
	p.scroll = scroll
	// at the start a list is drawn over what is there without it, so that
	// nothing moves
	var menu []row
	if v.home && v.Menu != nil {
		menu = foot
		if len(menu) > 0 && len(menu[0]) == 0 { // without the row of air over it
			menu = menu[1:]
			if cursorRow != noCursor {
				cursorRow--
			}
		}
		bare := v
		bare.Menu = nil
		foot, _, _, plate, _ = bottom(bare, p.NoColor)
	}
	main := Pane(&p.talk)
	if start {
		covered := 0 // the rows of the main place that a list is over
		switch {
		case menu != nil:
			covered = len(menu) - len(foot)
		case v.home && v.List != nil:
			wide, _ := homeColumn(v.Width)
			above := max(plate, 0) // the rows of the foot over the box
			covered = len(listOver(v, wide, height-len(foot)+above, p.NoColor)) - above
		}
		main = home{v, &p.talk, p.NoColor, max(covered, 0)}
	} else if v.Pane != nil {
		main = v.Pane
	}
	var head []row
	if headed(v) {
		head = headerRows(v, p.NoColor)
	}
	p.talk.shown = p.talk.shown[:0] // only the conversation is marked
	rows, at, room := compose(head, main, foot, v.Width, height)
	if menu != nil { // down to the end of the screen
		clear(rows[at:])
		from := max(len(rows)-len(menu), 0)
		cut := len(menu) - (len(rows) - from) // of a screen too low for all of it
		for i, r := range menu[cut:] {
			rows[from+i] = r
		}
		if cursorRow != noCursor {
			cursorRow = max(from+cursorRow-cut, 0) - at
		}
	}
	p.width, p.room, p.top, p.left = v.Width, room, edgeRows+at-room, screen.left
	p.talk.invert(rows[at-room:at], p.width)
	p.talk.highlight(rows[at-room:at], p.width)
	if v.home && v.List != nil { // over what is there, down to the box
		wide, pad := homeColumn(v.Width)
		top := at + max(plate, 0)
		list := listOver(v, wide, top, p.NoColor)
		for i, r := range list {
			rows[top-len(list)+i] = indented(r, pad)
		}
	}
	// the empty row over the box, if there is room for it, tells what is new
	if n := p.talk.unseen(v.Width); v.Pane == nil && n > 0 && at < len(rows) && len(rows[at]) == 0 {
		said := line{spans: []span{{p.Words.Say("shell.scroll.new", "n", n), attention}}, cut: true}
		rows[at] = wrap(margined([]line{said})[0], v.Width, p.NoColor)[0]
	}
	beside := make([]row, len(rows))
	for i, r := range rows {
		beside[i] = r
	}
	if v.paneled {
		if plate >= 0 {
			plate += at
		}
		beside = leashed(beside, sections, screen, plate, at, height, v.Chat.Turn.Running, waiting(v), p.NoColor)
	}
	// the position bar goes in the margin of the column, if there is one
	if x := v.Width + 1; main == Pane(&p.talk) && screen.left+x < full {
		above, below := p.talk.around(v.Width)
		positioned(beside[at-room:at], x, above, below, p.NoColor)
	}
	out := make([][]canvas.Cell, edgeRows, edgeRows+len(beside))
	for _, r := range beside {
		out = append(out, indented(r, screen.left))
	}
	if v.Animate && !p.NoColor && (v.Chat.Turn.Running || v.Chat.Compacting) && !waiting(v) {
		leash, line := -1, -1
		if v.paneled {
			leash = screen.left + screen.main + panelGap
		}
		if plate >= 0 {
			line = edgeRows + plate
			if !v.paneled { // beside the panel it was already placed
				line += at
			}
		}
		light(out, lightPath(out, leash, line, screen.left), v.Now)
	}
	p.frame.Level = p.level()
	cursor := edgeRows + at + cursorRow
	if cursorRow == noCursor {
		cursor = -1
	}
	return p.frame.Paint(out, full, v.Height, cursor, screen.left+cursorCol)
}

// Close returns the conversation as it is left in a terminal that scrolls, from
// where it is shown, with neither the box nor what goes around it.
func (p *Painter) Close(c chat.Chat, width int) string {
	p.Note(c)
	var out strings.Builder
	for _, r := range p.talk.left(width) {
		drawn, _ := canvas.Draw(r, p.level())
		out.WriteString(drawn + "\r\n")
	}
	return out.String()
}

// level is how much color the terminal is given.
func (p *Painter) level() canvas.Level {
	switch {
	case p.NoColor:
		return canvas.NoColor
	case p.Color256:
		return canvas.Color256
	}
	return canvas.TrueColor
}

// wrapAll cuts lines in the rows of a screen.
func wrapAll(lines []line, width int, noColor bool) []row {
	var out []row
	for _, l := range lines {
		out = append(out, wrap(l, width, noColor)...)
	}
	return out
}

// talkMargin are the cells at the left of the conversation, where the bar of
// what is lit goes.
const talkMargin = 2

// margined puts the lines of the conversation after its margin. A command that
// is left to be copied stays at the start.
func margined(lines []line) []line {
	out := make([]line, len(lines))
	for i, l := range lines {
		switch {
		case l.card != nil || l.whole || len(l.spans) == 0 || strings.HasPrefix(l.spans[0].text, "▌"):
		default:
			l.spans = append([]span{{strings.Repeat(" ", talkMargin), plain}}, l.spans...)
			l.hang += talkMargin
			l.lead += talkMargin
			l.inset += talkMargin
		}
		out[i] = l
	}
	return out
}

// kept are the rows of lines that stay in the terminal.
func kept(lines []line, width int, noColor bool) []row {
	var out []row
	for _, l := range lines {
		if l.air { // the terminal that scrolls has its own room
			continue
		}
		w := width
		l.stripe = 0 // the padding of it would be wrapped by a narrower terminal
		if l.whole {
			w = math.MaxInt
		}
		out = append(out, wrap(l, w, noColor)...)
	}
	return out
}
