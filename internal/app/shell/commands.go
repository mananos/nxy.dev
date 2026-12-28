package shell

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/input"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// commandName is what the first word of a command looks like: a path is not one.
var commandName = regexp.MustCompile(`^/[\p{L}\p{N}_.:-]+$`)

// command splits a message that is a command in its name and its argument.
func command(text string) (name, arg string, ok bool) {
	first, rest := text, ""
	if i := strings.IndexFunc(text, unicode.IsSpace); i >= 0 {
		first, rest = text[:i], strings.TrimSpace(text[i:])
	}
	if !commandName.MatchString(first) {
		return "", "", false
	}
	return first[1:], rest, true
}

// ownCommand is one of the commands of the shell.
type ownCommand struct {
	run   func(*shell, string)
	about string // the key of what it does
	needs bool   // it lacks something that has to be written
}

// own are the commands of the shell.
var own = map[string]ownCommand{
	"compact":  {run: (*shell).compact, about: "shell.command.compact"},
	"copy":     {run: (*shell).copyReply, about: "shell.command.copy"},
	"model":    {run: (*shell).models, about: "shell.command.model"},
	"effort":   {run: (*shell).efforts, about: "shell.command.effort"},
	"mode":     {run: (*shell).modes, about: "shell.command.mode"},
	"login":    {run: (*shell).login, about: "shell.command.login"},
	"help":     {run: (*shell).help, about: "shell.command.help"},
	"sessions": {run: (*shell).sessions, about: "shell.command.sessions"},
	"rename":   {run: (*shell).title, about: "shell.command.rename", needs: true},
	"memory":   {run: (*shell).remember, about: "shell.command.memory"},
	"config":   {run: (*shell).configure, about: "shell.command.config"},
	"exit":     {run: (*shell).quit, about: "shell.command.exit"},
	"update":   {run: (*shell).update, about: "shell.command.update"},
}

// submit takes a message of the box: a command of the shell runs at once, and
// the rest waits its turn to be sent; later, for the running turn to end.
func (s *shell) submit(d input.Draft, later bool) {
	s.unhint()
	if name, arg, ok := command(d.Text); ok && own[name].run != nil && !strings.Contains(d.Text, "\n") {
		switch {
		case s.feed.switching && name != "exit":
			s.box.Restore([]input.Draft{d})
			s.underWay(s.Words.Say("shell.opening"))
		case len(d.Images) > 0:
			s.box.Restore([]input.Draft{d})
			s.warn(s.Words.Say("shell.image.command", "command", name))
		default:
			own[name].run(s, arg)
		}
		return
	}
	// messages that came back together may add up to too much
	if s.pics.over(d.Images) {
		s.box.Restore([]input.Draft{d})
		s.warn(s.Words.Say("shell.image.too_much", "max", s.pics.most>>20))
		return
	}
	s.installs.newer = ""
	if e := s.msgs.edit; e != nil && !e.taking { // it is what was being changed
		s.msgs.edit = nil
	}
	s.msgs.add(d, later)
	s.dispatch()
}

// unsure reports whether a message is a command that is not of the shell: it is
// only sent if the engine offers it.
func unsure(text string) (string, bool) {
	name, _, ok := command(text)
	return name, ok && own[name].run == nil
}

// offered are the commands the engine has, asked for before sending one.
type offered struct {
	commands []chat.CommandInfo
	err      error
}

// checked sends the command on its way if the engine offers it, and gives it
// back to the box if nobody knows it.
func (s *shell) checked(o offered) {
	m := s.msgs.sending
	name, _ := unsure(m.draft.Text)
	switch {
	case m.stopped:
		s.delivered(words.NewFault("shell.turn.stopped"))
	case o.err != nil:
		s.delivered(o.err)
	case has(o.commands, name):
		s.send(m)
	default:
		dropped := s.msgs.drop()
		s.warn(s.Words.Say("shell.unknown_command", "command", name))
		s.restore(dropped)
	}
}

// has reports whether the engine offers a command.
func has(commands []chat.CommandInfo, name string) bool {
	return slices.ContainsFunc(commands, func(c chat.CommandInfo) bool { return c.Name == name })
}

// restore puts back in the box what was not sent, with what waited behind it,
// and reports whether there was any.
func (s *shell) restore(first ...input.Draft) bool {
	all := s.msgs.takeBack(first...)
	s.box.Restore(all)
	return len(all) > 0
}

// give sends m the way it was asked for.
func give(engine Chat, m *message) error {
	if m.later {
		return engine.SendLater(m.draft.Text, drafted(m.draft)...)
	}
	return engine.Send(m.draft.Text, drafted(m.draft)...)
}

func (s *shell) help(string) {
	s.pane = &render.Page{Words: s.Words, NoColor: s.NoColor, Title: s.Words.Say("shell.help_title"),
		Lines: strings.Split(s.Words.Say("shell.help"), "\n"), Columns: true}
}
