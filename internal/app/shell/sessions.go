package shell

import (
	"context"

	"github.com/mananos/nxy.dev/v2/internal/shell/render"
)

// sessions lists the saved conversations, to go on with another.
func (s *shell) sessions(arg string) {
	store, current := s.Sessions, s.ID
	if store == nil {
		s.hint = s.Words.Say("shell.sessions.none")
		return
	}
	said := s.Words
	s.open(render.MenuSessions, said.Say("shell.menu.session"), "", func() ([]option, error) {
		entries, err := store.List()
		var out []option
		for _, e := range entries {
			if !choosable(e) {
				continue
			}
			id := e.Header.ID
			what := e.Summary.Title()
			if e.Err != nil {
				what = said.Say("shell.sessions.unreadable", "id", id, "why", e.Err)
			}
			out = append(out, option{
				entry: render.MenuEntry{Text: e.Summary.Updated.Local().Format("2006-01-02 15:04") + "  " + what, Current: id == current},
				value: id,
				then:  func(s *shell) { s.switchTo(id) },
			})
		}
		return out, err
	}, nil)
	s.menu.filter = arg
}

// switchTo goes on with another saved conversation, unless this one has
// something going on, which changing would lose.
func (s *shell) switchTo(id string) {
	switch {
	case id == s.ID:
		return
	case s.chat.Turn.Running || s.sending != nil || len(s.waiting) > 0 || s.stopping || s.changing > 0 || s.ask != nil:
		s.hint = s.Words.Say("shell.sessions.busy")
		return
	}
	// the one going on is closed by the switch: that is not a failure to save it
	s.unfollow()
	s.records, s.switching = nil, true
	s.changing++
	s.hint = s.Words.Say("shell.opening")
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
	s.switching, s.hint = false, ""
	if c.err != nil {
		s.hint = s.failure(c.err)
		s.follow(s.last) // what came meanwhile is not lost
		s.restore()
		return
	}
	o := c.opened
	s.painter.Reset()
	s.Chat, s.ID = o.Chat, o.ID
	s.rejected, s.unusable = "", o.Missing
	s.chat, s.last = o.Chat.Snapshot()
	s.heading = o.Chat.Title()
	s.painter.Note(s.chat)
	s.follow(s.last)
	s.ask, s.answered, s.menu = nil, nil, nil
	s.noProvider, s.pick = false, false
	if o.NoProvider { // the list to sign in goes before the one of the models
		s.restore() // what was written meanwhile has no provider to go to
		s.resumed(false, "")
		s.offerLogin(false, o.Asked)
	} else {
		s.resumed(o.Missing, o.Asked)
	}
	if o.Warning != nil {
		s.hint = s.failure(o.Warning)
	}
}

// follow takes the records of the conversation saved after from.
func (s *shell) follow(from int) {
	ctx, cancel := context.WithCancel(s.ctx)
	s.unfollow, s.records = cancel, s.Chat.Follow(ctx, from)
}

// title names the conversation.
func (s *shell) title(arg string) {
	if arg == "" {
		s.hint = s.Words.Say("shell.rename.usage")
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
