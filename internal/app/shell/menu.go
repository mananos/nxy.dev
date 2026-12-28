package shell

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/input"
	"github.com/mananos/nxy.dev/v2/internal/shell/match"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// menu holds the list that takes the keys. It does nothing with what is chosen:
// that is for who gives it the keys.
type menu struct {
	open *picker // nil if there is none
}

// picker is a list.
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
	help   string   // the keys of the list, if they are not those of its kind
	asking *removal // asked before deleting one; nil if none is
}

// option is one that can be chosen.
type option struct {
	entry render.MenuEntry
	value string       // what names it in the argument of a command
	name  string       // of one that can be deleted, what it is called when asked
	set   func() error // chooses it
	then  func(*shell) // or this, which the loop runs, instead of set
	// of a model of /model: it can be kept for the new chats, and these are its
	// levels, nil if not known
	model  bool
	effort *efforts
	// of one that is not a model: it can be kept for the new chats, and what is
	// done, apart, once set did, which saves it with keep
	keepable bool
	after    func(keep bool) change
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

// show opens p, in place of any other.
func (m *menu) show(p *picker) { m.open = p }

// close takes the list away and gives what is left to do if nothing was chosen
// in it, nil without it.
func (m *menu) close() (closed func(*shell)) {
	if m.open != nil {
		closed = m.open.closed
	}
	m.open = nil
	return closed
}

// startOn has the open list start on the value start gives.
func (m *menu) startOn(start func() string) {
	if m.open != nil {
		m.open.start = start
	}
}

// onClose has closed run if the open list is closed without choosing.
func (m *menu) onClose(closed func(*shell)) {
	if m.open != nil {
		m.open.closed = closed
	}
}

// restand moves a list to where it starts, which may have changed, unless the
// person already moved in it.
func (m *menu) restand() {
	if p := m.open; p != nil && p.start != nil && !p.moved && !p.loading {
		p.stand()
	}
}

// loaded takes what was read for p, and reports whether it is still the open
// one. One that could not be read is closed.
func (m *menu) loaded(p *picker, options []option, err error) bool {
	if p != m.open {
		return false
	}
	if err != nil {
		m.open = nil
		return true
	}
	p.options, p.loading = options, false
	if p.start != nil && !p.moved {
		p.stand()
	} else {
		p.current()
	}
	return true
}

// key gives a key to the list. It reports taken false if there is none. An
// option chosen closes it; keep asks to save it for the new chats too, which
// takes a way to: keeps, that of the models, or what the option says.
func (m *menu) key(k input.Key, keeps bool) (chosen *option, keep, taken bool) {
	p := m.open
	if p == nil {
		return nil, false, false
	}
	shown := p.shown()
	on := p.selected < len(shown)
	switch k.Kind {
	case input.Up:
		p.selected, p.moved = max(p.selected-1, 0), true
	case input.Down:
		p.selected, p.moved = max(min(p.selected+1, len(shown)-1), 0), true
	case input.Enter:
		if on {
			chosen = &shown[p.selected]
		}
	case input.CtrlS:
		if on && (keeps && shown[p.selected].model || shown[p.selected].keepable) {
			chosen, keep = &shown[p.selected], true
		}
	case input.Left:
		if on {
			shown[p.selected].effort.move(-1)
		}
	case input.Right:
		if on {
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
	if chosen != nil {
		m.open = nil
	}
	return chosen, keep, true
}

// view is what is drawn of the list, nil without one. keeps is that a model can
// be saved for the new chats.
func (m *menu) view(said *words.Words, keeps bool) *render.Menu {
	p := m.open
	if p == nil {
		return nil
	}
	v := &render.Menu{Kind: p.kind, Title: p.title, Search: p.search, Filter: p.filter, Selected: p.selected, Empty: said.Say("shell.menu.no_match")}
	switch {
	case p.loading:
		v.Empty = said.Say("shell.menu.loading")
	case len(p.options) == 0:
		v.Empty = said.Say("shell.menu.empty")
	}
	// a yes or no, and the levels, are left as they are with Esc
	if p.kind == render.MenuUpdate || p.kind == render.MenuSupply || p.kind == render.MenuModel && p.search == "" {
		v.Help = said.Say("shell.update.keys")
	}
	if slices.ContainsFunc(p.options, func(o option) bool { return o.model }) {
		v.Note = said.Say("shell.menu.in_use")
		v.Help = said.Say("shell.menu.help_model")
		if !keeps {
			v.Help = said.Say("shell.menu.help_model_once")
		}
	}
	if p.kind == render.MenuMode {
		v.Note = said.Say("shell.menu.in_use")
		v.Help = said.Say("shell.menu.help_mode_once")
		if slices.ContainsFunc(p.options, func(o option) bool { return o.keepable }) {
			v.Help = said.Say("shell.menu.help_mode")
		}
	}
	if p.help != "" {
		v.Help = p.help
	}
	if p.kind == render.MenuSessions && slices.ContainsFunc(p.options, func(o option) bool { return o.name != "" }) {
		v.Help = said.Say("shell.sessions.keys")
	}
	if p.asking != nil {
		p.asking.view(v, said)
	}
	for _, o := range p.shown() {
		v.Entries = append(v.Entries, o.menuEntry())
	}
	for _, o := range p.options {
		v.All = append(v.All, o.menuEntry())
	}
	return v
}

// stand selects the value the list starts on.
func (p *picker) stand() {
	value := p.start()
	p.selected = max(slices.IndexFunc(p.shown(), func(o option) bool { return o.value == value }), 0)
}

// shown are the options that pass the filter: those with the letters of every
// word of it. They stay in their order, which keeps the groups together.
func (p *picker) shown() []option {
	words := strings.Fields(p.filter)
	var out []option
	for _, o := range p.options {
		all := o.value + " " + o.entry.Lead + " " + o.entry.Text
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

// narrow filters a list that is searched; the others stay as they are.
func (p *picker) narrow(filter string) {
	if p.search != "" {
		p.filter, p.selected, p.moved = filter, 0, true
	}
}

// menuEntry is the line of o in its list.
func (o option) menuEntry() render.MenuEntry {
	entry := o.entry
	if o.effort != nil {
		entry.Levels, entry.Level = o.effort.levels, o.effort.marked
	}
	return entry
}

// requests are those about the model and the mode, which run one after the
// other, so that the levels and the changes are those chosen last.
type requests struct {
	requested chan struct{} // closed once the last one ends
	changing  int           // changes of model, level or mode not made yet
	picked    chat.Mode     // the mode chosen in this conversation; empty if none
}

// queue puts a request behind the others: before is closed once the one before it
// ends, nil if there was none, and done is to be closed once this one does.
func (r *requests) queue() (before <-chan struct{}, done chan struct{}) {
	before, done = r.requested, make(chan struct{})
	r.requested = done
	return before, done
}
