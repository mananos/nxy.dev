package shell

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/session"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// following is the records of the conversation going on, as they are saved.
type following struct {
	records   <-chan session.Record // nil if none will come
	off       context.CancelFunc    // of records
	last      int                   // number of the last record taken
	switching bool                  // another conversation is being opened
}

// from takes the records of engine saved after from, until ctx ends.
func (f *following) from(ctx context.Context, engine Chat, from int) {
	ctx, cancel := context.WithCancel(ctx)
	f.off, f.records = cancel, engine.Follow(ctx, from)
}

// leave stops following the conversation, to open another.
func (f *following) leave() {
	f.off()
	f.records, f.switching = nil, true
}

// sessions lists the saved conversations, to go on with another.
func (s *shell) sessions(arg string) {
	if s.Sessions == nil {
		s.say(s.Words.Say("shell.sessions.none"))
		return
	}
	title, search := s.Words.Say("shell.menu.session"), s.Words.Say("shell.menu.search.session")
	s.open(render.MenuSessions, title, search, "", s.sessionOptions(), nil)
	s.menu.open.filter = arg
}

// sessionOptions reads the options of sessions, which there have to be.
func (s *shell) sessionOptions() func() ([]option, error) {
	store, current, said := s.Sessions, s.ID, s.Words
	return func() ([]option, error) {
		entries, err := store.List()
		entries = slices.DeleteFunc(slices.Clone(entries), func(e session.Entry) bool { return !choosable(e) })
		now := time.Now()
		var out []option
		for _, e := range entries {
			id := e.Header.ID
			what, name := e.Summary.Title(), e.Summary.Title()
			if e.Err != nil {
				what, name = said.Say("shell.sessions.unreadable", "id", id, "why", e.Err), id
			}
			out = append(out, option{
				entry: render.MenuEntry{Lead: dateSaid(said, now, e.Summary.Updated), Text: what, Current: id == current},
				value: id,
				name:  cmp.Or(name, id),
				then:  func(s *shell) { s.switchTo(id) },
			})
		}
		return out, err
	}
}

var months = [...]string{
	time.January: "shell.month.1", time.February: "shell.month.2", time.March: "shell.month.3",
	time.April: "shell.month.4", time.May: "shell.month.5", time.June: "shell.month.6",
	time.July: "shell.month.7", time.August: "shell.month.8", time.September: "shell.month.9",
	time.October: "shell.month.10", time.November: "shell.month.11", time.December: "shell.month.12",
}

// dateSaid says when then was: today with the time, yesterday, or the day, with
// its year if it is another one.
func dateSaid(said *words.Words, now, then time.Time) string {
	if then.IsZero() {
		return ""
	}
	now, then = now.Local(), then.Local()
	day := func(t time.Time) string { return t.Format(time.DateOnly) }
	switch day(then) {
	case day(now):
		return said.Say("shell.date.today", "time", then.Format("15:04"))
	case day(now.AddDate(0, 0, -1)):
		return said.Say("shell.ago.yesterday")
	}
	month, number := said.Say(months[then.Month()]), then.Day()
	if then.Year() != now.Year() {
		return said.Say("shell.date.year", "day", number, "month", month, "year", then.Year())
	}
	return said.Say("shell.date.day", "day", number, "month", month)
}

// switchTo goes on with another saved conversation, unless this one has
// something going on, which changing would lose.
func (s *shell) switchTo(id string) {
	switch {
	case id == s.ID:
		return
	case s.chat.Turn.Running || s.msgs.pending() || s.summing.running || s.changing > 0 || s.asks.current != nil:
		s.say(s.Words.Say("shell.sessions.busy"))
		return
	}
	s.msgs.expectNo() // it is of the conversation that is left
	// the one going on is closed by the switch: that is not a failure to save it
	s.feed.leave()
	s.changing++
	s.underWay(s.Words.Say("shell.opening"))
	store := s.Sessions
	s.apart(func() change {
		opened, err := store.Switch(id)
		if err != nil {
			return change{err: err, switched: true}
		}
		return change{opened: &opened, switched: true}
	})
}

// entered takes what came of a switch.
func (s *shell) entered(c change) {
	s.feed.switching = false
	s.unhint()
	if c.err != nil {
		s.warn(s.failure(c.err))
		s.follow(s.feed.last) // what came meanwhile is not lost
		s.restore()
		return
	}
	o := c.opened
	s.closeFind()
	s.painter.Reset()
	s.pace = pace{}
	s.Chat, s.ID = o.Chat, o.ID
	s.picked, s.Modes.Start = "", o.Mode
	s.alerts.another()
	s.list.another()
	s.msgs.another()
	s.names.chosen = ""
	s.signing.unusable = o.Missing
	s.chat, s.feed.last = o.Chat.Snapshot()
	s.heading = o.Chat.Title()
	if o.Notice != "" {
		s.chat.Apply(chat.Event{Type: chat.Notice, Level: "warning", Text: o.Notice})
	}
	s.painter.Note(s.chat)
	s.follow(s.feed.last)
	s.asks, s.menu = questions{}, menu{}
	s.signing.done()
	if o.NoProvider { // the list to sign in goes before the one of the models
		s.restore() // what was written meanwhile has no provider to go to
		s.resumed(false, "")
		s.offerLogin(false, o.Asked)
	} else {
		s.resumed(o.Missing, o.Asked)
	}
	if o.Warning != nil {
		s.warn(s.failure(o.Warning))
	}
}

// follow takes the records of the conversation saved after from.
func (s *shell) follow(from int) { s.feed.from(s.ctx, s.Chat, from) }

// title names the conversation.
func (s *shell) title(arg string) {
	if arg == "" {
		s.say(s.Words.Say("shell.rename.usage"))
		return
	}
	engine, done := s.Chat, s.Words.Say("shell.rename.done", "title", arg)
	s.changing++
	s.apart(func() change {
		if err := engine.Rename(arg); err != nil {
			return change{err: err}
		}
		return change{said: done}
	})
}

// quit leaves, as two Ctrl+C.
func (s *shell) quit(string) { s.quitting = true }
