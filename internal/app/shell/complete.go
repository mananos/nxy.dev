package shell

import (
	"cmp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/input"
	"github.com/mananos/nxy.dev/v2/internal/shell/match"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
)

// typing reports whether text is a command still being written: a path, with a
// second /, is not one.
func typing(text string) bool { return text == "/" || commandName.MatchString(text) }

// listed are the commands of the shell in the order they are offered.
var listed = []string{"model", "sessions", "copy", "rename", "effort", "memory", "login", "update", "help", "exit"}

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
	read    chan engineCommands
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
	text := s.box.Text()
	if !s.list.on || s.find != nil || s.ask != nil || s.menu != nil || s.pane != nil || s.switching {
		return nil
	}
	if name, arg, ok := argument(text); ok {
		return s.offeringArguments(name, arg)
	}
	if query, ok := s.box.Mention(); ok {
		return s.offeringFiles(query)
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
		add(name, s.Words.Say(own[name].about))
	}
	for _, c := range s.list.engine {
		if _, ok := own[c.Name]; !ok {
			add(c.Name, c.About)
		}
	}
	return best(all)
}

// offeringArguments are the options of name that have arg in what is written for
// them or in what they are called.
func (s *shell) offeringArguments(name, arg string) []suggestion {
	a := s.list.args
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

// projectFiles are the files an @ offers, as last read, and what was last found
// among them.
type projectFiles struct {
	all     []string
	read    chan []string
	reading bool
	at      time.Time // when they were last asked for

	sought bool // found is of query and of these files
	query  string
	found  []suggestion
}

// filesMost are the files in the list: further down it is quicker to write more.
const filesMost = 50

// offeringFiles are the files that have query in their path, those that have it
// in their name first. It is asked many times over for the same, so it is kept.
func (s *shell) offeringFiles(query string) []suggestion {
	f := &s.files
	if f.sought && f.query == query {
		return f.found
	}
	var all []scored
	for _, file := range f.all {
		m, ok := match.Match(query, file)
		if !ok {
			continue
		}
		base := strings.LastIndexByte(file, '/') + 1
		if named, ok := match.Match(query, file[base:]); ok && query != "" {
			before := utf8.RuneCountInString(file[:base])
			for i := range named.At {
				named.At[i] += before
			}
			// above any match that is only of the path
			m = match.Result{Score: named.Score + 10, At: named.At}
		}
		all = append(all, scored{suggestion{ListEntry: render.ListEntry{Name: file, Match: m.At}, key: file, word: file}, m.Score})
	}
	found := best(all)
	f.sought, f.query, f.found = true, query, found[:min(len(found), filesMost)]
	return f.found
}

// readFiles asks apart for the files, if those there are have been there a while.
func (s *shell) readFiles() {
	f := &s.files
	if s.Files == nil || f.reading || !f.at.IsZero() && time.Since(f.at) < filesEvery {
		return
	}
	f.reading, f.at = true, time.Now()
	files, ctx, read := s.Files, s.ctx, f.read
	s.aside(func() { read <- files(ctx) }) // it has room for the only one
}

// filesRead takes them, without the names that would not be seen as they are.
func (s *shell) filesRead(all []string) {
	s.files.all = slices.DeleteFunc(all, func(name string) bool { return strings.ContainsFunc(name, unicode.IsControl) })
	s.files.reading, s.files.sought = false, false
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
	l := &render.List{Selected: s.picked(found)}
	for _, f := range found {
		l.Entries = append(l.Entries, f.ListEntry)
	}
	if name, _, ok := argument(s.box.Text()); ok {
		l.Title, l.Plain, l.Total = s.Words.Say(completable[name]), true, len(s.list.args.options)
		return l
	}
	if _, ok := s.box.Mention(); ok {
		l.Title, l.Plain, l.Total = s.Words.Say("shell.list.files"), true, len(s.files.all)
		return l
	}
	l.Title, l.Total = s.Words.Say("shell.list.title"), len(listed)
	for _, c := range s.list.engine {
		if _, ok := own[c.Name]; !ok {
			l.Total++
		}
	}
	return l
}

// picked is the one the arrows are on. Without one it is the first, or with no
// argument written the one in use, so that Enter changes nothing.
func (s *shell) picked(found []suggestion) int {
	if i := slices.IndexFunc(found, func(f suggestion) bool { return f.key == s.list.picked }); i >= 0 {
		return i
	}
	if _, arg, ok := argument(s.box.Text()); ok && arg == "" {
		return max(slices.IndexFunc(found, func(f suggestion) bool { return f.option.entry.Current }), 0)
	}
	return 0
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
	n := len(found)
	if n == 0 {
		return false
	}
	at := s.picked(found)
	chosen := found[at]
	command, _, following := argument(s.box.Text())
	_, mentioning := s.box.Mention()
	switch {
	case k.Kind == input.Up:
		s.list.picked = found[(at+n-1)%n].key
	case k.Kind == input.Down:
		s.list.picked = found[(at+1)%n].key
	case mentioning && !following:
		s.list.picked, s.list.on = "", false
		path := chosen.word
		if strings.ContainsFunc(path, unicode.IsSpace) {
			path = `"` + path + `"`
		}
		s.box.Name(path)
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
		if text, ok := s.box.Handle(k); ok {
			// what the list of the command would run, which the loop does; the
			// rest is set as the command with its argument
			if then := chosen.option.then; then != nil {
				s.unhint()
				then(s)
			} else {
				s.submit(text, false)
			}
		}
	default:
		s.list.on = false
		if own[chosen.word].needs {
			s.box.Replace("/" + chosen.word + " ")
			break
		}
		s.box.Replace("/" + chosen.word)
		if text, ok := s.box.Handle(k); ok {
			s.submit(text, false)
		}
	}
	return true
}

// completeArguments asks apart for the options of the command whose argument is
// being written, and drops them once it is not. It runs after the keys that came
// together, so that a command written and sent at once asks for nothing.
func (s *shell) completeArguments() {
	name, _, ok := argument(s.box.Text())
	if a := s.list.args; a != nil && (!ok || a.name != name) {
		s.list.args = nil
	}
	if !ok || s.list.args != nil || !s.list.on || s.ask != nil || s.menu != nil || s.switching {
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

// wrote follows the box after a key that was for it: what is written opens the
// list, and a message gone back to, or one sent, does not.
func (s *shell) wrote(k input.Key, before string) {
	now := s.box.Text()
	if now == before {
		return
	}
	s.list.picked = ""
	if k.Kind == input.Up || k.Kind == input.Down || k.Kind == input.Enter {
		s.list.on = false
		return
	}
	opened := s.list.on && typing(before)
	s.list.on = true
	if _, ok := s.box.Mention(); ok {
		s.readFiles()
	}
	if !opened && typing(now) {
		s.readCommands()
	}
}

// readCommands asks apart for the commands of the engine, one read at a time.
func (s *shell) readCommands() {
	if s.list.reading || s.switching {
		return
	}
	s.list.reading = true
	engine, of, read := s.Chat, s.list.of, s.list.read
	s.aside(func() {
		commands, err := engine.Commands()
		read <- engineCommands{of, commands, err} // it has room for the only one
	})
}

// commandsRead takes what came of reading them. Without them there are only
// those of the shell.
func (s *shell) commandsRead(c engineCommands) {
	s.list.reading = false
	if c.of == s.list.of && c.err == nil {
		s.list.engine = c.commands
	}
}
