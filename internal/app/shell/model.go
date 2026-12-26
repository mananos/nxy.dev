package shell

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/input"
	"github.com/mananos/nxy.dev/v2/internal/shell/match"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// picker is the list that takes the keys, if any.
type picker struct {
	kind    render.MenuKind
	title   string
	options []option
	// search is what the row of the search says while empty; a list without it
	// is not searched, and writing does nothing
	search string
	filter string
	// selected is one of the options that pass the filter.
	selected int
	loading  bool
	// start is the value a list offered by itself starts on, the first if it has
	// none such; nil otherwise.
	start func() string
	moved bool // the person moved or filtered: it stays where it is
	// closed, if set, runs when the list is closed without choosing.
	closed func(*shell)
}

// stand selects the value the list starts on.
func (p *picker) stand() {
	value := p.start()
	p.selected = max(slices.IndexFunc(p.shown(), func(o option) bool { return o.value == value }), 0)
}

// option is one that can be chosen.
type option struct {
	entry render.MenuEntry
	value string       // what names it in the argument of a command
	set   func() error // chooses it
	then  func(*shell) // or this, which the loop runs, instead of set
	// of a model of /model: it can be kept for the new chats, and these are its
	// levels, nil if not known
	model  bool
	effort *efforts
}

// efforts are the levels of a model in /model.
type efforts struct {
	levels []string
	marked int // the one to choose it with; -1 leaves the one the model brings
	set    func(string) error
}

// level is the one marked, empty if none is.
func (e *efforts) level() string {
	if e == nil || e.marked < 0 {
		return ""
	}
	return e.levels[e.marked]
}

// move marks the level that is step away, and the first or the last one if none
// was.
func (e *efforts) move(step int) {
	switch {
	case e == nil:
	case e.marked < 0 && step < 0:
		e.marked = len(e.levels) - 1
	default:
		e.marked = max(min(e.marked+step, len(e.levels)-1), 0)
	}
}

// change is what came of asking the engine for a list, or for a change.
type change struct {
	err      error
	list     *picker      // the one that was asked for
	args     *arguments   // or what is completed with them
	loaded   []option     // its options
	missed   *picker      // to choose from: the argument named none
	why      string       // of missed
	said     string       // of what was done
	opened   *Opened      // the conversation switched to
	switched bool         // it is what came of a switch
	then     func(*shell) // what is left to do, which the loop runs
}

// apart runs a request about the model after the ones before it, so that the
// levels and the changes are those of the model chosen last.
func (s *shell) apart(run func() change) {
	before, done := s.requested, make(chan struct{})
	s.requested = done
	s.aside(func() {
		defer close(done)
		if before != nil {
			select {
			case <-before:
			case <-s.gone:
				return
			}
		}
		select {
		case s.changes <- run():
		case <-s.gone:
		}
	})
}

// open shows a list, or with the value of one of its options chooses it at once.
// Messages wait for a change, so that they go with what was chosen.
func (s *shell) open(kind render.MenuKind, title, search, value string, list func() ([]option, error), miss func(*picker) string) {
	p := &picker{kind: kind, title: title, search: search}
	if value == "" {
		p.loading, s.menu = true, p
		s.apart(func() change {
			options, err := list()
			return change{err: err, list: p, loaded: options}
		})
		return
	}
	s.changing++
	apply := s.applier()
	s.apart(func() change {
		options, err := list()
		if err != nil {
			return change{err: err}
		}
		if i := slices.IndexFunc(options, func(o option) bool { return o.value == value }); i >= 0 {
			if then := options[i].then; then != nil {
				return change{then: then}
			}
			return apply(options[i], false)
		}
		p.options = options
		return change{missed: p, why: miss(p)}
	})
}

// models lists the models by provider, each with its levels, and last the
// providers that have to be signed in to.
func (s *shell) models(arg string) {
	title, search := s.Words.Say("shell.menu.model"), s.Words.Say("shell.menu.search.model")
	s.open(render.MenuModel, title, search, arg, s.modelOptions(arg), func(p *picker) string {
		p.filter = arg
		return ""
	})
}

