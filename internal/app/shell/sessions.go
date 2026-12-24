package shell

import (
	"context"

	"github.com/mananos/nxy.dev/v2/internal/shell/render"
)

const noSessions = "Acá no hay charlas guardadas."

// sessions lists the saved conversations, to go on with another.
func (s *shell) sessions(arg string) {
	store, current := s.Sessions, s.ID
	if store == nil {
		s.hint = noSessions
		return
	}
	s.open("Elegí la charla", "", func() ([]option, error) {
		entries, err := store.List()
		var out []option
		for _, e := range entries {
			if !choosable(e) {
				continue
			}
			id := e.Header.ID
			what := e.Summary.Title()
			if e.Err != nil {
				what = id + " · no se puede leer: " + e.Err.Error()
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
		s.hint = "Está trabajando: esperá a que termine o frenalo con Esc antes de cambiar de charla."
		return
	}
	// the one going on is closed by the switch: that is not a failure to save it
	s.unfollow()
	s.records, s.switching = nil, true
	s.changing++
	s.hint = "Abriendo la charla…"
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
	s.before += s.painter.Close(s.chat, s.cols)
	s.painter.Reset()
	s.Chat, s.ID = o.Chat, o.ID
	s.chat, s.last = o.Chat.Snapshot()
	s.follow(s.last)
	s.ask, s.answered, s.menu = nil, nil, nil
	if o.Warning != nil {
		s.hint = s.failure(o.Warning)
	}
	s.resumed(o.Missing, o.Asked)
}

// follow takes the records of the conversation saved after from.
func (s *shell) follow(from int) {
	ctx, cancel := context.WithCancel(s.ctx)
	s.unfollow, s.records = cancel, s.Chat.Follow(ctx, from)
}

// title names the conversation.
func (s *shell) title(arg string) {
	if arg == "" {
		s.hint = "Escribí el nombre: /rename nombre"
		return
	}
	engine := s.Chat
	s.changing++
	s.apart(func() change {
		if err := engine.Rename(arg); err != nil {
			return change{err: err}
		}
		return change{said: "La charla ahora se llama «" + arg + "»."}
	})
}

// quit leaves, as two Ctrl+C.
func (s *shell) quit(string) { s.quitting = true }
