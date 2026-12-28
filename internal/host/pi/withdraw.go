package pi

import (
	"slices"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// Pi cannot take one message out of its queue: it is emptied and the others are
// put back one at a time. Between a response of the model and the next one Pi may
// be delivering a message that its queue still lists, so nothing is emptied then.

type withdrawRequest struct {
	text  string
	later bool
	reply chan withdrawn
}

type withdrawn struct {
	taken bool
	err   error
}

// withdrawal is a Withdraw under way.
type withdrawal struct {
	withdrawRequest
	held    []sendRequest // messages sent meanwhile, for after it
	id      string        // of the command Pi is to answer; "" while waiting for Pi
	timer   *time.Timer
	cleared bool // Pi answered the clear_queue
	// ran says that a turn was going on when the queue was emptied.
	ran     bool
	used    bool         // Pi delivered it before it could be taken
	stopped bool         // a Stop came in the middle: nothing else is put back
	back    chat.Pending // what the queue has to have, less what Pi delivers
	rest    []queuedMessage
	flight  queuedMessage // the one being put back
	turns   int           // turns opened when it was put back
}

// queuedMessage is one of the queue that is to be put back.
type queuedMessage struct {
	text  string
	later bool
	sent  *sentMessage // of one with images
}

// Withdraw takes out of the queue the last message with that text, of those that
// wait for the turn to end if later, without stopping anything: the others stay in
// their order and with their images. It is false if Pi had used it already.
func (s *Session) Withdraw(text string, later bool) (bool, error) {
	s.withdraws.Lock() // one at a time: each one empties the queue
	defer s.withdraws.Unlock()
	req := withdrawRequest{text: text, later: later, reply: make(chan withdrawn, 1)}
	select {
	case s.takes <- req:
	case <-s.quit:
		return false, ErrClosed
	case <-s.done:
		return false, ErrClosed
	}
	got := <-req.reply // the loop answers every request it took
	return got.taken, got.err
}

func ofQueue(q chat.Pending, later bool) []string {
	if later {
		return q.FollowUp
	}
	return q.Steering
}

func (s *Session) take(req withdrawRequest) {
	switch {
	case s.stopping != nil:
		req.reply <- withdrawn{err: ErrStopped}
	case s.proc == nil, !slices.Contains(ofQueue(s.queue, req.later), req.text):
		req.reply <- withdrawn{}
	default:
		s.withdrawing = &withdrawal{withdrawRequest: req}
	}
}

// advance empties the queue once it is known what Pi used of it: with a response
// or a tool under way, or without a turn, it is delivering nothing.
func (s *Session) advance() {
	w := s.withdrawing
	if w == nil || w.id != "" || s.running && !s.proc.tr.busy() {
		return
	}
	if !slices.Contains(ofQueue(s.queue, w.later), w.text) {
		w.used = true
		s.finishWithdraw(nil)
		return
	}
	w.ran = s.running
	s.order(command{Type: "clear_queue"})
}

// order writes a command of the withdrawal.
func (s *Session) order(c command) {
	w := s.withdrawing
	w.id = s.write(c)
	w.timer = s.deadline(w.id)
}

// withdrawResponse takes the response to the command of the withdrawal.
func (s *Session) withdrawResponse(r envelope) {
	w := s.withdrawing
	w.timer.Stop()
	if !w.cleared {
		if !r.Success {
			s.finishWithdraw(words.NewFault("pi.rejected", "why", r.Error))
			return
		}
		s.split(chat.Pending{Steering: r.Data.Steering, FollowUp: r.Data.FollowUp})
		if w.stopped {
			s.stopping.queue = w.pending()
			s.finishWithdraw(nil)
			return
		}
		s.putNext()
		return
	}
	switch {
	case !r.Success: // lost: it is said, with why
		s.proc.tr.forget(w.flight.sent)
		s.said.drop(w.flight.text)
		s.emit(chat.Event{Type: chat.Notice, Level: "error", Trouble: trouble(r.Error),
			Text: s.opts.Words.Error(words.NewFault("pi.rejected", "why", r.Error))})
	case r.Data.Disposition == "handled":
		s.proc.tr.forget(w.flight.sent)
		s.said.drop(w.flight.text)
	case r.Data.Disposition == "started" && s.turns == w.turns:
		s.emit(chat.Event{Type: chat.TurnStarted})
	}
	if w.stopped {
		s.write(command{Type: "clear_queue"}) // it may have got in after the one of the stop
		s.finishWithdraw(nil)
		return
	}
	s.putNext()
}

// split parts what Pi had in its queue into the one withdrawn and the others.
func (s *Session) split(had chat.Pending) {
	w := s.withdrawing
	w.cleared = true
	images := slices.Clone(s.proc.tr.sent)
	var all []queuedMessage
	found := -1
	add := func(texts []string, later bool) {
		for _, text := range texts {
			m := queuedMessage{text: text, later: later}
			if i := slices.IndexFunc(images, func(o *sentMessage) bool { return o.text == text }); i >= 0 {
				m.sent = images[i]
				images = slices.Delete(images, i, i+1)
			}
			if text == w.text && later == w.later {
				found = len(all)
			}
			all = append(all, m)
		}
	}
	add(had.Steering, false)
	add(had.FollowUp, true)
	if found < 0 {
		w.used = true
	} else {
		s.proc.tr.forget(all[found].sent)
		s.said.drop(all[found].text)
		all = slices.Delete(all, found, found+1)
	}
	w.rest = all
	for _, m := range all {
		if m.later {
			w.back.FollowUp = append(w.back.FollowUp, m.text)
		} else {
			w.back.Steering = append(w.back.Steering, m.text)
		}
	}
}

func (w *withdrawal) pending() chat.Pending {
	return chat.Pending{Steering: slices.Clone(w.back.Steering), FollowUp: slices.Clone(w.back.FollowUp)}
}

// putNext puts back the next of the others, or ends the withdrawal.
func (s *Session) putNext() {
	w := s.withdrawing
	if len(w.rest) == 0 {
		s.finishWithdraw(nil)
		return
	}
	m := w.rest[0]
	w.rest, w.flight, w.turns = w.rest[1:], m, s.turns
	var images []chat.Image
	if m.sent != nil {
		images = m.sent.images
	}
	// with the turn over since the queue was emptied, only a prompt delivers it;
	// one that was waiting without a turn goes on waiting
	s.order(messageCommand(m.text, m.later, s.compacting || !s.running && !w.ran, images))
}

// delivered takes out of what is to be put back a message Pi delivered.
func (s *Session) delivered(text string) {
	w := s.withdrawing
	remove := func(list *[]string) bool {
		i := slices.Index(*list, text)
		if i >= 0 {
			*list = slices.Delete(*list, i, i+1)
		}
		return i >= 0
	}
	if !remove(&w.back.Steering) && !remove(&w.back.FollowUp) && text == w.text {
		w.used = true
	}
	if text == w.flight.text {
		w.flight.text = "" // it was the one put back
	} else if i := slices.IndexFunc(w.rest, func(m queuedMessage) bool { return m.text == text }); i >= 0 {
		w.rest = slices.Delete(w.rest, i, i+1)
	}
	if w.stopped {
		s.stopping.queue = w.pending()
	}
}

// finishWithdraw tells the queue as it ended up, answers and sends what was held.
func (s *Session) finishWithdraw(err error) {
	w := s.withdrawing
	s.withdrawing = nil
	if w.timer != nil {
		w.timer.Stop()
	}
	if w.id != "" { // the queues in between were not told
		s.emit(chat.Event{Type: chat.Queue, Queue: &chat.Pending{
			Steering: slices.Clone(s.queue.Steering), FollowUp: slices.Clone(s.queue.FollowUp),
		}})
	}
	w.reply <- withdrawn{taken: err == nil && !w.used, err: err}
	for _, req := range w.held {
		s.send(req)
	}
}

// dropWithdraw ends the withdrawal of a process that is no more, or of a Stop
// that came before Pi was told anything. It says if the queue that was told may
// not be the one there is.
func (s *Session) dropWithdraw(err error) bool {
	w := s.withdrawing
	if w == nil {
		return false
	}
	s.withdrawing = nil
	if w.timer != nil {
		w.timer.Stop()
	}
	if w.stopped && w.cleared { // it is out, and the Stop gives back the others
		w.reply <- withdrawn{taken: !w.used}
	} else {
		w.reply <- withdrawn{err: err}
	}
	for _, req := range w.held {
		req.reply <- err
	}
	return w.id != ""
}

// lateWithdraw gives up on a command of the withdrawal that Pi did not answer.
func (s *Session) lateWithdraw() {
	w := s.withdrawing
	switch {
	case w.stopped: // the grace of the stop ends it
	case !w.cleared:
		s.finishWithdraw(explain(ErrNoReply))
	default:
		s.emit(chat.Event{Type: chat.Notice, Level: "error", Text: s.opts.Words.Error(explain(ErrNoReply))})
		s.putNext()
	}
}