// modelOptions reads the options of models for arg.
func (s *shell) modelOptions(arg string) func() ([]option, error) {
	current, effort, engine, said := s.chat.Model, s.chat.Effort, s.Chat, s.Words
	// signing in is refused while something is going on
	signIn := arg == "" && s.Login != nil && !s.busy()
	// what the providers are called, kept from the last time they were listed
	called := &s.providerNames
	reload := func() error { return nil }
	if signIn {
		reload = s.reload()
	}
	return func() ([]option, error) {
		if err := reload(); err != nil {
			return nil, err
		}
		models, err := engine.Models()
		models = slices.Clone(models)
		slices.SortStableFunc(models, func(a, b chat.ModelInfo) int { return cmp.Compare(a.Provider, b.Provider) })
		var providers []chat.Provider
		if err == nil && signIn {
			// without the list there are none to sign in to: the models are what
			// was asked for
			if listed, unlisted := engine.Providers(""); unlisted == nil {
				providers = listed
				for _, p := range providers {
					called.Store(p.ID, p.Name)
				}
			}
		}
		var out []option
		names := shortNames(models)
		for _, m := range models {
			value := m.Provider + "/" + m.ID
			group := m.Provider
			if name, _ := called.Load(m.Provider); name != nil && name != "" {
				group = name.(string)
			}
			out = append(out, option{
				entry:  render.MenuEntry{Group: group, Text: names[value], Current: value == current},
				value:  value,
				set:    func() error { return engine.SetModel(m.Provider, m.ID) },
				model:  true,
				effort: levelsOf(m, effort, engine.SetEffort),
			})
		}
		if err == nil && signIn {
			out = append(out, signedOut(said, providers, models)...)
		}
		return out, err
	}
}

// shortNames are what the models are called, by "provider/id": the name the
// engine tells, without the word that all those of a provider start with. Two
// that would be called the same say their id too.
func shortNames(models []chat.ModelInfo) map[string]string {
	starts := map[string]string{} // of each provider, "" if they are not alike
	count := map[string]int{}
	for _, m := range models {
		word, rest, _ := strings.Cut(m.Name, " ")
		if first, _ := utf8.DecodeRuneInString(rest); !unicode.IsLetter(first) {
			word = ""
		}
		if before, ok := starts[m.Provider]; ok && before != word {
			word = ""
		}
		starts[m.Provider] = word
		count[m.Provider]++
	}
	name := func(m chat.ModelInfo) string {
		if word := starts[m.Provider]; word != "" && count[m.Provider] > 1 {
			return strings.TrimPrefix(m.Name, word+" ")
		}
		return cmp.Or(m.Name, m.ID)
	}
	same := map[string]int{}
	for _, m := range models {
		same[m.Provider+"/"+name(m)]++
	}
	out := map[string]string{}
	for _, m := range models {
		said := name(m)
		if same[m.Provider+"/"+said] > 1 {
			said += " (" + m.ID + ")"
		}
		out[m.Provider+"/"+m.ID] = said
	}
	return out
}

// readName asks apart for the names of the models, once for each model in use
// that has none. Without them it goes by its id.
func (s *shell) readName() {
	model := s.chat.Model
	if model == "" || s.noProvider {
		return
	}
	s.readProviders()
	if model == s.asked {
		return
	}
	s.asked = model
	if _, ok := s.names[model]; ok {
		return
	}
	engine := s.Chat
	s.aside(func() {
		models, err := engine.Models()
		if err != nil {
			return
		}
		select {
		case s.named <- shortNames(models):
		case <-s.gone:
		}
	})
}

// readProviders asks apart, once and at rest, what the providers are called: the
// list of models opened in the middle of a turn does not ask for them.
func (s *shell) readProviders() {
	if s.providersRead || s.Login == nil || s.busy() {
		return
	}
	s.providersRead = true
	engine, called := s.Chat, &s.providerNames
	s.aside(func() {
		providers, err := engine.Providers("")
		if err != nil {
			return
		}
		for _, p := range providers {
			called.Store(p.ID, p.Name)
		}
	})
}

