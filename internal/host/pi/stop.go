package pi

import (
	"slices"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// stopGrace is how long Pi has to settle before its tree is killed.
const stopGrace = 5 * time.Second

// stopping is a stop under way.
type stopping struct {
	replies []chan chat.Pending
	held    []sendRequest    // messages sent meanwhile, for after it
	late    <-chan time.Time // the end of the grace
	clear   string           // id of its clear_queue
	cleared bool             // which Pi answered
	queue   chat.Pending     // what the stop gives back
	// kept says that a Withdraw had the queue apart: it says what was there, not Pi
	kept bool
}

// Stop ends the running turn and the message being sent, and returns what was
// waiting in the queue. It takes a few seconds at most: a Pi that does not
// settle is killed, and the next Send launches it again in the same session.
// A compaction is cut too, and Stop returns once Pi closed it. Without any of
// those it does nothing.
func (s *Session) Stop() chat.Pending {
	reply := make(chan chat.Pending, 1)
	select {
	case s.stops <- reply:
	case <-s.done:
		return chat.Pending{}
	}
	return <-reply // the loop answers every request it took
}

func (s *Session) stop(reply chan chat.Pending) {
	s.reviews = nil              // nothing that waits for its review runs
	s.cancelAsked()              // before the abort: an extension that waits would hold it back
	for _, req := range s.held { // Pi never had them
		req.reply <- ErrStopped
	}
	s.held = nil
	s.dropSummaries()
	if w := s.withdrawing; w != nil {
		for _, req := range w.held {
			req.reply <- ErrStopped
		}
		w.held = nil
		if w.id == "" { // Pi was told nothing: all of it is in its queue
			s.dropWithdraw(ErrStopped)
		} else {
			w.stopped = true
		}
	}
	switch {
	case s.stopping != nil:
		s.stopping.replies = append(s.stopping.replies, reply)
	case !s.running && len(s.pending) == 0 && !s.compacting && !s.summingUp() && s.withdrawing == nil:
		reply <- chat.Pending{}
	default:
		s.stopping = &stopping{
			replies: []chan chat.Pending{reply},
			late:    time.After(s.opts.grace),
			queue:   s.queue,
		}
		if w := s.withdrawing; w != nil {
			s.stopping.kept = true
			if w.cleared {
				s.stopping.queue = w.pending() // with what was not put back yet
			}
		}
		// Both at once: a Pi that does not answer the first still gets the second.
		s.stopping.clear = s.write(command{Type: "clear_queue"})
		s.write(command{Type: "abort"})
	}
}

// cleared takes the answer to clear_queue.
func (s *Session) cleared(r envelope) {
	s.stopping.cleared = true
	if r.Success {
		s.proc.tr.sent = nil // what was queued will not be delivered
		if !s.stopping.kept {
			s.stopping.queue = chat.Pending{Steering: r.Data.Steering, FollowUp: r.Data.FollowUp}
		}
	}
}

// stopIfDone ends the stop once Pi has nothing left going.
func (s *Session) stopIfDone() {
	if st := s.stopping; st != nil && st.cleared && !s.running && len(s.pending) == 0 && !s.compacting && !s.summingUp() && s.withdrawing == nil {
		s.finishStop()
	}
}

// kill ends by force a stop that Pi did not honor in time.
func (s *Session) kill() {
	s.destroy()
	s.drop(chat.Event{Type: chat.TurnEnded, Result: chat.Stopped}, ErrStopped)
	s.finishStop()
}

// destroy kills the process. It does not tell anybody.
func (s *Session) destroy() {
	p := s.proc
	p.tree.Kill()
	p.in.close()
	select { // so that nothing of the tree is left when Stop returns
	case <-p.tree.Done:
	case <-time.After(closeGrace):
	}
	s.proc = nil // what it still says is of an earlier process
}

// finishStop answers the Stop calls and sends what was held.
func (s *Session) finishStop() {
	st := s.stopping
	s.stopping = nil
	s.said.waiting = nil // the queue went back to the person
	for _, reply := range st.replies {
		reply <- chat.Pending{Steering: slices.Clone(st.queue.Steering), FollowUp: slices.Clone(st.queue.FollowUp)}
	}
	for _, req := range st.held {
		select {
		case <-s.quit:
			req.reply <- ErrClosed
		default:
			s.send(req)
		}
	}
}
