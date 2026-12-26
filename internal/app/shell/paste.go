package shell

import (
	"runtime"
	"slices"

	"github.com/mananos/nxy.dev/v2/internal/shell/input"
)

// pasting is a read of the clipboard under way, with the keys that came after
// the one that asked for it: they wait, so that an Enter does not send before
// what is pasted is there.
type pasting struct {
	asked string // the question that was open, if any
	held  []input.Key
}

// clipboard is what a read of it gave.
type clipboard struct {
	of   *pasting
	text string
	err  error
}

// waitKey holds a key while the clipboard is read. Esc and Ctrl+C give the read
// up, with what waited behind it, and go on. It reports false for a key that
// does not wait.
func (s *shell) waitKey(k input.Key) bool {
	switch {
	case s.pasting == nil:
		return false
	case k.Kind == input.Esc || k.Kind == input.CtrlC:
		s.pasting = nil
		return false
	}
	s.pasting.held = append(s.pasting.held, k)
	return true
}

// pasteKey takes what asks for the clipboard: Ctrl+V, the right button on
// Windows and the middle one on Linux, which reads the selection. It reports
// false for another key, and for one that a question with options ignores.
func (s *shell) pasteKey(k input.Key) bool {
	switch k.Kind {
	case input.PasteKey, input.RightPress, input.MiddlePress:
	default:
		return false
	}
	if s.ask != nil && !s.ask.takesText() {
		return false // the question takes it as any key it does nothing with
	}
	ignored := k.Kind == input.RightPress && runtime.GOOS != "windows" ||
		k.Kind == input.MiddlePress && runtime.GOOS != "linux"
	if !ignored && s.takesPaste() {
		s.leaving = nil
		s.paste(k.Kind == input.MiddlePress)
	}
	return true
}

// takesPaste reports whether what is seen has where to write: a list without a
// search and a yes or no have not.
func (s *shell) takesPaste() bool {
	switch {
	case s.ask != nil:
		return s.ask.takesText()
	case s.menuView() != nil:
		return s.menu.search != ""
	case s.recalling():
		return !s.remembering.view.Confirm
	}
	return true
}

// askID is that of the question that takes the keys, empty without one.
func (s *shell) askID() string {
	if s.ask == nil {
		return ""
	}
	return s.ask.id
}

// paste reads the clipboard, apart: it may take long.
func (s *shell) paste(selection bool) {
	p, screen := &pasting{asked: s.askID()}, s.Screen
	s.pasting = p
	s.aside(func() {
		text, err := screen.Paste(selection)
		select {
		case s.pastes <- clipboard{p, text, err}:
		case <-s.gone:
		}
	})
}

// pasteRead writes what was read where a paste of the terminal would go, and
// then takes the keys that waited. It reports whether the person leaves.
func (s *shell) pasteRead(c clipboard) bool {
	p := s.pasting
	if p == nil || p != c.of {
		return false // it was given up
	}
	s.pasting = nil
	// a question that came meanwhile gets none of it: it was not seen
	if s.askID() != p.asked {
		return false
	}
	key, ok := input.Pasted(c.text)
	switch {
	case c.err != nil:
		s.warn(s.Words.Say("shell.paste.failed", "why", s.Words.Error(c.err)))
		ok = false
	case !ok:
		s.say(s.Words.Say("shell.paste.empty"))
	}
	keys := p.held
	if ok {
		keys = append([]input.Key{key}, keys...)
	} else { // an Enter was for the message with what was to be pasted
		keys = slices.DeleteFunc(keys, func(k input.Key) bool { return k.Kind == input.Enter || k.Kind == input.CtrlQ })
	}
	return s.press(keys)
}
