package shell

import (
	"strings"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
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

// goingOn is what the alerts go by.
type goingOn struct {
	running    bool   // a turn or a summing up
	turn       bool   // a turn
	unanswered bool   // a message waits for its answer
	waiting    bool   // a question waits for the person
	question   string // its id
	stopping   bool   // the person asked to stop
	failed     bool   // the last turn failed
	mute       bool   // the sounds are off
	away       time.Duration
	said       *words.Words // of the title
	project    string
}

// look takes what goes on, and gives the title that says it and whether it
// sounds: once when a turn ends or a question waits.
func (a *alerts) look(now goingOn) (title string, sound bool) {
	working := now.running || now.unanswered
	a.follow(now, working)
	switch {
	case now.waiting:
		a.ran, a.done = true, false
		title, sound = now.said.Say("shell.title.waiting", "project", now.project), a.asks(now.question) && a.heard(now)
	case working:
		a.ran, a.done = a.ran || now.running, false
		title = now.said.Say("shell.title.working", "project", now.project)
	default:
		title, sound = a.ended(now)
	}
	// without a project there is nothing after the dot
	return strings.TrimSuffix(title, " · "), sound
}

// ended is the title with nothing going on, and whether what ran ends now.
func (a *alerts) ended(now goingOn) (title string, sound bool) {
	if a.ran {
		a.ran, a.done = false, true
		sound = !a.halted && a.heard(now)
	}
	switch {
	case a.done && a.turned && now.failed:
		return now.said.Say("shell.title.failed", "project", now.project), sound
	case a.done:
		return now.said.Say("shell.title.done", "project", now.project), sound
	}
	return now.said.Say("shell.title.idle", "project", now.project), sound
}

// follow notes what runs and whether the person stopped it.
func (a *alerts) follow(now goingOn, working bool) {
	switch {
	case now.stopping:
		a.halted = true
	case !a.active && (working || now.waiting):
		a.halted = false
	}
	a.active = working || now.waiting
	switch {
	case now.turn:
		a.turned = true
	case now.running:
		a.turned = false
	}
}

// asks notes a question, and reports whether it is a new one.
func (a *alerts) asks(id string) bool {
	if a.asked[id] {
		return false
	}
	if a.asked == nil {
		a.asked = map[string]bool{}
	}
	a.asked[id] = true
	return true
}

// heard reports whether a sound is wanted: they are on and no key was typed for
// a while.
func (a *alerts) heard(now goingOn) bool {
	return !now.mute && time.Since(a.touched) >= now.away
}

// writes reports whether title is not the one written, which it becomes.
func (a *alerts) writes(title string) bool {
	if title == a.title {
		return false
	}
	a.title = title
	return true
}

// another forgets what was of the conversation that is left: the title of the
// window and the last key are not.
func (a *alerts) another() { *a = alerts{title: a.title, touched: a.touched} }

// goes is what goes on, for the alerts.
func (s *shell) goes() goingOn {
	summing := s.chat.Compacting || s.summing.running
	return goingOn{
		running:    s.chat.Turn.Running || summing,
		turn:       s.chat.Turn.Running,
		unanswered: s.msgs.unanswered(),
		waiting:    s.asks.current != nil,
		question:   s.asks.id(),
		stopping:   s.msgs.stopping,
		failed:     s.chat.Turn.Result == chat.Failed,
		mute:       s.NoSound,
		away:       s.Away,
		said:       s.Words,
		project:    s.Project,
	}
}

// notify sets the title of the window by what goes on, and sounds.
func (s *shell) notify() {
	title, sound := s.alerts.look(s.goes())
	if sound {
		s.Screen.Chime()
	}
	if s.alerts.writes(title) {
		s.Screen.Title(title)
	}
}
