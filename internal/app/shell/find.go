package shell

import (
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/shell/input"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
)

// openFind starts a search of the conversation. It waits while there is a
// question or a list that takes the keys, and with nothing said there is
// nothing to search.
func (s *shell) openFind() {
	if s.ask != nil || s.menuView() != nil || len(s.chat.Items) == 0 {
		return
	}
	s.pane, s.list.on = nil, false
	s.find = &input.Box{}
	s.painter.FindOpen()
}

// closeFind leaves the conversation where the search took it. What was written
// in the box of messages is still there.
func (s *shell) closeFind() {
	if s.find == nil {
		return
	}
	s.find = nil
	s.painter.FindClose()
}

// findKey gives a key to the search, which takes them before the box. It
// reports false if there is none under way, or for a key that goes on.
func (s *shell) findKey(k input.Key) bool {
	switch {
	case k.Kind == input.Find:
		if s.find == nil {
			s.openFind()
		}
		return true
	case s.find == nil:
		return false
	case s.menuView() != nil: // a list that came on its own takes the keys
		s.closeFind()
		return false
	}
	switch k.Kind {
	case input.Esc, input.CtrlC:
		s.closeFind()
	case input.Up, input.Enter:
		s.painter.FindStep(-1)
	case input.Down:
		s.painter.FindStep(1)
	case input.Tab, input.NewLine, input.CtrlQ, input.CtrlR, input.CtrlS, input.CtrlD:
	default:
		if k.Kind == input.Paste { // what is searched is one line
			k.Text = strings.ReplaceAll(k.Text, "\n", " ")
		}
		before := s.find.Text()
		s.find.Width = s.painter.BoxWidth(s.cols)
		s.find.Handle(k)
		if now := s.find.Text(); now != before {
			s.painter.Find(now)
		}
	}
	return true
}

// findView is what is drawn of the search.
func (s *shell) findView() *render.FindView {
	if s.find == nil {
		return nil
	}
	typed, cursor := s.find.Shown()
	return &render.FindView{Text: typed, Cursor: cursor}
}
