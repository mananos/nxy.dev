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
	// windowed: a window is over the conversation on the last screen
	windowed bool
}

// BoxWidth are the cells of a row of what is written: as on the last screen, or
// as on one of cols with no panel.
func (p *Painter) BoxWidth(cols int) int {
	if p.cols == cols && p.box > 0 {
		return p.box
	}
	return textWidth(alone(cols, tallFrom, 0).main, true)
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
	// the steps go in this order: each one keeps what the next ones go by
	v = p.takeView(v)
	s := p.measure(v)
	b := p.composed(s)
	beside := p.besides(s, b)
	out := make([][]canvas.Cell, s.v.margin, s.v.margin+len(beside))
	for _, r := range beside {
		out = append(out, indented(r, s.screen.left))
	}
	p.lit(out, s, b)
	p.frame.Level = p.level()
	cursor := s.v.margin + b.at + b.foot.cursorRow
	if b.foot.cursorRow == noCursor {
		cursor = -1
	}
	cursorX, shown := s.screen.left+b.foot.cursorCol, b.foot.shown
	if p.windowed {
		out, cursor, cursorX, shown = p.withWindow(out, s)
	}
	return p.send(out, s, cursor, cursorX, shown)
}

// takeView takes note of the conversation and the question of v, and returns it
// with what the painter knows of them.
func (p *Painter) takeView(v View) View {
	p.Note(v.Chat)
	v.open, v.known = p.talk.open, true
	if v.Sent.Text != "" {
		v.Chat = p.talk.expect(v.Chat, v.Sent)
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
	return v
}

// screenPlan is how a view takes the screen of a terminal.
type screenPlan struct {
	v View // as it goes in the main place, under the margin
	// over is it as a window over the conversation is given it
	over         View
	screen       sides
	sections     []section // of the panel, none if there is no panel
	start        bool      // the conversation has not started
	full, height int       // cells of the terminal, and rows between the margins
}

// measure shares the screen between the main place and the panel.
func (p *Painter) measure(v View) screenPlan {
	// the panel takes its column only if it has something to say
	_, edgeRows := margins(v.Width, v.Height)
	s := screenPlan{full: v.Width, screen: columns(v.Width, v.Height), start: untouched(v.Chat)}
	v.home = homed(v)
	// a question takes the keys, and is seen below
	if asked(v) != nil {
		v.Menu, v.Pane = nil, nil
	}
	// a list or another view over a conversation is a window: what is behind is
	// painted as if it were not there, and what the shell has to say is said in it
	s.over = v
	p.windowed = (v.Menu != nil || v.Pane != nil) && !v.home
	if p.windowed {
		v.Menu, v.Pane, v.Hint = nil, nil, ""
		p.talk.mark = nil
	}
	if s.screen.panel > 0 && !v.home {
		s.sections = panelSections(v, s.screen.panel-panelAround, p.NoColor)
	}
	if v.paneled = len(s.sections) > 0; !v.paneled {
		s.screen = alone(s.full, v.Height, 0)
	}
	v.Width, v.margin = s.screen.main, edgeRows
	s.height = v.Height - 2*edgeRows
	boxed := v.Width
	if v.home {
		boxed, _ = homeColumn(v.Width)
	}
	p.cols, p.box = s.full, textWidth(boxed, v.Height >= compactBelow)
	s.v = v
	return s
}

// mainRows are the rows of the main place, with what goes below it.
type mainRows struct {
	foot bottomRows
	main Pane
	rows [][]canvas.Cell
	// at is the row where what is below starts, and room the rows over it
	at, room int
}

// composed puts together the header, the conversation and what goes below it.
func (p *Painter) composed(s screenPlan) mainRows {
	v := s.v
	b := mainRows{foot: bottom(v, p.NoColor), main: Pane(&p.talk)}
	p.scroll = b.foot.scroll
	if s.start {
		b.main = home{v, &p.talk, p.NoColor}
	}
	var head []row
	if headed(v) {
		head = headerRows(v, p.NoColor)
	}
	p.talk.shown = p.talk.shown[:0] // only the conversation is marked
	rows, at, room := compose(head, b.main, b.foot.rows, v.Width, s.height)
	p.width, p.room, p.top, p.left = v.Width, room, v.margin+at-room, s.screen.left
	p.talk.invert(rows[at-room:at], p.width)
	p.talk.highlight(rows[at-room:at], p.width)
	// the empty row over the box, if there is room for it, tells what is new
	if n := p.talk.unseen(v.Width); n > 0 && at < len(rows) && len(rows[at]) == 0 {
		said := line{spans: []span{{p.Words.Say("shell.scroll.new", "n", n), attention}}, cut: true}
		rows[at] = wrap(margined([]line{said})[0], v.Width, p.NoColor)[0]
	}
	b.rows, b.at, b.room = rows, at, room
	return b
}

// besides puts the panel and the position bar beside the main place.
func (p *Painter) besides(s screenPlan, b mainRows) []row {
	v := s.v
	beside := make([]row, len(b.rows))
	for i, r := range b.rows {
		beside[i] = r
	}
	if v.paneled {
		plate := b.foot.plate
		if plate >= 0 {
			plate += b.at
		}
		sections := fitTasks(v, s.sections, b.at, plate, s.screen.panel-panelAround, p.NoColor)
		beside = leashed(beside, sections, s.screen, plate, b.at, s.height, v.Chat.Turn.Running, waiting(v),
			s.start, p.NoColor) // at the start the dog is in the main place
	}
	// the position bar goes in the margin of the column, if there is one
	if x := v.Width + 1; b.main == Pane(&p.talk) && s.screen.left+x < s.full {
		above, below := p.talk.around(v.Width)
		positioned(beside[b.at-b.room:b.at], x, above, below, p.NoColor)
	}
	return beside
}

// lit runs the light over the screen while there is work.
func (p *Painter) lit(out [][]canvas.Cell, s screenPlan, b mainRows) {
	v := s.v
	if !v.Animate || p.NoColor || !(v.Chat.Turn.Running || v.Chat.Compacting) || waiting(v) {
		return
	}
	leash, line := -1, -1
	if v.paneled {
		leash = s.screen.left + s.screen.main + panelGap
	}
	if b.foot.plate >= 0 { // the rows of the panel are those of the main place
		line = v.margin + b.foot.plate + b.at
	}
	light(out, lightPath(out, leash, line, s.screen.left), v.Now)
}

// withWindow opens the window over the screen, which is left behind it. It
// returns where the cursor is and the rows seen of what is in the window.
func (p *Painter) withWindow(out [][]canvas.Cell, s screenPlan) (_ [][]canvas.Cell, cursor, cursorX, shown int) {
	faded(out, p.NoColor)
	window, x, y, wide, at, col, shown := windowed(s.over, s.full, s.over.Height, p.NoColor)
	for len(out) < y+len(window) {
		out = append(out, nil)
	}
	for i, r := range window {
		out[y+i] = overlaid(out[y+i], r, x, wide)
	}
	cursor = -1
	if at != noCursor {
		cursor = y + at
	}
	return out, cursor, x + col, shown
}

// send keeps the rows seen of what is gone through and returns what has to be
// written for the screen.
func (p *Painter) send(out [][]canvas.Cell, s screenPlan, cursor, cursorX, shown int) string {
	if shown > 0 { // what is gone through is the view in a frame
		p.room = shown
	}
	return p.frame.Paint(out, s.full, s.over.Height, cursor, cursorX)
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
