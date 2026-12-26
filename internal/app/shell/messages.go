package shell

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// message is one that waits to be given to the engine, or was, and Send has not
// returned yet.
type message struct {
	text    string
	later   bool // it waits for the running turn to end
	command bool // of the engine, not of the shell
	items   int  // of the conversation when it was given
	stopped bool // a stop was asked for afterwards
	at      time.Time
}

// outbox are the messages of the person on their way to the engine. They go one at
// a time, so that they arrive in order.
type outbox struct {
	waiting []message
	sending *message
	// coming is the message seen before the engine has it in the conversation,
	// and givenUp calls off the wait to give it up, once taken
	coming  *message
	givenUp context.CancelFunc

	stopping bool
	held     []message     // what waited here when the stop was asked for
	stopped  *chat.Pending // what Stop returned

	rejected string // the message refused for lack of a login, until one is made
	// retried: the failure was tried again, or a message went back to the box
	// since, until a turn starts or ends
	retried bool
}

// add puts a message after those that wait; later, for the running turn to end.
func (q *outbox) add(text string, later bool) {
	q.waiting = append(q.waiting, message{text: text, later: later})
}

// retry adds again the message of a turn that failed.
func (q *outbox) retry(text string) {
	q.retried = true
	q.add(text, false)
}

// next is the message to be sent now, on its way from here on; nil if there is
// none or another one is. items are those of the conversation.
func (q *outbox) next(items int, now time.Time) *message {
	if q.stopping || q.sending != nil || len(q.waiting) == 0 {
		return nil
	}
	m := &q.waiting[0]
	m.items, m.at = items, now
	q.waiting, q.sending = q.waiting[1:], m
	return m
}

// A message sent while nothing runs is seen at once as the last of the
// conversation, until that of the engine comes, which may be after Send returns.

// expect shows m, which is about to be sent, if it is one to show at once.
func (q *outbox) expect(m *message, running bool) {
	if q.coming == nil && !running {
		q.coming = m
		callOff(&q.givenUp)
	}
}

// expectNo takes away the message that was shown: it is not to be waited for.
func (q *outbox) expectNo() {
	q.coming = nil
	callOff(&q.givenUp)
}

// awaiting keeps what calls off the wait to give up the message shown.
func (q *outbox) awaiting(off context.CancelFunc) {
	callOff(&q.givenUp)
	q.givenUp = off
}

// delivered takes what Send returned of the message on its way. One that did not
// get there, with no stop asked for, gives back its text and those behind it, to
// go back to the box. wait reports that the engine took the one shown, which from
// then on is not to be waited for long.
func (q *outbox) delivered(err error) (back []string, wait bool) {
	m := q.sending
	q.sending = nil
	if err != nil && q.coming == m {
		q.expectNo()
	}
	switch {
	case err == nil:
		q.rejected = ""
		if q.coming != m {
			return nil, false
		}
		if m.command { // it may leave nothing in the conversation
			q.expectNo()
			return nil, false
		}
		return nil, true
	case m.stopped: // not a failure: the stop gives it back with the rest
		q.held = append([]message{*m}, q.held...)
		return nil, false
	}
	q.retried = true // it goes with Enter, from the box
	var p *chat.Problem
	login := errors.As(err, &p) && p.Trouble == chat.TroubleLogin
	back = q.takeBack(m.text)
	if login { // as it goes back to the box
		q.rejected = strings.Join(back, "\n")
	}
	return back, false
}

// drop takes away the message on its way, which is not to be sent, and gives its
// text.
func (q *outbox) drop() string {
	m := q.sending
	q.sending = nil
	if q.coming == m {
		q.expectNo()
	}
	return m.text
}

// takeBack gives first and what waits, which waits no more.
func (q *outbox) takeBack(first ...string) []string {
	all := append(first, texts(q.waiting)...)
	q.waiting = nil
	return all
}

