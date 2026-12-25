package shell

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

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

// own are the commands of the shell.
var own = map[string]func(*shell, string){
	"copy":     (*shell).copyReply,
	"model":    (*shell).models,
	"effort":   (*shell).efforts,
	"login":    (*shell).login,
	"help":     (*shell).help,
	"sessions": (*shell).sessions,
	"rename":   (*shell).title,
	"exit":     (*shell).quit,
	"update":   (*shell).update,
}

// submit takes a message of the box: a command of the shell runs at once, and
// the rest waits its turn to be sent.
func (s *shell) submit(text string) {
	s.hint = ""
	if s.goOn(text) {
		return
	}
	if name, arg, ok := command(text); ok && own[name] != nil && !strings.Contains(text, "\n") {
		if s.switching && name != "exit" {
			s.box.Restore([]string{text})
			s.hint = s.Words.Say("shell.opening")
			return
		}
		own[name](s, arg)
		return
	}
	s.newer = ""
	s.waiting = append(s.waiting, text)
	s.dispatch()
}

// unsure reports whether a message is a command that is not of the shell: it is
// only sent if the engine offers it.
func unsure(text string) (string, bool) {
	name, _, ok := command(text)
	return name, ok && own[name] == nil
}

// offered are the commands the engine has, asked for before sending one.
type offered struct {
	names []string
	err   error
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
	case slices.Contains(o.names, name):
		engine := s.Chat
		go func() { s.sent <- engine.Send(m.text) }()
	default:
		s.sending = nil
		s.hint = s.Words.Say("shell.unknown_command", "command", name)
		s.restore(m.text)
	}
}

// restore puts back in the box what was not sent, with what waited behind it,
// and reports whether there was any.
func (s *shell) restore(first ...string) bool {
	all := append(first, s.waiting...)
	s.box.Restore(all)
	s.waiting = nil
	return len(all) > 0
}

func (s *shell) help(string) {
	s.pane = &render.Page{Words: s.Words, NoColor: s.NoColor, Title: s.Words.Say("shell.help_title"),
		Lines: strings.Split(s.Words.Say("shell.help"), "\n")} // a row each
}
