package shell

import (
	"context"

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

// recents are the saved conversations offered at the start.
type recents struct {
	list   []recent
	chosen int // the number of the one the arrows are on, 0 for none
}

// readRecent lists apart the conversations offered at the start, so that opening
// does not wait for it. Without them the start has no section of them.
func (s *shell) readRecent() {
	store, current, said := s.Sessions, s.ID, s.Words
	if store == nil || !render.Start(s.chat) {
		return
	}
	s.aside(func(_ context.Context, back comeBack) {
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
		back(drawn(func(s *shell) { s.recents.list = out }))
	})
}

// marked is the number of the conversation that Enter would go on with: the one
// chosen with the arrows, while the start has the screen and nothing is written.
// v is what is seen.
func (r *recents) marked(v render.View) int {
	if v.Text != "" || !render.AtHome(v) {
		return 0
	}
	return min(r.chosen, len(r.list))
}

// homeKey gives a key to the conversations offered at the start: with the box
// empty, down goes into them, up and down choose one and Enter goes on with it.
// It reports false for a key that goes on to the box, which leaves them.
func (s *shell) homeKey(k input.Key) bool {
	r := &s.recents
	if len(r.list) == 0 {
		return false
	}
	v := s.view()
	n := v.Recents.Marked
	switch {
	case k.Kind == input.Down && v.Text == "" && render.AtHome(v):
		r.chosen = min(n+1, len(r.list))
	case k.Kind == input.Up && n > 0:
		r.chosen = n - 1
	case k.Kind == input.Enter && n > 0:
		changing := s.changing
		s.unhint()
		s.switchTo(r.list[n-1].id)
		if s.changing != changing { // if it is busy, it stays to try again
			r.chosen = 0
		}
	default:
		r.chosen = 0
		return false
	}
	return true
}
