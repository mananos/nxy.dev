package shell

import (
	"context"
	"runtime"
	"slices"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/picture"
	"github.com/mananos/nxy.dev/v2/internal/shell/input"
)

// clipboard is the read of the clipboard under way. Reading it, and saying what
// came of it, are for who asks.
type clipboard struct {
	pending *pasting // nil if nothing is read
}

// pasting is a read of the clipboard under way, with the keys that came after
// the one that asked for it: they wait, so that an Enter does not send before
// what is pasted is there.
type pasting struct {
	asked string // the question that was open, if any
	held  []input.Key
}

// begin starts a read, asked for with that question open, empty without one. It
// takes the place of any other.
func (c *clipboard) begin(question string) *pasting {
	c.pending = &pasting{asked: question}
	return c.pending
}

// waits holds a key while the clipboard is read. Esc and Ctrl+C give the read
// up, with what waited behind it, and go on. It reports false for a key that
// does not wait.
func (c *clipboard) waits(k input.Key) bool {
	switch {
	case c.pending == nil:
		return false
	case k.Kind == input.Esc || k.Kind == input.CtrlC:
		c.pending = nil
		return false
	}
	c.pending.held = append(c.pending.held, k)
	return true
}

// ended takes what the read of gave, with question the one open now. keys are
// those to take, what was pasted first; empty, that there was no text to paste.
// It reports false, with nothing else, if the read was given up or a question
// came meanwhile: it was not seen, and gets none of it.
func (c *clipboard) ended(of *pasting, question, text string, err error) (keys []input.Key, empty, ok bool) {
	held, ok := c.done(of, question)
	if !ok {
		return nil, false, false
	}
	key, pasted := input.Pasted(text)
	if err == nil && pasted {
		return append([]input.Key{key}, held...), false, true
	}
	return unsent(held), err == nil, true
}

// done ends the read of and gives the keys that waited for it. It reports false
// if it was given up or a question came meanwhile.
func (c *clipboard) done(of *pasting, question string) ([]input.Key, bool) {
	p := c.pending
	if p == nil || p != of {
		return nil, false
	}
	c.pending = nil
	if question != p.asked {
		return nil, false
	}
	return p.held, true
}

// unsent takes out of the keys that waited those that send: they were for the
// message with what was to be added.
func unsent(keys []input.Key) []input.Key {
	return slices.DeleteFunc(keys, func(k input.Key) bool { return k.Kind == input.Enter || k.Kind == input.CtrlQ })
}

// pasteKey takes what asks for the clipboard: Ctrl+V or Alt+V, the right button on
// Windows and the middle one on Linux, which reads the selection. It reports
// false for another key, and for one that a question with options ignores.
func (s *shell) pasteKey(k input.Key) bool {
	switch k.Kind {
	case input.PasteKey, input.RightPress, input.MiddlePress:
	default:
		return false
	}
	if a := s.asks.current; a != nil && !a.takesText() {
		return false // the question takes it as any key it does nothing with
	}
	ignored := k.Kind == input.RightPress && runtime.GOOS != "windows" ||
		k.Kind == input.MiddlePress && runtime.GOOS != "linux"
	if !ignored && s.takesPaste() {
		callOff(&s.leaving)
		s.paste(k.Kind == input.MiddlePress)
	}
	return true
}

// takesPaste reports whether what is seen has where to write: a list without a
// search and a yes or no have not.
func (s *shell) takesPaste() bool {
	switch {
	case s.asks.current != nil:
		return s.asks.current.takesText()
	case s.menuView() != nil:
		return s.menu.open.search != ""
	case s.recalling():
		return !s.remembering.view.Confirm
	}
	return true
}

// paste reads the clipboard, its text or else its image, apart: it may take long.
func (s *shell) paste(selection bool) {
	p, screen := s.clip.begin(s.asks.id()), s.Screen
	s.aside(func(_ context.Context, back comeBack) {
		text, data, err := screen.Paste(selection)
		var image chat.Image
		var bad error
		isImage := err == nil && text == "" && len(data) > 0
		if isImage { // shrunk here, apart
			image, bad = picture.Fit(data)
		}
		back(func(s *shell) outcome {
			leaves := false
			if isImage {
				leaves = s.pastedImage(p, image, bad)
			} else {
				leaves = s.pasteRead(p, text, err)
			}
			if leaves {
				return goAway
			}
			return drawAtOnce
		})
	})
}

// pasteRead writes what was read where a paste of the terminal would go, and
// then takes the keys that waited. It reports whether the person leaves.
func (s *shell) pasteRead(of *pasting, text string, err error) bool {
	keys, empty, ok := s.clip.ended(of, s.asks.id(), text, err)
	switch {
	case !ok:
		return false
	case err != nil:
		s.warn(s.Words.Say("shell.paste.failed", "why", s.Words.Error(err)))
	case empty:
		s.say(s.Words.Say("shell.paste.empty"))
	}
	return s.press(keys)
}
