package shell

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/input"
	"github.com/mananos/nxy.dev/v2/internal/shell/match"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// typing reports whether text is a command still being written: a path, with a
// second /, is not one.
func typing(text string) bool { return text == "/" || commandName.MatchString(text) }

// listed are the commands of the shell in the order they are offered.
var listed = []string{"model", "sessions", "copy", "rename", "effort", "mode", "memory", "login", "update", "help", "exit"}

// completable are the commands whose argument is completed, each with the key of
// the title of its list.
var completable = map[string]string{
	"model": "shell.list.models", "effort": "shell.list.efforts",
	"sessions": "shell.list.sessions", "login": "shell.list.providers",
}

// argument splits what is written when it is what follows one of completable.
func argument(text string) (name, arg string, ok bool) {
	first, arg, ok := strings.Cut(text, " ")
	name, slash := strings.CutPrefix(first, "/")
	if !ok || !slash || completable[name] == "" || strings.Contains(arg, "\n") {
		return "", "", false
	}
	return name, strings.TrimSpace(arg), true
}

// arguments are the options of one command, asked for once while what follows it
// is written.
type arguments struct {
	name    string
	options []option
}

// suggestion is one entry of the list.
type suggestion struct {
	render.ListEntry
	key    string  // what tells it from the others
	word   string  // what is written in the box for it
	option *option // of an argument, nil for a command
}

// completion is the list of commands, of what follows one or of files, over the
// box.
type completion struct {
	on     bool   // what is in the box was written, and the list was not closed
	picked string // the one the arrows are on; empty for the first

	engine  []chat.CommandInfo // the commands of the engine, as last read
	reading bool
	of      int // counts the conversations: what was read of another is dropped

	args *arguments // of the command written, nil if none
}

type engineCommands struct {
	of       int
	commands []chat.CommandInfo
	err      error
}

// offering are the entries that go with what is written, the best first; none
// if the list is not open.
func (s *shell) offering() []suggestion {
	if !s.list.on || s.find.on() || s.asks.current != nil || s.menu.open != nil || s.pane != nil || s.feed.switching {
		return nil
	}
	text := s.box.Text()
	if _, _, following := argument(text); !following {
		if query, ok := s.box.Mention(); ok {
			return s.files.offering(query)
		}
	}
	return s.list.offering(text, s.Words)
}

// offering are the options of the command whose argument is written in text, or
// the commands that go with it.
func (c *completion) offering(text string, said *words.Words) []suggestion {
	if name, arg, ok := argument(text); ok {
		return c.offeringArguments(name, arg)
	}
	if !typing(text) {
		return nil
	}
	var all []scored
	add := func(name, about string) {
		if m, ok := match.Match(text[1:], name); ok {
			all = append(all, scored{suggestion{ListEntry: render.ListEntry{Name: name, About: about, Match: m.At}, key: name, word: name}, m.Score})
		}
	}
	for _, name := range listed {
		add(name, said.Say(own[name].about))
	}
	for _, e := range c.engine {
		if _, ok := own[e.Name]; !ok {
			add(e.Name, e.About)
		}
	}
	return best(all)
}

// offeringArguments are the options of name that have arg in what is written for
// them or in what they are called.
func (c *completion) offeringArguments(name, arg string) []suggestion {
	a := c.args
	if a == nil || a.name != name {
		return nil
	}
	var all []scored
	for i := range a.options {
		o := &a.options[i]
		word, about := o.value, o.entry.Text
		if name == "sessions" { // by their name, the id says nothing
			date, title, _ := strings.Cut(o.entry.Text, "  ")
			word, about = title, date
		}
		if about == word {
			about = ""
		}
		m, ok := match.Match(arg, word)
		if name != "sessions" {
			if other, found := match.Match(arg, about); found && (!ok || other.Score > m.Score) {
				m, ok = match.Result{Score: other.Score}, true
			}
		}
		if ok {
			all = append(all, scored{suggestion{ListEntry: render.ListEntry{Name: word, About: about, Match: m.At}, key: o.value, word: word, option: o}, m.Score})
		}
	}
	return best(all)
}

