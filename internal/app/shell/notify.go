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

// ring is what a sound is for.
type ring int

const (
	ringNone ring = iota
	ringDone
	ringFailed
	ringWaiting
)

// tone is the one that sounds for r.
func (a Alerts) tone(r ring) string {
	switch r {
	case ringDone:
		return a.Done
	case ringFailed:
		return a.Failed
	}
	return a.Waiting
}

// alerts is what was told and what is left to tell.
type alerts struct {
	full    almostFull      // of the context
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

// look takes what goes on, and gives the title that says it and what sounds:
// once when a turn ends or a question waits.
func (a *alerts) look(now goingOn) (title string, sound ring) {
	working := now.running || now.unanswered
	a.follow(now, working)
	switch {
	case now.waiting:
		a.ran, a.done = true, false
		title = now.said.Say("shell.title.waiting", "project", now.project)
		if a.asks(now.question) && a.heard(now) {
			sound = ringWaiting
		}
	case working:
		a.ran, a.done = a.ran || now.running, false
		title = now.said.Say("shell.title.working", "project", now.project)
	default:
		title, sound = a.ended(now)
	}
	// without a project there is nothing after the dot
	return strings.TrimSuffix(title, " · "), sound
}

// ended is the title with nothing going on, and what sounds if what ran ends
// now.
func (a *alerts) ended(now goingOn) (title string, sound ring) {
	ended := a.ran
	if ended {
		a.ran, a.done = false, true
	}
	end := ringNone
	switch {
	case a.done && a.turned && now.failed:
		title, end = now.said.Say("shell.title.failed", "project", now.project), ringFailed
	case a.done:
		title, end = now.said.Say("shell.title.done", "project", now.project), ringDone
	default:
		title = now.said.Say("shell.title.idle", "project", now.project)
	}
	if ended && !a.halted && a.heard(now) {
		sound = end
	}
	return title, sound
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
		mute:       s.Alerts.Mute,
		away:       s.Alerts.Away,
		said:       s.Words,
		project:    s.Project,
	}
}

// notify sets the title of the window by what goes on, says if the chat is
// almost full, and sounds.
func (s *shell) notify() {
	now := s.goes()
	title, sound := s.alerts.look(now)
	// one sound at a time: that of an end or a question goes first
	if s.tellFull() && sound == ringNone && s.alerts.heard(now) {
		sound = ringWaiting
	}
	if sound != ringNone {
		s.Screen.Chime(s.Alerts.tone(sound))
	}
	if s.alerts.writes(title) {
		s.Screen.Title(title)
	}
}
