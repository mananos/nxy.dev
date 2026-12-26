package shell

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/mananos/nxy.dev/v2/internal/memory"
	"github.com/mananos/nxy.dev/v2/internal/shell/input"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// remembering is the view of /memory while it is open. It takes its own keys and
// says what is left to do with them; reading and deleting are for who gives it
// the keys.
type remembering struct {
	view     *render.Memory // what is drawn, filled from the rest
	all      Memories
	search   input.Box
	deleting bool
	asked    string // the id of the one to delete, while it is asked
}

// recalled is what came of reading the memory, after deleting if that was asked.
type recalled struct {
	of      *remembering
	all     Memories
	err     error  // of reading
	id      string // the one that was to be deleted, empty if none
	alias   string // its name
	refused error
}

// memoryAct is what a key of the view of the memory asks for.
type memoryAct int

const (
	memoryStays  memoryAct = iota // nothing outside of it
	memoryForget                  // to delete the one that was asked about
	memoryClose                   // to go back to the conversation
)

// newRemembering is the view before the memory is read, searching sought if it is
// not empty.
func newRemembering(said *words.Words, noColor bool, project, sought string) *remembering {
	r := &remembering{view: &render.Memory{Words: said, NoColor: noColor, Project: project, Loading: true}}
	r.search.Replace(sought)
	r.view.Searching = sought != ""
	r.refresh()
	return r
}

// remember opens the view of the memory, searching arg if there is one.
func (s *shell) remember(arg string) {
	if s.Memory == nil {
		s.say(s.Words.Say("shell.memory.none"))
		return
	}
	r := newRemembering(s.Words, s.NoColor, s.Project, arg)
	s.remembering, s.pane, s.list.on = r, r.view, false
	store := s.Memory
	s.aside(func(ctx context.Context, back comeBack) {
		all, err := store.List(ctx)
		back(recall(recalled{of: r, all: all, err: err}))
	})
}

// recall gives the loop what came of the memory.
func recall(out recalled) func(*shell) outcome {
	return drawn(func(s *shell) { s.took(out) })
}

// open reports whether the view of the memory is the one seen.
func (s *shell) recalling() bool {
	return s.remembering != nil && s.pane == render.Pane(s.remembering.view)
}

// closeMemory goes back to the conversation.
func (s *shell) closeMemory() {
	if s.recalling() {
		s.pane = nil
	}
	s.remembering = nil
}

// took takes what came of the memory. A deletion is told also if the view was
// closed meanwhile.
func (s *shell) took(out recalled) {
	if out.id != "" {
		switch {
		case out.refused != nil:
			s.warn(s.Words.Say("shell.memory.undeleted", "name", out.alias, "cause", out.refused))
		default:
			s.say(s.Words.Say("shell.memory.deleted", "name", out.alias))
		}
	}
	if out.of != s.remembering || !s.recalling() {
		return
	}
	out.of.take(out.all, out.err, out.id != "", s.Words)
}

// take takes what was read of the memory, and why it could not be. deleted: it
// was read after a deletion, which is over.
func (r *remembering) take(all Memories, err error, deleted bool, said *words.Words) {
	first := r.view.Loading
	r.view.Loading, r.deleting = false, false
	if deleted {
		r.asked = ""
	}
	r.view.Failed = ""
	if err != nil {
		var fault *words.Fault
		if errors.As(err, &fault) {
			r.view.Failed = said.Error(err)
		} else {
			r.view.Failed = said.Say("shell.memory.failed", "cause", err)
		}
	}
	r.all = all
	r.refresh()
	if first {
		r.settle()
	}
}

// matching reports whether every word of the search is in what is said of an
// item, without telling case or accents apart.
func matching(it render.MemoryItem, sought []string) bool {
	all := render.Folded(strings.Join(slices.Concat([]string{it.Alias, it.Text, it.Question}, it.Where, it.Files), " "))
	return !slices.ContainsFunc(sought, func(w string) bool { return !strings.Contains(all, w) })
}

// refresh fills what is drawn with what matches the search.
func (r *remembering) refresh() {
	v := r.view
	v.Query = r.search.Text()
	_, v.Cursor = r.search.Shown()
	sought := strings.Fields(render.Folded(v.Query))
	v.Sections, v.All = [render.MemorySections][]render.MemoryItem{}, [render.MemorySections][]render.MemoryItem{}
	add := func(section int, it render.MemoryItem) {
		v.All[section] = append(v.All[section], it)
		if matching(it, sought) {
			v.Sections[section] = append(v.Sections[section], it)
		}
	}
	rule := func(section int, rules []memory.Rule) {
		for _, m := range rules {
			add(section, render.MemoryItem{ID: m.ID, Alias: m.Short, Text: m.Text, Question: m.Question, Where: m.Paths,
				Rule: true, Global: section == render.MemoryGlobal, Used: m.Deliveries, Cited: m.Citations})
		}
	}
	learnt := func(section int, learnings []memory.Learning) {
		for _, m := range learnings {
			add(section, render.MemoryItem{ID: m.ID, Alias: m.Short, Text: m.Text, Files: m.Files,
				Global: section == render.MemoryGlobal, Seen: m.Seen})
		}
	}
	rule(render.MemoryRules, r.all.Rules)
	rule(render.MemoryGlobal, r.all.GlobalRules)
	learnt(render.MemoryGlobal, r.all.GlobalLearnings)
	learnt(render.MemoryLearnings, r.all.Learnings)
	v.Selected = max(min(v.Selected, len(v.Sections[v.Section])-1), 0)
}