// readFiles asks apart for the files, if they are due.
func (s *shell) readFiles() {
	if s.Files == nil || !s.files.due(time.Now()) {
		return
	}
	files := s.Files
	s.aside(func(ctx context.Context, back comeBack) {
		all := files.List(ctx)
		back(drawn(func(s *shell) { s.files.took(all) }))
	})
}

// scored is a suggestion with how well it matches.
type scored struct {
	suggestion
	score int
}

func best(all []scored) []suggestion {
	slices.SortStableFunc(all, func(a, b scored) int { return cmp.Compare(b.score, a.score) })
	var out []suggestion
	for _, f := range all {
		out = append(out, f.suggestion)
	}
	return out
}

// listView is what is drawn of the list, nil if it is not open.
func (s *shell) listView() *render.List {
	found := s.offering()
	if len(found) == 0 {
		return nil
	}
	text := s.box.Text()
	l := &render.List{Selected: s.list.marked(found, text)}
	for _, f := range found {
		l.Entries = append(l.Entries, f.ListEntry)
	}
	if name, _, ok := argument(text); ok {
		l.Title, l.Plain, l.Total = s.Words.Say(completable[name]), true, len(s.list.args.options)
		return l
	}
	if _, ok := s.box.Mention(); ok {
		l.Title, l.Plain, l.Total = s.Words.Say("shell.list.files"), true, len(s.files.all)
		return l
	}
	l.Title, l.Total = s.Words.Say("shell.list.title"), s.list.commandCount()
	return l
}

// commandCount are the commands there are to offer.
func (c *completion) commandCount() int {
	n := len(listed)
	for _, e := range c.engine {
		if _, ok := own[e.Name]; !ok {
			n++
		}
	}
	return n
}

// marked is the one of found the arrows are on. Without one it is the first, or
// with no argument written in text the one in use, so that Enter changes
// nothing.
func (c *completion) marked(found []suggestion, text string) int {
	if i := slices.IndexFunc(found, func(f suggestion) bool { return f.key == c.picked }); i >= 0 {
		return i
	}
	if _, arg, ok := argument(text); ok && arg == "" {
		return max(slices.IndexFunc(found, func(f suggestion) bool { return f.option.entry.Current }), 0)
	}
	return 0
}

// move takes the arrows step away from at, going around.
func (c *completion) move(found []suggestion, at, step int) {
	n := len(found)
	c.picked = found[(at+step+n)%n].key
}

// listKey gives a key to the list. It reports false for a key that is for the
// box, as all of them are when nothing matches.
func (s *shell) listKey(k input.Key) bool {
	switch k.Kind {
	case input.Up, input.Down, input.Tab, input.Enter:
	default:
		return false
	}
	found := s.offering()
	if len(found) == 0 {
		return false
	}
	at := s.list.marked(found, s.box.Text())
	chosen := found[at]
	command, _, following := argument(s.box.Text())
	_, mentioning := s.box.Mention()
	switch {
	case k.Kind == input.Up:
		s.list.move(found, at, -1)
	case k.Kind == input.Down:
		s.list.move(found, at, 1)
	case mentioning && !following:
		s.list.picked, s.list.on = "", false
		written := chosen.word
		if strings.ContainsFunc(written, unicode.IsSpace) {
			written = `"` + written + `"`
		}
		if input.ImageName.MatchString(chosen.word) {
			s.attachFile(chosen.word, written)
			break
		}
		s.box.Name(written)
	case k.Kind == input.Tab && following:
		s.list.picked = chosen.key
		s.box.Replace("/" + command + " " + chosen.word)
	case k.Kind == input.Tab:
		s.list.picked = ""
		s.list.on = completable[chosen.word] != "" // what follows it is offered next
		s.box.Replace("/" + chosen.word + " ")
	case following:
		s.list.on = false
		s.box.Replace("/" + command + " " + chosen.word)
		if sent, ok := s.box.Handle(k); ok {
			// what the list of the command would run, which the loop does; the
			// rest is set as the command with its argument
			if then := chosen.option.then; then != nil {
				s.unhint()
				then(s)
			} else {
				s.submit(sent, false)
			}
		}
	default:
		s.list.on = false
		if own[chosen.word].needs {
			s.box.Replace("/" + chosen.word + " ")
			break
		}
		s.box.Replace("/" + chosen.word)
		if sent, ok := s.box.Handle(k); ok {
			s.submit(sent, false)
		}
	}
	return true
}

