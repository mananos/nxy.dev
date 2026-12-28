package shell

import (
	"context"
	"slices"

	"github.com/mananos/nxy.dev/v2/internal/shell/input"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// removal is the question before deleting the conversation of a list.
type removal struct {
	id, name string
	yes      bool // no is the one marked at first
}

// view adds the question and its keys to what is drawn of a list.
func (r *removal) view(v *render.Menu, said *words.Words) {
	marked := 1
	if r.yes {
		marked = 0
	}
	v.Ask = &render.MenuAsk{
		Question: said.Say("shell.sessions.delete.ask", "name", r.name),
		Note:     said.Say("shell.sessions.delete.note"),
		Options:  []string{said.Say("shell.sessions.delete.yes"), said.Say("shell.sessions.delete.no")},
		Marked:   marked,
	}
	v.Help = said.Say("shell.sessions.delete.keys")
}

// unask takes back the question of the open list, and reports whether there was
// one.
func (m *menu) unask() bool {
	if m.open == nil || m.open.asking == nil {
		return false
	}
	m.open.asking = nil
	return true
}

// deleteKey takes the key that deletes a conversation of the list and those of
// its question, which takes them all while it is asked.
func (s *shell) deleteKey(k input.Key) bool {
	p := s.menu.open
	if p == nil {
		return false
	}
	if a := p.asking; a != nil {
		switch k.Kind {
		case input.Up:
			a.yes = true
		case input.Down:
			a.yes = false
		case input.Enter:
			p.asking = nil
			if a.yes {
				s.remove(p, a.id, a.name)
			}
		}
		return true
	}
	if k.Kind != input.Delete || p.kind != render.MenuSessions {
		return false
	}
	shown := p.shown()
	if p.selected >= len(shown) || shown[p.selected].name == "" {
		return true
	}
	chosen := shown[p.selected]
	if chosen.value == s.ID {
		s.warn(s.Words.Say("shell.sessions.delete.open"))
		return true
	}
	p.asking = &removal{id: chosen.value, name: chosen.name}
	return true
}

// remove deletes a conversation apart and reads the list p again.
func (s *shell) remove(p *picker, id, name string) {
	s.underWay(s.Words.Say("shell.sessions.delete.deleting"))
	store, list := s.Sessions, s.sessionOptions()
	s.aside(func(_ context.Context, back comeBack) {
		warning, err := store.Delete(id)
		var options []option
		var unlisted error
		if err == nil {
			options, unlisted = list()
		}
		back(drawn(func(s *shell) {
			if err != nil {
				s.warn(s.Words.Say("shell.sessions.delete.failed", "name", name, "why", s.failure(err)))
				return
			}
			s.recents.list = slices.DeleteFunc(s.recents.list, func(r recent) bool { return r.id == id })
			if s.menu.open == p {
				p.reload(options, id, unlisted)
			}
			if warning != nil {
				s.warn(s.Words.Say("shell.sessions.delete.kept", "name", name, "why", s.failure(warning)))
				return
			}
			s.say(s.Words.Say("shell.sessions.delete.done", "name", name))
		}))
	})
}

// reload takes what is listed after deleting gone, and stays where it was. If it
// could not be read, only that one is taken out.
func (p *picker) reload(options []option, gone string, err error) {
	if err != nil {
		options = slices.DeleteFunc(p.options, func(o option) bool { return o.value == gone })
	}
	p.options, p.asking = options, nil
	p.selected = max(min(p.selected, len(p.shown())-1), 0)
}
