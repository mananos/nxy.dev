package shell

import (
	"cmp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/input"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
)

// picker is the list that takes the keys, if any.
type picker struct {
	title   string
	options []option
	filter  string
	// selected is one of the options that pass the filter; of a list only to be
	// read, the first row shown.
	selected int
	loading  bool
	info     bool // only to be read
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
}

// change is what came of asking the engine for a list, or for a change.
type change struct {
	err      error
	list     *picker      // the one that was asked for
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
	go func() {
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
	}()
}

// open shows a list, or with the value of one of its options chooses it at once.
// Messages wait for a change, so that they go with what was chosen.
func (s *shell) open(title, value string, list func() ([]option, error), miss func(*picker) string) {
	p := &picker{title: title}
	if value == "" {
		p.loading, s.menu = true, p
		s.apart(func() change {
			options, err := list()
			return change{err: err, list: p, loaded: options}
		})
		return
	}
	s.changing++
	s.apart(func() change {
		options, err := list()
		if err != nil {
			return change{err: err}
		}
		if i := slices.IndexFunc(options, func(o option) bool { return o.value == value }); i >= 0 {
			if then := options[i].then; then != nil {
				return change{then: then}
			}
			return change{err: options[i].set()}
		}
		p.options = options
		return change{missed: p, why: miss(p)}
	})
}

// models lists the models by provider.
func (s *shell) models(arg string) {
	current, engine := s.chat.Model, s.Chat
	s.open(s.Words.Say("shell.menu.model"), arg, func() ([]option, error) {
		models, err := engine.Models()
		models = slices.Clone(models)
		slices.SortStableFunc(models, func(a, b chat.ModelInfo) int { return cmp.Compare(a.Provider, b.Provider) })
		var out []option
		for _, m := range models {
			name := m.ID
			if m.Name != "" && m.Name != m.ID {
				name += " (" + m.Name + ")"
			}
			value := m.Provider + "/" + m.ID
			out = append(out, option{
				entry: render.MenuEntry{Group: m.Provider, Text: name, Current: value == current},
				value: value,
				set:   func() error { return engine.SetModel(m.Provider, m.ID) },
			})
		}
		return out, err
	}, func(p *picker) string {
		p.filter = arg
		return ""
	})
}

// efforts lists the levels of the model in use.
func (s *shell) efforts(arg string) {
	current, engine := s.chat.Effort, s.Chat
	s.open(s.Words.Say("shell.menu.effort"), arg, func() ([]option, error) {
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
	}, func(*picker) string { return s.Words.Say("shell.level_unknown", "level", arg) })
}

// changed takes what came of a request about the model. What waited for a change
// that was not made goes back to the box.
func (s *shell) changed(c change) {
	if c.list != nil {
		if c.list != s.menu {
			return // it was closed meanwhile
		}
		if c.err != nil {
			s.menu, s.hint = nil, s.failure(c.err)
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
		s.menu, s.hint = c.missed, c.why
		s.restore()
	case c.said != "":
		s.hint = c.said
	}
}

// shown are the options that pass the filter: those with every word of it.
func (p *picker) shown() []option {
	words := strings.Fields(strings.ToLower(p.filter))
	var out []option
	for _, o := range p.options {
		all := strings.ToLower(o.value + " " + o.entry.Text)
		if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(all, w) }) {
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
		switch {
		case p.info:
			s.menu = nil
		case p.selected < len(shown):
			chosen := shown[p.selected]
			s.menu, s.hint = nil, ""
			if chosen.then != nil {
				chosen.then(s)
				break
			}
			s.changing++
			s.apart(func() change { return change{err: chosen.set()} })
		}
	case input.Rune, input.Paste:
		if p.info { // writing closes what is only read: the key goes on to the box
			s.menu = nil
			return false
		}
		p.narrow(p.filter + k.Text)
	case input.Backspace:
		_, n := utf8.DecodeLastRuneInString(p.filter)
		p.narrow(p.filter[:len(p.filter)-n])
	case input.WordBackspace, input.KillToStart:
		p.narrow("")
	}
	return true
}

func (p *picker) narrow(filter string) {
	if !p.info {
		p.filter, p.selected, p.moved = filter, 0, true
	}
}

// menuView is what is drawn of the list, which waits while there is a question.
func (s *shell) menuView() *render.Menu {
	p := s.menu
	if p == nil || s.ask != nil {
		return nil
	}
	m := &render.Menu{Title: p.title, Filter: p.filter, Selected: p.selected, Info: p.info, Empty: s.Words.Say("shell.menu.no_match")}
	switch {
	case p.loading:
		m.Empty = s.Words.Say("shell.menu.loading")
	case len(p.options) == 0:
		m.Empty = s.Words.Say("shell.menu.empty")
	}
	for _, o := range p.shown() {
		m.Entries = append(m.Entries, o.entry)
	}
	return m
}
