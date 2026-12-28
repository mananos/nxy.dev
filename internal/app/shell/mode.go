package shell

import (
	"cmp"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
)

// The mode of the conversation: how much of what the engine does is asked. Only
// the person changes it, with /mode.

// mode is the one of the conversation going on.
func (s *shell) mode() chat.Mode { return cmp.Or(s.picked, s.Modes.Start, chat.ModeManual) }

// modes lists them, or with the id of one chooses it at once.
func (s *shell) modes(arg string) {
	options := s.modeOptions()
	for _, o := range options {
		if strings.EqualFold(arg, o.value) {
			s.take(o, false)
			return
		}
	}
	list := &picker{kind: render.MenuMode, title: s.Words.Say("shell.menu.mode"), options: options}
	list.current()
	s.menu.show(list)
	if arg != "" {
		s.warn(s.Words.Say("shell.mode.unknown", "mode", arg))
	}
}

// modeOptions are the four of them, with what each does.
func (s *shell) modeOptions() []option {
	said, engine, keep, used := s.Words, s.Chat, s.Modes.Keep, s.mode()
	about := map[chat.Mode]string{
		chat.ModeManual:  said.Say("shell.mode.manual.about"),
		chat.ModeDynamic: said.Say("shell.mode.dynamic.about"),
		chat.ModeAuto:    said.Say("shell.mode.auto.about"),
		chat.ModeYolo:    said.Say("shell.mode.yolo.about"),
	}
	var out []option
	for _, m := range []chat.Mode{chat.ModeManual, chat.ModeDynamic, chat.ModeAuto, chat.ModeYolo} {
		name := render.ModeName(said, m)
		out = append(out, option{
			entry:    render.MenuEntry{Text: name, About: about[m], Current: m == used},
			value:    string(m),
			set:      func() error { return engine.SetMode(m) },
			keepable: keep != nil,
			// it runs apart, once the engine took it
			after: func(kept bool) change {
				var note string
				switch {
				case keep == nil:
				case !kept: // never saved without asking for it, not even the first time
					note = said.Say("shell.mode.once", "what", name)
				default:
					if err := keep(m); err != nil {
						note = said.Say("shell.mode.unkept", "why", said.Error(err))
					} else {
						note = said.Say("shell.mode.kept", "what", name)
					}
				}
				if m == chat.ModeAuto { // a line of its own: there is one hint
					note = strings.TrimPrefix(note+"\n"+said.Say("shell.mode.auto.cost"), "\n")
				}
				return change{then: func(s *shell) {
					s.picked = m
					if note != "" {
						s.say(note)
					}
				}}
			},
		})
	}
	return out
}
