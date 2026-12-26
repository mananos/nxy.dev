package shell

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/mananos/nxy.dev/v2/internal/chat"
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
	"login":    {run: (*shell).login, about: "shell.command.login"},
	"help":     {run: (*shell).help, about: "shell.command.help"},
	"sessions": {run: (*shell).sessions, about: "shell.command.sessions"},
	"rename":   {run: (*shell).title, about: "shell.command.rename", needs: true},
	"memory":   {run: (*shell).remember, about: "shell.command.memory"},
	"exit":     {run: (*shell).quit, about: "shell.command.exit"},
	"update":   {run: (*shell).update, about: "shell.command.update"},
}

// submit takes a message of the box: a command of the shell runs at once, and
// the rest waits its turn to be sent; later, for the running turn to end.
func (s *shell) submit(text string, later bool) {
	s.unhint()
	if name, arg, ok := command(text); ok && own[name].run != nil && !strings.Contains(text, "\n") {
		if s.switching && name != "exit" {
			s.box.Restore([]string{text})
			s.underWay(s.Words.Say("shell.opening"))
			return
		}
		own[name].run(s, arg)
		return
	}
	s.newer = ""
	s.waiting = append(s.waiting, message{text: text, later: later})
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
	m := s.sending
	name, _ := unsure(m.text)
	switch {
	case m.stopped:
		s.delivered(words.NewFault("shell.turn.stopped"))
	case o.err != nil:
		s.delivered(o.err)
	case has(o.commands, name):
		engine := s.Chat
		s.aside(func() { s.sent <- give(engine, m) })
	default:
		s.sending = nil
		if s.coming == m {
			s.expectNo()
		}
		s.warn(s.Words.Say("shell.unknown_command", "command", name))
		s.restore(m.text)
	}
}

// has reports whether the engine offers a command.
func has(commands []chat.CommandInfo, name string) bool {
	return slices.ContainsFunc(commands, func(c chat.CommandInfo) bool { return c.Name == name })
}

// restore puts back in the box what was not sent, with what waited behind it,
// and reports whether there was any.
func (s *shell) restore(first ...string) bool {
	all := append(first, texts(s.waiting)...)
	s.box.Restore(all)
	s.waiting = nil
	return len(all) > 0
}

// texts are those of the messages.
func texts(messages []message) (out []string) {
	for _, m := range messages {
		out = append(out, m.text)
	}
	return out
}

// give sends m the way it was asked for.
func give(engine Chat, m *message) error {
	if m.later {
		return engine.SendLater(m.text)
	}
	return engine.Send(m.text)
}

func (s *shell) help(string) {
	s.pane = &render.Page{Words: s.Words, NoColor: s.NoColor, Title: s.Words.Say("shell.help_title"),
		Lines: strings.Split(s.Words.Say("shell.help"), "\n"), Columns: true}
}
