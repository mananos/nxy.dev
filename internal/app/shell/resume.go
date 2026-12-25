package shell

import (
	"cmp"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/session"
)

// recentMessages is how many messages of a resumed conversation are shown, with
// what followed them.
const recentMessages = 3

// Latest is the session to go on with without choosing: the first of a list that
// has something. One that cannot be read counts, so that opening it says why.
func Latest(entries []session.Entry) (string, bool) {
	for _, e := range entries {
		if choosable(e) {
			return e.Header.ID, true
		}
	}
	return "", false
}

// choosable reports whether a session is worth listing: it has something, or
// there is something to say about it.
func choosable(e session.Entry) bool { return e.Err != nil || e.Summary.Title() != "" }

// recentFrom is the first item of the last messages of a conversation.
func recentFrom(c chat.Chat) int {
	seen := 0
	for i := len(c.Items) - 1; i >= 0; i-- {
		if c.Items[i].Kind == chat.KindUser {
			if seen++; seen == recentMessages {
				return i
			}
		}
	}
	return 0
}

// resumed shows the last of a conversation that is gone on with, and if the model
// asked for cannot be used says so and opens the list to choose another. asked
// is that model, which may not be the one the conversation was left with.
func (s *shell) resumed(missing bool, asked string) {
	s.painter.From(recentFrom(s.chat))
	if missing {
		model := cmp.Or(asked, s.chat.Model)
		why := s.Words.Say("shell.model_gone_unnamed")
		if model != "" {
			why = s.Words.Say("shell.model_gone", "model", model)
		}
		s.warn(why)
		// the engine may say it too, and why: then that is enough, with the list
		s.echo = echo{hint: s.hint, said: model, named: true}
		s.models("")
	}
}
