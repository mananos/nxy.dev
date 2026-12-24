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
}

// Room are the rows of the main place on the last screen.
func (p *Painter) Room() int { return p.room }

// Scroll moves the conversation n rows down, or up if negative.
func (p *Painter) Scroll(n int) { p.talk.scroll(n, p.width, p.room) }

// Scrolled reports whether the conversation is left above its end.
func (p *Painter) Scrolled() bool { return p.talk.up != nil }

// Bottom goes back to the end of the conversation, and follows it.
func (p *Painter) Bottom() { p.talk.up = nil }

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
	p.talk.now = v.Now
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
	v.top = p.scroll.top
	// the panel takes its column only if it has something to say
	full, screen := v.Width, columns(v.Width, v.Height)
	start := v.Pane == nil && Start(v.Chat)
	screen.dog = screen.dog && !start // the big one is in the main place
	var sections []section
	if screen.panel > 0 {
		sections = panelSections(v, screen.panel-panelAround, p.NoColor)
	}
	if v.paneled = len(sections) > 0; v.paneled {
		v.Width = screen.main
	}
	foot, cursorRow, cursorCol, plate, scroll := bottom(v, p.NoColor)
	p.scroll = scroll
	main := Pane(&p.talk)
	if start {
		main = home{v, &p.talk, p.NoColor}
	} else if v.Pane != nil {
		main = v.Pane
	}
	var head []row
	if headed(v) {
		head = headerRows(v, p.NoColor)
	}
	p.talk.shown = p.talk.shown[:0] // only the conversation is marked
	rows, at, room := compose(head, main, foot, v.Width, v.Height)
	p.width, p.room, p.top = v.Width, room, at-room
	p.talk.invert(rows[p.top:at], p.width)
	// the empty row over the box, if there is room for it, tells what is new
	if n := p.talk.unseen(v.Width); v.Pane == nil && n > 0 && at < len(rows) && len(rows[at]) == 0 {
		said := p.Words.Say("shell.scroll.new", "n", n)
		rows[at] = wrap(line{spans: []span{{said, attention}}, cut: true}, v.Width, p.NoColor)[0]
	}
	if v.paneled {
		beside := make([]row, len(rows))
		for i, r := range rows {
			beside[i] = r
		}
		if plate >= 0 {
			plate += at
		}
		live := v.Chat.Turn.Running || waiting(v.Chat)
		rows = rows[:0]
		for _, r := range leashed(beside, sections, screen, plate, at, v.Height, live, p.NoColor) {
			rows = append(rows, r)
		}
	}
	p.frame.Level = p.level()
	return p.frame.Paint(rows, full, v.Height, at+cursorRow, cursorCol)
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
		case l.card != nil:
			draw := l.card
			l.card = func(width int, noColor bool) row {
				return append(row(canvas.Cells(strings.Repeat(" ", talkMargin), canvas.Style{})),
					draw(max(width-talkMargin, 2), noColor)...)
			}
			l.lead += talkMargin
		case l.whole || len(l.spans) == 0 || strings.HasPrefix(l.spans[0].text, "▌"):
		default:
			l.spans = append([]span{{strings.Repeat(" ", talkMargin), plain}}, l.spans...)
			l.hang += talkMargin
			l.lead += talkMargin
		}
		out[i] = l
	}
	return out
}

// kept are the rows of lines that stay in the terminal.
func kept(lines []line, width int, noColor bool) []row {
	var out []row
	for _, l := range lines {
		w := width
		l.stripe = 0 // the padding of it would be wrapped by a narrower terminal
		if l.whole {
			w = math.MaxInt
		}
		out = append(out, wrap(l, w, noColor)...)
	}
	return out
}
