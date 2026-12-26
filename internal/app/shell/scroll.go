package shell

import (
	"github.com/mananos/nxy.dev/v2/internal/shell/input"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
)

// wheelRows are the rows a notch of the wheel moves.
const wheelRows = 3

// paneView is the view in place of the conversation, which waits while there is
// a question.
func (s *shell) paneView() render.Pane {
	if s.asks.current != nil {
		return nil
	}
	return s.pane
}

// scrollKey moves what is seen, or folds it, with the keys that are only for
// that. End is one
// while the conversation is above its end and there is nothing written; else it
// is of the box.
func (s *shell) scrollKey(k input.Key) bool {
	page := max(s.painter.Room()-1, 1) // a row of the one before stays
	switch k.Kind {
	case input.WheelUp:
		s.move(-wheelRows, 0, -wheelRows)
	case input.WheelDown:
		s.move(wheelRows, 0, wheelRows)
	case input.PageUp:
		s.move(0, -1, -page)
	case input.PageDown:
		s.move(0, 1, page)
	case input.PrevMessage, input.NextMessage:
		step := 1
		if k.Kind == input.PrevMessage {
			step = -1
		}
		if s.paneView() == nil {
			s.painter.Jump(step)
		}
	case input.CtrlO:
		s.painter.ToggleLong()
	case input.CtrlT:
		s.painter.ToggleThought()
	case input.End:
		typed := s.box.Text()
		if s.find.on() {
			typed = s.find.text()
		}
		if a := s.asks.current; a != nil { // the box of messages is not seen then
			typed = ""
			if a.takesText() {
				typed = a.box.Text()
			}
		}
		if typed != "" || s.paneView() != nil || !s.painter.Scrolled() {
			return false
		}
		s.painter.Bottom()
	default:
		return false
	}
	return true
}

// move goes through the text of a question that does not fit, rows rows and
// pages pages of it, or else moves the main place n rows.
func (s *shell) move(rows, pages, n int) {
	if s.asks.current == nil || !s.painter.ScrollAsk(rows, pages) {
		s.scroll(n)
	}
}

// scroll moves what is in the main place n rows down, or up if negative.
func (s *shell) scroll(n int) {
	switch pane := s.paneView().(type) {
	case nil:
		s.painter.Scroll(n)
	case interface{ Scroll(int) }:
		pane.Scroll(n)
	}
}

// paneKey gives a key to the view in place of the conversation. It reports false
// for a key that goes on to the box: writing closes the view and stays.
func (s *shell) paneKey(k input.Key) bool {
	if s.pane == nil {
		return false
	}
	switch k.Kind {
	case input.Up:
		s.scroll(-1)
	case input.Down:
		s.scroll(1)
	case input.Enter:
		s.pane = nil
	case input.Rune, input.Paste, input.NewLine:
		s.pane = nil
		return false
	default:
		return false
	}
	return true
}
