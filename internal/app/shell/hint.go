package shell

import (
	"context"
	"strings"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// How long the hint over the box stays: what only tells, less than what went
// wrong. That of something under way stays until it ends.
const (
	infoFor  = 5 * time.Second
	errorFor = 20 * time.Second
)

// notices is the hint over the box: what it says, when it goes and whether the
// conversation says it already.
type notices struct {
	text string
	off  context.CancelFunc // calls off the wait for it to go
	echo echo               // of text, while the conversation may come to say it too
}

// echo is a hint that says what a notice or the end of a turn may say too.
type echo struct {
	hint  string // the one it is of: another one has no echo
	said  string // what the conversation says of it
	named bool   // a notice that has said in it is enough
	left  string // of the hint, once the conversation says it
}

// keep tells text, which stays until another takes its place.
func (n *notices) keep(text string) {
	callOff(&n.off)
	n.text = text
}

// fades takes the wait for the hint to go, called off with it.
func (n *notices) fades(off context.CancelFunc) { n.off = off }

// echoes notes that the hint says said, and what is left of it once the
// conversation says that.
func (n *notices) echoes(said, left string) {
	n.echo = echo{hint: n.text, said: said, left: left}
}

// namedBy notes that the hint goes with a notice that only names said.
func (n *notices) namedBy(said string) {
	n.echo = echo{hint: n.text, said: said, named: true}
}

// hush takes out of the hint what c already says since the last message it took.
func (n *notices) hush(c chat.Chat) {
	e := n.echo
	if e.said == "" || n.text != e.hint {
		return
	}
	told := c.Turn.Result == chat.Failed && c.Turn.Error == e.said
	for i := len(c.Items) - 1; i >= 0 && !told && c.Items[i].Kind != chat.KindUser; i-- {
		it := c.Items[i]
		told = it.Kind == chat.KindNotice && it.Level == "error" &&
			(it.Text == e.said || e.named && strings.Contains(it.Text, e.said))
	}
	if told {
		n.text, n.echo = e.left, echo{} // it goes when the whole of it would have
	}
}

// say tells something in the hint, which soon goes.
func (s *shell) say(text string) { s.hintFor(text, s.InfoFor) }

// warn tells what went wrong, which stays longer.
func (s *shell) warn(text string) { s.hintFor(text, s.ErrorFor) }

// hintFor tells something in the hint, which goes after d.
func (s *shell) hintFor(text string, d time.Duration) {
	s.underWay(text)
	s.notice.fades(s.after(d, drawn((*shell).unhint)))
}

// underWay tells what is being done: it stays until another hint takes its place.
func (s *shell) underWay(text string) { s.notice.keep(text) }

// unhint takes the hint away.
func (s *shell) unhint() { s.underWay("") }
