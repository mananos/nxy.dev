package shell

import "github.com/mananos/nxy.dev/v2/internal/chat"

// almostFull says when the chat gets almost full: once each time it goes up past
// the percentage.
type almostFull struct{ told bool }

// passed reports whether what is used just went up to percent of the limit of
// the summing up, or else of the window, and how much of it that is. What is not
// known changes nothing, and a percent of 0 never passes.
func (f *almostFull) passed(u *chat.ContextUse, percent int) (used int, now bool) {
	if percent <= 0 || u == nil || u.Used == nil {
		return 0, false
	}
	most := u.Limit
	if most == nil {
		most = u.Window
	}
	if most == nil || *most <= 0 {
		return 0, false
	}
	used = *u.Used * 100 / *most
	now = used >= percent && !f.told
	f.told = used >= percent
	return used, now
}

// tellFull says in the chat, without saving it, that it is almost full, and
// reports whether it did.
func (s *shell) tellFull() bool {
	used, now := s.alerts.full.passed(s.chat.Context, s.Alerts.AlmostFull)
	if now {
		s.chat.Apply(chat.Event{Type: chat.Notice, Level: "warning", Text: s.Words.Say("shell.context.almost_full", "percent", used)})
		s.painter.Note(s.chat)
	}
	return now
}