// levelsOf are those of m with the one in use marked, nil if they are not known.
func levelsOf(m chat.ModelInfo, used string, set func(string) error) *efforts {
	if len(m.Efforts) == 0 {
		return nil
	}
	return &efforts{levels: m.Efforts, marked: slices.Index(m.Efforts, used), set: set}
}

// signedOut are the providers to sign in to that have no model listed.
func signedOut(said *words.Words, providers []chat.Provider, models []chat.ModelInfo) []option {
	var out []option
	for _, p := range providers {
		if p.Ready || slices.ContainsFunc(models, func(m chat.ModelInfo) bool { return m.Provider == p.ID }) {
			continue
		}
		name := cmp.Or(p.Name, p.ID)
		group, text := said.Say("shell.login.missing"), said.Say("shell.model.sign_in", "provider", name)
		if p.Install {
			group, text = said.Say("shell.supply.group"), said.Say("shell.model.install", "provider", name)
		}
		out = append(out, option{
			entry: render.MenuEntry{Group: group, Text: text},
			value: p.ID,
			then:  func(s *shell) { s.signInTo(p) },
		})
	}
	return out
}

// take makes the change of o. With keep it is also saved for the new chats.
func (s *shell) take(o option, keep bool) {
	apply := s.applier()
	s.changing++
	s.apart(func() change { return apply(o, keep) })
}

// applier is what makes the change of an option, apart: the model and then its
// level, which the model would else replace with its own. A model is also saved
// for the new chats, once the engine took it, with keep or if none is saved; and
// it is said where it was left.
func (s *shell) applier() func(option, bool) change {
	save, has, said := s.KeepDefaults, s.HasDefaults, s.Words
	return func(o option, keep bool) change {
		level := o.effort.level()
		if err := o.set(); err != nil {
			return change{err: err}
		}
		if level != "" {
			if err := o.effort.set(level); err != nil {
				return change{err: err}
			}
		}
		if !o.model || save == nil {
			return change{}
		}
		what := o.value
		if level != "" {
			what += " · " + level
		}
		if !keep && (has == nil || has()) {
			return change{said: said.Say("shell.model.once", "what", what)}
		}
		if err := save(o.value, level); err != nil {
			return change{said: said.Say("shell.model.unkept", "why", said.Error(err))}
		}
		return change{said: said.Say("shell.model.kept", "what", what)}
	}
}

// efforts lists the levels of the model in use.
func (s *shell) efforts(arg string) {
	s.open(render.MenuModel, s.Words.Say("shell.menu.effort"), "", arg, s.effortOptions(),
		func(*picker) string { return s.Words.Say("shell.level_unknown", "level", arg) })
}

// effortOptions reads the options of efforts.
func (s *shell) effortOptions() func() ([]option, error) {
	current, engine := s.chat.Effort, s.Chat
	return func() ([]option, error) {
		levels, err := engine.Efforts()
		var out []option
		for _, level := range levels {
			out = append(out, option{
				entry: render.MenuEntry{Text: level, Current: level == current},
				value: level,
				set:   func() error { return engine.SetEffort(level) },
			})
		}
		return out, err
	}
}

// changed takes what came of a request about the model. What waited for a change
// that was not made goes back to the box.
func (s *shell) changed(c change) {
	if c.args != nil {
		if c.args == s.list.args { // else it is no longer written
			c.args.options = c.loaded
		}
		return
	}
	if c.list != nil {
		if c.list != s.menu {
			return // it was closed meanwhile
		}
		if c.err != nil {
			s.menu = nil
			s.warn(s.failure(c.err))
			return
		}
		c.list.options, c.list.loading = c.loaded, false
		if c.list.start != nil && !c.list.moved {
			c.list.stand()
		} else {
			c.list.current()
		}
		return
	}
	s.changing--
	if c.switched {
		s.entered(c)
		return
	}
	switch {
	case c.err != nil:
		s.failed(c.err, s.restore())
	case c.then != nil:
		c.then(s)
	case c.missed != nil:
		c.missed.current()
		s.menu = c.missed
		s.warn(c.why)
		s.restore()
	case c.said != "":
		s.say(c.said)
	}
}

