package shell

import (
	"slices"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/shell/input"
)

// leaveWithin is how long a first Ctrl+C counts.
const leaveWithin = 3 * time.Second

// press applies keys and reports whether the person leaves.
func (s *shell) press(keys []input.Key) bool {
	for _, k := range keys {
		if s.fatal != nil {
			return true
		}
		if s.mouseKey(k) || s.scrollKey(k) {
			continue
		}
		if k.Kind == input.CtrlC {
			if s.leaving != nil {
				return true
			}
			s.leaving = time.After(leaveWithin)
			continue
		}
		s.leaving = nil
		if k.Kind == input.Esc {
			if s.menuView() != nil {
				closed := s.menu.closed
				s.menu = nil // closing a list does not stop the turn
				if s.noProvider {
					s.hint = s.Words.Say("shell.login.offer_closed")
				}
				if closed != nil {
					closed(s)
				}
				continue
			}
			if s.paneView() != nil {
				s.pane = nil // back to the conversation, which goes on
				continue
			}
			s.stop()
			s.nextQuestion() // the stop cancels them: none takes keys now
			continue
		}
		// with a question open the list is hidden, and takes no key
		if s.answerKey(k) || s.ask == nil && (s.menuKey(k) || s.paneKey(k)) {
			continue
		}
		before := s.box.Text()
		text, ok := s.box.Handle(k)
		if s.ask != nil {
			s.ask.wrote(before, s.box.Text())
		}
		if ok {
			s.submit(text)
			if s.quitting {
				return true
			}
		}
	}
	return false
}

// stop asks the engine to stop, apart: it may take long.
func (s *shell) stop() {
	if s.stopping {
		return
	}
	s.stopping, s.hint = true, ""
	s.held, s.waiting = s.waiting, nil
	if s.sending != nil {
		s.sending.stopped = true
	}
	engine := s.Chat
	s.aside(func() { s.stops <- engine.Stop() })
}

// settle puts back in the box what was queued, once the engine stopped and the
// message on its way, if any, has its answer.
func (s *shell) settle() {
	if !s.stopping || s.stopped == nil || s.sending != nil {
		return
	}
	s.box.Restore(slices.Concat(s.stopped.Steering, s.stopped.FollowUp, s.held))
	s.stopping, s.stopped, s.held = false, nil, nil
}
