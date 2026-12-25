package shell

import (
	"strings"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// awayAfter is how long without a key is taken as looking elsewhere: then an
// end or a question sounds.
const awayAfter = 10 * time.Second

// alerts is what tells a person who looks elsewhere.
type alerts struct {
	title   string          // the last one written
	active  bool            // there was work or a question
	ran     bool            // a turn or a compaction ran and its end is not told
	done    bool            // the last one ended
	turned  bool            // what ran last was a turn, not only a summing up
	halted  bool            // the person stopped it
	asked   map[string]bool // the questions that sounded
	touched time.Time       // of the last key
}

// notify sets the title of the window by what goes on, and sounds once when a
// turn ends or a question waits.
func (s *shell) notify() {
	a := &s.alerts
	running := s.chat.Turn.Running || s.chat.Compacting || s.summing != nil
	working := running || s.coming != nil || s.sending != nil
	waiting := s.ask != nil
	switch {
	case s.stopping:
		a.halted = true
	case !a.active && (working || waiting):
		a.halted = false
	}
	a.active = working || waiting
	switch {
	case s.chat.Turn.Running:
		a.turned = true
	case s.chat.Compacting || s.summing != nil:
		a.turned = false
	}
	var title string
	switch {
	case waiting:
		title = s.Words.Say("shell.title.waiting", "project", s.Project)
		a.ran, a.done = true, false
		if !a.asked[s.ask.id] {
			if a.asked == nil {
				a.asked = map[string]bool{}
			}
			a.asked[s.ask.id] = true
			s.chime()
		}
	case working:
		title = s.Words.Say("shell.title.working", "project", s.Project)
		a.ran, a.done = a.ran || running, false
	default:
		if a.ran {
			a.ran, a.done = false, true
			if !a.halted {
				s.chime()
			}
		}
		switch {
		case a.done && a.turned && s.chat.Turn.Result == chat.Failed:
			title = s.Words.Say("shell.title.failed", "project", s.Project)
		case a.done:
			title = s.Words.Say("shell.title.done", "project", s.Project)
		default:
			title = s.Words.Say("shell.title.idle", "project", s.Project)
		}
	}
	// without a project there is nothing after the dot
	title = strings.TrimSuffix(title, " · ")
	if title != a.title {
		a.title = title
		s.Screen.Title(title)
	}
}

// chime sounds, if it is on and no key was typed for a while.
func (s *shell) chime() {
	if !s.NoSound && time.Since(s.alerts.touched) >= s.Away {
		s.Screen.Chime()
	}
}
