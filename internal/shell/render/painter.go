package render

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// Painter draws a conversation that goes on. It remembers what it already left
// in the history of the terminal, which it never draws again, and where the rows
// it still draws are. It is ready once it has Words. It is not safe for
// concurrent use.
//
// The terminal has to be one that understands ANSI sequences and, when it gets
// narrower, wraps again what it shows.
type Painter struct {
	Words   *words.Words // of the conversation and the earlier entries
	NoColor bool         // NO_COLOR was asked for

	done  int          // items whole in the history
	skip  int          // logical lines of item done that are there too
	asked map[int]bool // questions that are there before their turn
	ended *chat.Turn   // the end of a turn that is there
	left  int          // items never drawn, of which it has to be told

	// of the rows below the history
	widths              []int
	cursorRow, cursorAt int
	width               int
}

// Reset forgets the history, to draw another conversation below it.
func (p *Painter) Reset() {
	p.done, p.skip, p.asked, p.ended, p.left = 0, 0, nil, nil, 0
}

// From leaves the first n items out of what is drawn, saying that there are
// more.
func (p *Painter) From(n int) { p.done, p.left = n, n }

// Paint returns what has to be written for the terminal to show v.
func (p *Painter) Paint(v View) string {
	c := v.Chat
	p.follow(c)
	current := ""
	if asked(v) != nil {
		current = v.Ask.ID
	}
	asking := slices.IndexFunc(c.Items, func(it chat.Item) bool {
		return it.Kind == chat.KindQuestion && it.Open && it.ID == current
	})
	v.inHistory = asking >= 0 && p.asked[asking]
	foot, cursorRow, cursorAt := bottom(v, p.NoColor)
	room := max(v.Height-1, 1) - len(foot)

	var history []row
	if p.left > 0 {
		history = p.rows([]line{text(p.Words.Say("shell.earlier", "n", p.left), dim)}, v.Width)
		p.left = 0
	}
	for p.done < len(c.Items) && final(c, p.done) {
		history = append(history, p.commit(c, current, v.Width)...)
	}
	// a question that does not fit goes whole to the history, to be read there:
	// of the permissions, only the one that is asked
	for i := p.done; i < len(c.Items); i++ {
		it := c.Items[i]
		if it.Kind != chat.KindQuestion || !it.Open || p.asked[i] {
			continue
		}
		permission := it.Question != nil && it.Question.Kind == chat.AskPermission
		if permission && i != asking {
			continue
		}
		whole := p.rows(itemLines(p.Words, c, i, current, false), v.Width)
		needed := len(whole)
		// in place of its tool, what follows the tool takes room from it too
		if host := toolOf(c, i); permission && host >= 0 {
			whole = p.rows(itemLines(p.Words, c, host, current, false), v.Width)
			needed = len(p.rows(itemLines(p.Words, c, host, current, false), v.Width))
			for k := host + 1; k < len(c.Items); k++ {
				needed += len(p.rows(itemLines(p.Words, c, k, current, false), v.Width))
			}
		}
		if needed > room {
			history = append(history, whole...)
			if p.asked == nil {
				p.asked = map[int]bool{}
			}
			p.asked[i] = true
			if i == asking { // the line that names it takes room of its own
				v.inHistory = true
				foot, cursorRow, cursorAt = bottom(v, p.NoColor)
				room = max(v.Height-1, 1) - len(foot)
			}
		}
	}

	live := p.rest(c, current, v.Width)
	// what does not fit and will not change goes to the history
	for len(live) > room && p.done < len(c.Items) && c.Items[p.done].Kind == chat.KindText {
		l := itemLines(p.Words, c, p.done, current, false)
		if p.skip >= len(l)-1 {
			break
		}
		history = append(history, p.rows(l[p.skip:p.skip+1], v.Width)...)
		p.skip++
		live = p.rest(c, current, v.Width)
	}
	if end := p.end(c); end != nil {
		if p.done == len(c.Items) {
			history = append(history, p.kept(end, v.Width)...)
			turn := c.Turn
			p.ended = &turn
		} else {
			live = append(live, p.rows(end, v.Width)...)
		}
	}
	if len(live) > room {
		live = live[len(live)-max(room, 0):]
		if len(live) > 0 {
			live[0] = p.rows([]line{text("…", dim)}, v.Width)[0]
		}
	}
	return p.screen(history, append(live, foot...), len(live)+cursorRow, cursorAt, v.Width, v.Height)
}

