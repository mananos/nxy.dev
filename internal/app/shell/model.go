package shell

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/input"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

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
	model    string       // the one that was chosen, by "provider/id"
}

// apart runs a request about the model after the ones before it, so that the
// levels and the changes are those of the model chosen last.
func (s *shell) apart(run func() change) {
	before, done := s.queue()
	s.aside(func(ctx context.Context, back comeBack) {
		defer close(done)
		if before != nil {
			select {
			case <-before:
			case <-ctx.Done():
				return
			}
		}
		c := run()
		back(drawn(func(s *shell) { s.changed(c) }))
	})
}

// open shows a list, or with the value of one of its options chooses it at once.
// Messages wait for a change, so that they go with what was chosen.
func (s *shell) open(kind render.MenuKind, title, search, value string, list func() ([]option, error), miss func(*picker) string) {
	p := &picker{kind: kind, title: title, search: search}
	if value == "" {
		p.loading = true
		s.menu.show(p)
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
	called := &s.names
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
				called.learn(providers)
			}
		}
		var out []option
		names := shortNames(models)
		for _, m := range models {
			value := m.Provider + "/" + m.ID
			out = append(out, option{
				entry:  render.MenuEntry{Group: called.group(m.Provider), Text: names[value], Current: value == current},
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

// modelNames are what the models and the providers are called, and what was
// already asked for to know it.
type modelNames struct {
	shown         map[string]string // of the models, by "provider/id"
	blind         map[string]bool   // those known not to see images
	chosen        string            // one chosen that the conversation has not told yet
	asked         string            // the last model its name was looked for
	providersRead bool              // the providers were asked for, at rest
	// providers are what they are called, by id, kept from the last time they
	// were listed: written and read apart
	providers sync.Map
}

// of is what a model is called, empty if not known.
func (n *modelNames) of(model string) string { return n.shown[model] }

// read takes the names of the models.
func (n *modelNames) read(names map[string]string) { n.shown = names }

// learnSight takes which of the models do not see images.
func (n *modelNames) learnSight(models []chat.ModelInfo) {
	n.blind = map[string]bool{}
	for _, m := range models {
		n.blind[m.Provider+"/"+m.ID] = m.Images != nil && !*m.Images
	}
}

// wants reports whether the names are to be asked for because of model, which is
// once for each one in use that has none.
func (n *modelNames) wants(model string) bool {
	if model == n.asked {
		return false
	}
	n.asked = model
	_, ok := n.shown[model]
	return !ok
}

// wantsProviders reports whether the providers are to be asked for, only once.
func (n *modelNames) wantsProviders() bool {
	wants := !n.providersRead
	n.providersRead = true
	return wants
}

// learn keeps what the providers are called. It may be called apart.
func (n *modelNames) learn(providers []chat.Provider) {
	for _, p := range providers {
		n.providers.Store(p.ID, p.Name)
	}
}

// group is what the provider id is called, its id if not known. It may be called
// apart.
func (n *modelNames) group(id string) string {
	if name, _ := n.providers.Load(id); name != nil && name != "" {
		return name.(string)
	}
	return id
}

// readName asks apart for the names of the models. Without them one goes by its
// id.
func (s *shell) readName() {
	model := s.chat.Model
	if model == "" || s.signing.noProvider {
		return
	}
	s.readProviders()
	if !s.names.wants(model) {
		return
	}
	engine := s.Chat
	s.aside(func(_ context.Context, back comeBack) {
		models, err := engine.Models()
		if err != nil {
			return
		}
		names := shortNames(models)
		back(drawn(func(s *shell) {
			s.names.read(names)
			s.names.learnSight(models)
		}))
	})
}

// readProviders asks apart, once and at rest, what the providers are called: the
// list of models opened in the middle of a turn does not ask for them.
func (s *shell) readProviders() {
	if s.Login == nil || s.busy() || !s.names.wantsProviders() {
		return
	}
	engine, called := s.Chat, &s.names
	s.aside(func(context.Context, comeBack) {
		providers, err := engine.Providers("")
		if err != nil {
			return
		}
		called.learn(providers)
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
	return func(o option, keep bool) (c change) {
		level := o.effort.level()
		if err := o.set(); err != nil {
			return change{err: err}
		}
		if o.model { // also if what follows fails
			defer func() { c.model = o.value }()
		}
		if level != "" {
			if err := o.effort.set(level); err != nil {
				return change{err: err}
			}
		}
		if o.after != nil {
			return o.after(keep)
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
	said := s.Words
	s.open(render.MenuModel, said.Say("shell.menu.effort"), "", arg, s.effortOptions(),
		func(*picker) string { return said.Say("shell.level_unknown", "level", arg) })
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
		s.list.loaded(c.args, c.loaded)
		return
	}
	if c.list != nil {
		if s.menu.loaded(c.list, c.loaded, c.err) && c.err != nil {
			s.warn(s.failure(c.err))
		}
		return
	}
	s.changing--
	// the conversation may tell it later, and what waited goes by it now
	if c.model != "" {
		s.names.chosen = c.model
	}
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
		s.menu.show(c.missed)
		s.warn(c.why)
		s.restore()
	case c.said != "":
		s.say(c.said)
	}
}

// menuKey gives a key to the list that is open. It reports false if there is
// none.
func (s *shell) menuKey(k input.Key) bool {
	if s.deleteKey(k) {
		return true
	}
	chosen, keep, taken := s.menu.key(k, s.KeepDefaults != nil)
	if chosen != nil {
		s.unhint()
		if chosen.then != nil {
			chosen.then(s)
		} else {
			s.take(*chosen, keep)
		}
	}
	return taken
}

// menuView is what is drawn of the list, which waits while there is a question.
func (s *shell) menuView() *render.Menu {
	if s.asks.current != nil {
		return nil
	}
	return s.menu.view(s.Words, s.KeepDefaults != nil)
}