// recorded is told of an event of the conversation.
func (q *outbox) recorded(t chat.Type) {
	// a turn that ends without the message on its way leaves nothing to wait for
	if t == chat.TurnEnded && q.coming != q.sending {
		q.expectNo()
	}
	if t == chat.TurnStarted || t == chat.TurnEnded {
		q.retried = false
	}
}

// land takes away the message that was shown once the engine has its own.
func (q *outbox) land(c chat.Chat) {
	m := q.coming
	if m == nil {
		return
	}
	after := c.Items[min(m.items, len(c.Items)):]
	// the engine may not write it as it was given
	if m.arrived(c) || slices.ContainsFunc(after, func(it chat.Item) bool { return it.Kind == chat.KindUser }) {
		q.expectNo()
	}
}

// stop holds what waits and marks the message on its way, and reports whether no
// stop was under way.
func (q *outbox) stop() bool {
	if q.stopping {
		return false
	}
	q.stopping = true
	q.expectNo()
	q.held, q.waiting = q.waiting, nil
	if q.sending != nil {
		q.sending.stopped = true
	}
	return true
}

// stoppedWith takes what the engine had queued when it stopped.
func (q *outbox) stoppedWith(queued chat.Pending) { q.stopped = &queued }

// settle ends the stop, once the engine stopped and the message on its way, if
// any, has its answer: it gives what goes back to the box.
func (q *outbox) settle() (back []string, ok bool) {
	if !q.stopping || q.stopped == nil || q.sending != nil {
		return nil, false
	}
	back = slices.Concat(q.stopped.Steering, q.stopped.FollowUp, texts(q.held))
	q.stopping, q.stopped, q.held = false, nil, nil
	return back, true
}

// unreject gives the message refused for lack of a login, if any, only once.
func (q *outbox) unreject() string {
	text := q.rejected
	q.rejected = ""
	return text
}

// another forgets what was of the conversation that was left.
func (q *outbox) another() { q.rejected, q.retried = "", false }

// pending reports whether a message waits or is on its way, or a stop is.
func (q *outbox) pending() bool {
	return q.sending != nil || len(q.waiting) > 0 || q.stopping
}

// noRetry reports whether the messages do not let a failed turn be tried again.
func (q *outbox) noRetry() bool { return q.retried || q.pending() || q.coming != nil }

// showing reports whether a message is shown ahead of the engine.
func (q *outbox) showing() bool { return q.coming != nil }

// unanswered reports whether a message is on its way or shown ahead.
func (q *outbox) unanswered() bool { return q.coming != nil || q.sending != nil }

// sent is the message to show as the last of the conversation c, and since when.
func (q *outbox) sent(c chat.Chat) (text string, at time.Time, ok bool) {
	if m := q.coming; m != nil && !m.arrived(c) {
		return m.text, m.at, true
	}
	return "", time.Time{}, false
}

// queued is the queue of the engine with what waits here added, leaving out what
// the conversation c already shows.
func (q *outbox) queued(c chat.Chat, queue chat.Pending) chat.Pending {
	var here []message
	if m := q.sending; m != nil && m != q.coming && !m.stopped && !m.arrived(c) {
		here = append(here, *m)
	}
	here = append(append(here, q.held...), q.waiting...)
	queue.Steering, queue.FollowUp = slices.Clip(queue.Steering), slices.Clip(queue.FollowUp)
	for _, m := range here {
		if m.later {
			queue.FollowUp = append(queue.FollowUp, m.text)
		} else {
			queue.Steering = append(queue.Steering, m.text)
		}
	}
	return queue
}

// arrived reports whether the conversation c already shows a message being sent.
func (m *message) arrived(c chat.Chat) bool {
	if slices.Contains(c.Queue.Steering, m.text) || slices.Contains(c.Queue.FollowUp, m.text) {
		return true
	}
	return slices.ContainsFunc(c.Items[min(m.items, len(c.Items)):], func(it chat.Item) bool {
		return it.Kind == chat.KindUser && it.Text == m.text
	})
}

// texts are those of the messages.
func texts(all []message) (out []string) {
	for _, m := range all {
		out = append(out, m.text)
	}
	return out
}
