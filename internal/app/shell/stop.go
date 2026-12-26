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
	defer s.completeArguments()
	for _, k := range keys {
		if s.fatal != nil {
			return true
		}
		if s.mouseKey(k) || s.memoryKey(k) || s.scrollKey(k) {
			continue
		}
		s.fit()
		if s.findKey(k) {
			s.leaving = nil
			continue
		}
		if k.Kind == input.CtrlC {
			if s.erase() {
				s.leaving = nil
				continue
			}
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
					s.say(s.Words.Say("shell.login.offer_closed"))
				}
				if closed != nil {
					closed(s)
				}
				continue
			}
			if len(s.offering()) > 0 {
				s.list.on = false // nor does closing this one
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
		if s.answerKey(k) || s.ask == nil && (s.menuKey(k) || s.paneKey(k) || s.listKey(k) || s.homeKey(k)) {
			if s.quitting {
				return true
			}
			continue
		}
		if k.Kind == input.CtrlR {
			if s.menuView() == nil {
				s.retry()
			}
			continue
		}
		// Ctrl+Q is Enter for a message that waits; not with a list over the box
		later := k.Kind == input.CtrlQ && (s.ask != nil || s.menuView() == nil)
		if later {
			k = input.Key{Kind: input.Enter}
		}
		before := s.box.Text()
		text, ok := s.box.Handle(k)
		s.wrote(k, before)
		if s.ask != nil {
			s.ask.wrote(before, s.box.Text())
		}
		if ok {
			s.submit(text, later)
			if s.quitting {
				return true
			}
		}
	}
	return false
}

// erase empties what is being written, if it is seen and holds anything.
func (s *shell) erase() bool {
	if a := s.ask; a != nil && (a.writing() || a.why()) {
		return a.box.Clear() // the box of messages is not seen then
	}
	if s.ask == nil && s.menuView() != nil { // a list covers the box
		return false
	}
	before := s.box.Text()
	if !s.box.Clear() {
		return false
	}
	if s.ask != nil {
		s.ask.wrote(before, "")
	}
	return true
}

// fit tells the boxes how wide they are seen and what is seen of a big paste.
func (s *shell) fit() {
	boxes := []*input.Box{&s.box}
	if s.ask != nil {
		boxes = append(boxes, &s.ask.box)
	}
	for _, b := range boxes {
		b.Width, b.Label = s.painter.BoxWidth(s.cols), s.pasted
	}
}

// pasted is what is seen of a big paste.
func (s *shell) pasted(lines, letters int) string {
	if lines > 10 {
		return s.Words.Say("shell.box.pasted_lines", "n", lines)
	}
	return s.Words.Say("shell.box.pasted_letters", "n", letters)
}

// stop asks the engine to stop, apart: it may take long.
func (s *shell) stop() {
	if s.stopping {
		return
	}
	s.stopping = true
	s.unhint()
	s.expectNo()
	s.held, s.waiting = s.waiting, nil
	if s.summing != nil {
		s.summing.stopped = true
	}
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
	s.box.Restore(slices.Concat(s.stopped.Steering, s.stopped.FollowUp, texts(s.held)))
	s.stopping, s.stopped, s.held = false, nil, nil
}