// shown are the options that pass the filter: those with the letters of every
// word of it. They stay in their order, which keeps the groups together.
func (p *picker) shown() []option {
	words := strings.Fields(p.filter)
	var out []option
	for _, o := range p.options {
		all := o.value + " " + o.entry.Text
		if !slices.ContainsFunc(words, func(w string) bool {
			_, ok := match.Match(w, all)
			return !ok
		}) {
			out = append(out, o)
		}
	}
	return out
}

// current selects the option in use.
func (p *picker) current() {
	p.selected = max(slices.IndexFunc(p.shown(), func(o option) bool { return o.entry.Current }), 0)
}

// menuKey gives a key to the list that is open. It reports false if there is
// none.
func (s *shell) menuKey(k input.Key) bool {
	p := s.menu
	if p == nil {
		return false
	}
	shown := p.shown()
	switch k.Kind {
	case input.Up:
		p.selected, p.moved = max(p.selected-1, 0), true
	case input.Down:
		p.selected, p.moved = max(min(p.selected+1, len(shown)-1), 0), true
	case input.Enter:
		if p.selected < len(shown) {
			chosen := shown[p.selected]
			s.menu = nil
			s.unhint()
			if chosen.then != nil {
				chosen.then(s)
				break
			}
			s.take(chosen, false)
		}
	case input.CtrlS:
		if s.KeepDefaults != nil && p.selected < len(shown) && shown[p.selected].model {
			s.menu = nil
			s.unhint()
			s.take(shown[p.selected], true)
		}
	case input.Left:
		if p.selected < len(shown) {
			shown[p.selected].effort.move(-1)
		}
	case input.Right:
		if p.selected < len(shown) {
			shown[p.selected].effort.move(1)
		}
	case input.Rune, input.Paste:
		p.narrow(p.filter + k.Text)
	case input.Backspace:
		_, n := utf8.DecodeLastRuneInString(p.filter)
		p.narrow(p.filter[:len(p.filter)-n])
	case input.WordBackspace, input.KillToStart:
		p.narrow("")
	}
	return true
}

// narrow filters a list that is searched; the others stay as they are.
func (p *picker) narrow(filter string) {
	if p.search != "" {
		p.filter, p.selected, p.moved = filter, 0, true
	}
}

// menuView is what is drawn of the list, which waits while there is a question.
func (s *shell) menuView() *render.Menu {
	p := s.menu
	if p == nil || s.ask != nil {
		return nil
	}
	m := &render.Menu{Kind: p.kind, Title: p.title, Search: p.search, Filter: p.filter, Selected: p.selected, Empty: s.Words.Say("shell.menu.no_match")}
	switch {
	case p.loading:
		m.Empty = s.Words.Say("shell.menu.loading")
	case len(p.options) == 0:
		m.Empty = s.Words.Say("shell.menu.empty")
	}
	// a yes or no, and the levels, are left as they are with Esc
	if p.kind == render.MenuUpdate || p.kind == render.MenuSupply || p.kind == render.MenuModel && p.search == "" {
		m.Help = s.Words.Say("shell.update.keys")
	}
	if slices.ContainsFunc(p.options, func(o option) bool { return o.model }) {
		m.Note = s.Words.Say("shell.menu.in_use")
		m.Help = s.Words.Say("shell.menu.help_model")
		if s.KeepDefaults == nil {
			m.Help = s.Words.Say("shell.menu.help_model_once")
		}
	}
	for _, o := range p.shown() {
		m.Entries = append(m.Entries, o.menuEntry())
	}
	for _, o := range p.options {
		m.All = append(m.All, o.menuEntry())
	}
	return m
}

// menuEntry is the line of o in its list.
func (o option) menuEntry() render.MenuEntry {
	entry := o.entry
	if o.effort != nil {
		entry.Levels, entry.Level = o.effort.levels, o.effort.marked
	}
	return entry
}