// completeArguments asks apart for the options of the command whose argument is
// being written, and drops them once it is not. It runs after the keys that came
// together, so that a command written and sent at once asks for nothing.
func (s *shell) completeArguments() {
	name, ok := s.list.wantArguments(s.box.Text())
	if !ok || s.asks.current != nil || s.menu.open != nil || s.feed.switching {
		return
	}
	var list func() ([]option, error)
	switch name {
	case "model":
		list = s.modelOptions("")
	case "effort":
		list = s.effortOptions()
	case "sessions":
		if s.Sessions == nil {
			return
		}
		list = s.sessionOptions()
	case "login":
		if s.Login == nil || s.busy() {
			return
		}
		list = s.loginOptions()
	}
	a := &arguments{name: name}
	s.list.args = a
	s.apart(func() change {
		options, err := list()
		if err != nil {
			options = nil // the command says why when it is sent
		}
		return change{args: a, loaded: options}
	})
}

// wantArguments drops the options of a command that is no longer written in
// text, and reports whether those of name are to be asked for.
func (c *completion) wantArguments(text string) (name string, ok bool) {
	name, _, ok = argument(text)
	if c.args != nil && (!ok || c.args.name != name) {
		c.args = nil
	}
	return name, ok && c.args == nil && c.on
}

// loaded takes the options read for a, unless its command is no longer written.
func (c *completion) loaded(a *arguments, options []option) {
	if a == c.args {
		a.options = options
	}
}

// wrote follows the box after a key that was for it.
func (s *shell) wrote(k input.Key, before string) {
	now := s.box.Text()
	commands := s.list.wrote(k.Kind, before, now)
	if now != before && s.list.on {
		if _, ok := s.box.Mention(); ok {
			s.readFiles()
		}
	}
	if commands {
		s.readCommands()
	}
}

// wrote takes what is in the box after a key of kind, before and now: what is
// written opens the list, and a message gone back to, or one sent, does not. It
// reports whether the commands of the engine are to be read, as it opens on one.
func (c *completion) wrote(kind input.Kind, before, now string) (commands bool) {
	if now == before {
		return false
	}
	c.picked = ""
	if kind == input.Up || kind == input.Down || kind == input.Enter {
		c.on = false
		return false
	}
	opened := c.on && typing(before)
	c.on = true
	return !opened && typing(now)
}

// readCommands asks apart for the commands of the engine, one read at a time.
func (s *shell) readCommands() {
	if s.feed.switching {
		return
	}
	of, ok := s.list.wantCommands()
	if !ok {
		return
	}
	engine := s.Chat
	s.aside(func(_ context.Context, back comeBack) {
		commands, err := engine.Commands()
		back(drawn(func(s *shell) { s.list.commandsRead(engineCommands{of, commands, err}) }))
	})
}

// wantCommands reports whether no read of the commands is under way, and from
// then on one is. of is the conversation they are read of.
func (c *completion) wantCommands() (of int, ok bool) {
	if c.reading {
		return 0, false
	}
	c.reading = true
	return c.of, true
}

// commandsRead takes what came of reading them. Without them there are only
// those of the shell.
func (c *completion) commandsRead(read engineCommands) {
	c.reading = false
	if read.of == c.of && read.err == nil {
		c.engine = read.commands
	}
}

// another forgets what was of the conversation that was left.
func (c *completion) another() { c.engine, c.args, c.of = nil, nil, c.of+1 }
