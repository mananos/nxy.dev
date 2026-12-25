package shell

import (
	"github.com/mananos/nxy.dev/v2/internal/shell/input"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
)

// mostRecent are the saved conversations offered at the start.
const mostRecent = 3

// recent is a saved conversation offered at the start.
type recent struct {
	render.Recent
	id string
}

// readRecent lists apart the conversations offered at the start, so that opening
// does not wait for it. Without them the start has no section of them.
func (s *shell) readRecent() {
	store, current, said := s.Sessions, s.ID, s.Words
	if store == nil || !render.Start(s.chat) {
		return
	}
	s.aside(func() {
		entries, _ := store.List() // what could be listed is offered
		var out []recent
		for _, e := range entries {
			id := e.Header.ID
			if id == current || !choosable(e) || len(out) == mostRecent {
				continue
			}
			r := recent{render.Recent{Title: e.Summary.Title(), Updated: e.Summary.Updated}, id}
			if e.Err != nil {
				r.Title = said.Say("shell.sessions.unreadable", "id", id, "why", e.Err)
			}
			out = append(out, r)
		}
		s.recents <- out
	})
}

// marked is the number of the conversation that Enter would go on with: the one
// chosen with the arrows, while the start has the screen and nothing is written.
// v is what is seen.
func (s *shell) marked(v render.View) int {
	if v.Text != "" || !render.AtHome(v) {
		return 0
	}
	return min(s.chosen, len(s.recent))
}

// homeKey gives a key to the conversations offered at the start: with the box
// empty, down goes into them, up and down choose one and Enter goes on with it.
// It reports false for a key that goes on to the box, which leaves them.
func (s *shell) homeKey(k input.Key) bool {
	if len(s.recent) == 0 {
		return false
	}
	v := s.view()
	n := v.Marked
	switch {
	case k.Kind == input.Down && v.Text == "" && render.AtHome(v):
		s.chosen = min(n+1, len(s.recent))
	case k.Kind == input.Up && n > 0:
		s.chosen = n - 1
	case k.Kind == input.Enter && n > 0:
		changing := s.changing
		s.unhint()
		s.switchTo(s.recent[n-1].id)
		if s.changing != changing { // if it is busy, it stays to try again
			s.chosen = 0
		}
	default:
		s.chosen = 0
		return false
	}
	return true
}
