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

// resumed shows the last of a conversation that is gone on with, and if its model
// cannot be used says so and opens the list to choose another.
func (s *shell) resumed(missing bool) {
	s.painter.From(recentFrom(s.chat))
	if missing {
		s.hint = "El modelo " + cmp.Or(s.chat.Model, "de esta charla") + " ya no está disponible: elegí otro."
		// the engine may say it too, and why: then that is enough, with the list
		s.echo = echo{hint: s.hint, said: s.chat.Model, named: true}
		s.models("")
	}
}
