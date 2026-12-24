package shell

import (
	"strconv"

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

// marked is the number of the conversation that Enter would go on with: at the
// start, the one whose number is all there is in the box. v is what is seen.
func (s *shell) marked(v render.View) int {
	if v.Menu != nil || v.Ask != nil || v.Pane != nil || !render.Start(v.Chat) {
		return 0
	}
	return s.numbered(v.Text)
}

// numbered is the number of an offered conversation that text is, or 0.
func (s *shell) numbered(text string) int {
	n, err := strconv.Atoi(text)
	if err != nil || n < 1 || n > len(s.recent) || strconv.Itoa(n) != text {
		return 0
	}
	return n
}

// goOn opens the conversation that text numbers, if it is the start, and reports
// whether it took the text.
func (s *shell) goOn(text string) bool {
	n := s.numbered(text)
	if n == 0 || !render.Start(s.view().Chat) {
		return false
	}
	changing := s.changing
	s.switchTo(s.recent[n-1].id)
	if s.changing == changing { // it is busy: the number stays to try again
		s.box.Restore([]string{text})
	}
	return true
}
