package shell

import (
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/shell/input"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
)

// finding is the search of the conversation, with the box of what is searched.
// Moving the screen to what is found is for who gives it the keys.
type finding struct {
	box *input.Box // nil while nothing is searched
}

// on reports whether a search is under way.
func (f *finding) on() bool { return f.box != nil }

// begin starts one, with nothing written.
func (f *finding) begin() { f.box = &input.Box{} }

// end gives it up, and reports whether there was one.
func (f *finding) end() bool {
	was := f.on()
	f.box = nil
	return was
}

// text is what is searched.
func (f *finding) text() string {
	if f.box == nil {
		return ""
	}
	return f.box.Text()
}

// view is what is drawn of the search, nil without one.
func (f *finding) view() *render.FindView {
	if f.box == nil {
		return nil
	}
	typed, cursor := f.box.Shown()
	return &render.FindView{Text: typed, Cursor: cursor}
}

// key takes a key of a search under way, in a box that wide. step is how far to
// go along what was found, and sought that what is searched is another.
func (f *finding) key(k input.Key, width int) (step int, sought bool) {
	switch k.Kind {
	case input.Up, input.Enter:
		return -1, false
	case input.Down:
		return 1, false
	case input.Tab, input.NewLine, input.CtrlQ, input.CtrlR, input.CtrlS, input.CtrlD:
		return 0, false
	case input.Paste: // what is searched is one line
		k.Text = strings.ReplaceAll(k.Text, "\n", " ")
	}
	before := f.box.Text()
	f.box.Width = width
	f.box.Handle(k)
	return 0, f.box.Text() != before
}

// openFind starts a search of the conversation. It waits while there is a
// question or a list that takes the keys, and with nothing said there is
// nothing to search.
func (s *shell) openFind() {
	if s.asks.current != nil || s.menuView() != nil || len(s.chat.Items) == 0 {
		return
	}
	s.pane, s.list.on = nil, false
	s.find.begin()
	s.painter.FindOpen()
}

// closeFind leaves the conversation where the search took it. What was written
// in the box of messages is still there.
func (s *shell) closeFind() {
	if s.find.end() {
		s.painter.FindClose()
	}
}

// findKey gives a key to the search, which takes them before the box. It
// reports false if there is none under way, or for a key that goes on.
func (s *shell) findKey(k input.Key) bool {
	switch {
	case k.Kind == input.Find:
		if !s.find.on() {
			s.openFind()
		}
		return true
	case !s.find.on():
		return false
	case s.menuView() != nil: // a list that came on its own takes the keys
		s.closeFind()
		return false
	}
	switch k.Kind {
	case input.Esc, input.CtrlC:
		s.closeFind()
	default:
		step, sought := s.find.key(k, s.painter.BoxWidth(s.cols))
		if step != 0 {
			s.painter.FindStep(step)
		}
		if sought {
			s.painter.Find(s.find.text())
		}
	}
	return true
}
