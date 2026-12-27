package shell

import (
	"context"
	"slices"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/input"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
)

// editing is the message taken out of the queue to be changed: out of it, it
// cannot go out meanwhile.
type editing struct {
	draft input.Draft // as it waited
	later bool        // for the running turn to end
	// taking: it is not in the box yet, as the engine has to give it back
	taking bool
	onWay  bool // it is the one being sent: asked once the engine has it
	cancel bool // Esc came first: it goes back as soon as it comes
}

// pull takes the last message that waits here in the group later, or marks the
// one on its way, and reports whether there is one. c is the conversation.
func (q *outbox) pull(c chat.Chat, later bool) (*editing, bool) {
	for i, m := range slices.Backward(q.waiting) {
		if m.later == later {
			q.waiting = slices.Delete(q.waiting, i, i+1)
			return &editing{draft: m.draft, later: later}, true
		}
	}
	if m := q.sending; m != nil && m.later == later && q.ahead(c) {
		return &editing{draft: m.draft, later: later, taking: true, onWay: true}, true
	}
	return nil, false
}

// ahead reports whether the message on its way is seen in the queue before the
// engine has it there.
func (q *outbox) ahead(c chat.Chat) bool {
	m := q.sending
	return m != nil && m != q.coming && !m.stopped && !m.arrived(c)
}

// editKey takes ↑ with the box empty and something waiting: the last of it goes
// to the box, to be changed.
func (s *shell) editKey(k input.Key) bool {
	if k.Kind != input.Up || s.box.Text() != "" {
		return false
	}
	if e := s.msgs.edit; e != nil {
		return e.taking
	}
	queue := s.msgs.queued(s.chat, s.chat.Queue)
	// the last one seen: those for the end are under those that go now
	later := len(queue.FollowUp) > 0
	all := queue.Steering
	if later {
		all = queue.FollowUp
	}
	if len(all) == 0 {
		return false
	}
	if s.msgs.stopping { // they are about to come back
		return true
	}
	s.unhint()
	e, here := s.msgs.pull(s.chat, later)
	// at rest the one on its way waits for nothing
	if here && e.onWay && !s.chat.Turn.Running && !s.chat.Compacting {
		return false
	}
	if !here {
		text := all[len(all)-1]
		one := chat.Pending{Steering: []string{text}}
		if later {
			one = chat.Pending{FollowUp: []string{text}}
		}
		e = &editing{draft: s.msgs.recovered(one)[0], later: later, taking: true}
	}
	s.msgs.edit = e
	switch {
	case !e.taking:
		s.box.Restore([]input.Draft{e.draft})
	case !e.onWay:
		s.withdraw(e)
	}
	return true
}

// withdraw asks the engine, apart, to take the message out of its queue.
func (s *shell) withdraw(e *editing) {
	engine, text, later := s.Chat, e.draft.Text, e.later
	s.aside(func(_ context.Context, back comeBack) {
		taken, err := engine.Withdraw(text, later)
		back(drawn(func(s *shell) { s.withdrawn(e, taken, err) }))
	})
}

// withdrawn puts in the box what the engine gave back.
func (s *shell) withdrawn(e *editing, taken bool, err error) {
	if s.msgs.edit != e {
		return
	}
	e.taking = false
	switch {
	case err != nil:
		s.msgs.edit = nil
		if !s.msgs.stopping { // the stop gives it back with the rest
			s.warn(s.failure(err))
		}
	case !taken:
		s.msgs.edit = nil
		s.say(s.Words.Say("shell.edit.used"))
	case s.msgs.stopping: // it goes back to the box with the rest, ahead of those here
		s.msgs.edit = nil
		s.msgs.returned = []input.Draft{e.draft}
	case e.cancel || s.box.Text() != "":
		s.requeue(e)
	default:
		s.box.Restore([]input.Draft{e.draft})
	}
}

// requeue puts the message back in the queue as it was.
func (s *shell) requeue(e *editing) {
	s.msgs.edit = nil
	s.msgs.add(e.draft, e.later)
	s.dispatch()
}

// dontChange takes Esc while a message is being changed: it goes back as it was,
// and nothing stops. With a question open Esc is for it.
func (s *shell) dontChange() bool {
	e := s.msgs.edit
	switch {
	case e == nil || e.cancel || s.asks.current != nil:
		return false
	case e.onWay && e.taking: // it was not taken yet
		s.msgs.edit = nil
	case e.taking:
		e.cancel = true
	default:
		s.box.Clear()
		s.requeue(e)
	}
	return true
}

// editedMark is where the message being changed waited, to be drawn.
func (q *outbox) editedMark() render.Editing {
	switch e := q.edit; {
	case e == nil || e.taking:
		return render.NotEditing
	case e.later:
		return render.EditingLater
	}
	return render.EditingNow
}