// Close leaves the whole conversation in the history and removes the rest, for
// the shell to end or to change of conversation.
func (p *Painter) Close(c chat.Chat, width int) string {
	p.follow(c)
	var history []row
	for p.done < len(c.Items) {
		history = append(history, p.commit(c, "", width)...)
	}
	if end := p.end(c); end != nil {
		history = append(history, p.kept(end, width)...)
		turn := c.Turn
		p.ended = &turn
	}
	return p.screen(history, nil, 0, 0, width, 0)
}

// Clear removes what is below the history, for something else to write there.
// Nothing of it is taken as said: the next Paint draws it again, below what was
// written.
func (p *Painter) Clear(width int) string {
	return p.screen(nil, nil, 0, 0, width, 0)
}

// follow takes notice of a conversation that changed under what was drawn.
func (p *Painter) follow(c chat.Chat) {
	if len(c.Items) < p.done {
		p.Reset()
	}
	if c.Turn.Running {
		p.ended = nil
	}
}

// end is what is left to say of a turn that is over.
func (p *Painter) end(c chat.Chat) []line {
	if c.Turn.Running || p.ended != nil && *p.ended == c.Turn {
		return nil
	}
	return endLines(p.Words, c.Turn)
}

// commit gives what is left of item done, and takes it as drawn.
func (p *Painter) commit(c chat.Chat, current string, width int) []row {
	l := p.item(c, p.done, current)
	out := p.kept(l[min(p.skip, len(l)):], width)
	p.done, p.skip = p.done+1, 0
	return out
}

// item draws item i, knowing what of it is already in the history.
func (p *Painter) item(c chat.Chat, i int, current string) []line {
	question := i
	if c.Items[i].Kind == chat.KindTool {
		question = permissionOf(c, i)
	}
	return itemLines(p.Words, c, i, current, p.asked[question])
}

// rest draws the items that are not in the history.
func (p *Painter) rest(c chat.Chat, current string, width int) []row {
	var out []row
	for i := p.done; i < len(c.Items); i++ {
		l := p.item(c, i, current)
		if i == p.done {
			l = l[min(p.skip, len(l)):]
		}
		out = append(out, p.rows(l, width)...)
	}
	return out
}

func (p *Painter) rows(lines []line, width int) []row {
	var out []row
	for _, l := range lines {
		out = append(out, wrap(l, width, p.NoColor)...)
	}
	return out
}

// kept are the rows of lines that go to the history.
func (p *Painter) kept(lines []line, width int) []row {
	var out []row
	for _, l := range lines {
		w := width
		if l.whole {
			w = math.MaxInt
		}
		out = append(out, wrap(l, w, p.NoColor)...)
	}
	return out
}

// screen replaces the rows drawn before with history, which stays, and live,
// which the next call draws again.
func (p *Painter) screen(history, live []row, cursorRow, cursorAt, width, height int) string {
	var out strings.Builder
	up := p.cursorRow
	if width < p.width && width > 0 { // the terminal wrapped again what it showed
		up = p.cursorAt / width
		for _, w := range p.widths[:p.cursorRow] {
			up += max((w+width-1)/width, 1)
		}
	}
	if height > 0 {
		up = min(up, height-1)
	}
	if up > 0 {
		fmt.Fprintf(&out, "\x1b[%dA", up)
	}
	out.WriteString("\r\x1b[J")
	for _, r := range history {
		out.WriteString(r.out + "\r\n")
	}
	p.widths, p.width = p.widths[:0], width
	p.cursorRow, p.cursorAt = cursorRow, cursorAt
	if len(live) == 0 {
		p.cursorRow, p.cursorAt = 0, 0
		return out.String()
	}
	// without autowrap a width measured short cuts a row instead of adding one
	out.WriteString("\x1b[?7l")
	for i, r := range live {
		if i > 0 {
			out.WriteString("\r\n")
		}
		out.WriteString(r.out)
		p.widths = append(p.widths, r.width)
	}
	out.WriteString("\x1b[?7h")
	if back := len(live) - 1 - cursorRow; back > 0 {
		fmt.Fprintf(&out, "\x1b[%dA", back)
	}
	out.WriteString("\r")
	if cursorAt > 0 {
		fmt.Fprintf(&out, "\x1b[%dC", cursorAt)
	}
	return out.String()
}