// settle goes to the first section with something, if the one seen has nothing.
func (r *remembering) settle() {
	v := r.view
	if len(v.Sections[v.Section]) > 0 {
		return
	}
	for i, items := range v.Sections {
		if len(items) > 0 {
			v.Section, v.Selected = i, 0
			return
		}
	}
}

// sought shows what matches the search as it is now.
func (r *remembering) sought(before string) {
	if r.search.Text() == before {
		_, r.view.Cursor = r.search.Shown()
		return
	}
	r.view.Selected = 0
	r.refresh()
	r.settle()
}

// chosen is the id and the name of the item the arrows are on.
func (r *remembering) chosen() (id, alias string) {
	v := r.view
	if v.Selected >= len(v.Sections[v.Section]) {
		return "", ""
	}
	it := v.Sections[v.Section][v.Selected]
	return it.ID, it.Alias // by its id: after an import two may share a name
}

// confirm asks before deleting the chosen one.
func (r *remembering) confirm() {
	if r.deleting || r.view.Failed != "" {
		return
	}
	if id, _ := r.chosen(); id != "" {
		r.asked, r.view.Confirm, r.view.Yes = id, true, false
	}
}

// forgetting is the id and the name of what is to be deleted, which is under way
// from here on. It reports false if what was asked about is no longer there.
func (r *remembering) forgetting() (id, alias string, ok bool) {
	id, alias = r.chosen()
	if id == "" || id != r.asked {
		return "", "", false
	}
	r.deleting = true
	return id, alias, true
}

// forget deletes the one that was asked about and reads the memory again.
func (s *shell) forget(r *remembering) {
	id, alias, ok := r.forgetting()
	if !ok {
		return
	}
	s.underWay(s.Words.Say("shell.memory.deleting"))
	store := s.Memory
	s.aside(func(ctx context.Context, back comeBack) {
		_, refused := store.Delete(ctx, id)
		all, err := store.List(ctx)
		back(recall(recalled{of: r, all: all, err: err, id: id, alias: alias, refused: refused}))
	})
}

// memoryKey gives a key to the view of the memory, which takes them before the
// conversation and the box. It reports false if it is not open.
func (s *shell) memoryKey(k input.Key) bool {
	if !s.recalling() || s.asks.current != nil {
		return false
	}
	if s.menuView() != nil { // a list that came on its own takes the keys
		s.closeMemory()
		return false
	}
	switch k.Kind {
	case input.MouseDrag, input.MouseRelease:
		return false
	}
	callOff(&s.leaving)
	r := s.remembering
	switch r.key(k, s.Words.Say("shell.memory.delete_key")) {
	case memoryForget:
		s.forget(r)
	case memoryClose:
		s.closeMemory()
	}
	return true
}

// key takes a key of the view. letter is the one that asks to delete.
func (r *remembering) key(k input.Key, letter string) memoryAct {
	if r.view.Confirm {
		return r.confirmKey(k)
	}
	return r.browseKey(k, letter)
}

// confirmKey takes a key while it asks before deleting: options, no first, so
// that nothing written answers them.
func (r *remembering) confirmKey(k input.Key) memoryAct {
	v := r.view
	switch k.Kind {
	case input.Up:
		v.Yes = false
	case input.Down:
		v.Yes = true
	case input.Enter:
		v.Confirm = false
		if v.Yes {
			return memoryForget
		}
	case input.Esc, input.CtrlC:
		v.Confirm = false
	}
	return memoryStays
}

// browseKey takes a key while the memory is gone through and searched.
func (r *remembering) browseKey(k input.Key, letter string) memoryAct {
	v := r.view
	move := func(n int) {
		v.Selected = max(min(v.Selected+n, len(v.Sections[v.Section])-1), 0)
	}
	before := r.search.Text()
	switch k.Kind {
	case input.Up, input.WheelUp, input.PageUp:
		move(-1)
	case input.Down, input.WheelDown, input.PageDown:
		move(1)
	case input.Left, input.Right:
		step := 1
		if k.Kind == input.Left {
			step = render.MemorySections - 1
		}
		v.Section, v.Selected = (v.Section+step)%render.MemorySections, 0
	case input.Esc, input.CtrlC:
		if !v.Searching && before == "" {
			return memoryClose
		}
		r.search.Replace("")
		v.Searching = false
		r.sought(before)
	case input.Delete:
		r.confirm()
	case input.Enter:
		v.Searching = false
	case input.Rune, input.Paste:
		typed := strings.ReplaceAll(k.Text, "\n", " ")
		if !v.Searching {
			rest, slash := strings.CutPrefix(typed, "/")
			switch {
			case slash:
				v.Searching, typed = true, rest
			case k.Kind == input.Rune && strings.EqualFold(typed, letter):
				r.confirm()
				return memoryStays
			default:
				return memoryStays
			}
		}
		if utf8.RuneCountInString(typed) > 0 {
			r.search.Handle(input.Key{Kind: input.Paste, Text: typed})
			r.sought(before)
		}
	case input.Backspace, input.WordBackspace, input.KillToStart:
		if v.Searching {
			r.search.Handle(k)
			r.sought(before)
		}
	}
	return memoryStays
}
