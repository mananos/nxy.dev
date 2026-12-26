package shell

import (
	"context"
	"unicode/utf8"

	"github.com/mananos/nxy.dev/v2/internal/shell/input"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
)

// copied is what came of copying a text of n characters.
type copied struct {
	n   int
	err error
}

// mouseKey marks in the conversation with what the left button does, and copies
// what is marked on letting go. With Shift the terminal keeps the mouse to
// itself, and none of it comes here.
func (s *shell) mouseKey(k input.Key) bool {
	switch k.Kind {
	case input.MousePress:
		s.painter.Press(k.Col, k.Row)
	case input.MouseDrag:
		s.painter.Drag(k.Col, k.Row)
	case input.MouseRelease:
		if text := s.painter.Release(k.Col, k.Row); text != "" {
			s.copyOut(text)
		}
	default:
		return false
	}
	return true
}

// copyReply copies the last answer as the model wrote it.
func (s *shell) copyReply(string) {
	if reply := s.chat.LastReply(); reply != "" {
		s.copyOut(render.CleanReply(reply))
		return
	}
	s.say(s.Words.Say("shell.copy.nothing"))
}

// copyOut puts a text in the clipboard, apart: it may take long.
func (s *shell) copyOut(text string) {
	screen := s.Screen
	s.aside(func(_ context.Context, back comeBack) {
		c := copied{utf8.RuneCountInString(text), screen.Copy(text)}
		back(drawn(func(s *shell) { s.told(c) }))
	})
}

// told says how much was copied, or why it could not be.
func (s *shell) told(c copied) {
	if c.err != nil {
		s.warn(s.Words.Say("shell.copy.failed", "why", s.Words.Error(c.err)))
		return
	}
	s.say(s.Words.Say("shell.copy.done", "n", c.n))
}
