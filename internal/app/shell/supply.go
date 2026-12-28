package shell

import (
	"cmp"
	"context"
	"slices"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// supplied is how the install of what a provider was missing ended.
type supplied struct {
	provider chat.Provider
	err      error
}

// signInTo goes on with the provider picked to sign in to.
func (s *shell) signInTo(p chat.Provider) {
	if p.Install {
		s.supply(p)
		return
	}
	s.ways(p)
}

// supply shows what is missing of p and asks whether to install it.
func (s *shell) supply(p chat.Provider) {
	name := cmp.Or(p.Name, p.ID)
	var (
		missing Supply
		known   bool
	)
	if s.Supply != nil {
		missing, known = s.Supply(p.ID)
	}
	switch {
	case s.installs.installing != "":
		s.say(s.Words.Say("shell.supply.busy", "provider", s.installs.installing))
		return
	case s.busy():
		s.say(s.Words.Say("shell.login.busy"))
		return
	case !known:
		s.say(s.Words.Say("shell.login.none"))
		return
	}
	lines := []string{s.Words.Say("shell.supply.intro", "provider", name)}
	for _, i := range missing.Items {
		lines = append(lines,
			s.Words.Say("shell.supply.item", "program", i.Name, "version", i.Version, "size", i.Size),
			s.Words.Say("shell.supply.from", "from", i.From),
			s.Words.Say("shell.supply.folder", "folder", i.Folder))
	}
	if missing.Notice != "" {
		lines = append(lines, "", missing.Notice)
	}
	page := &render.Page{Words: s.Words, NoColor: s.NoColor, Title: s.Words.Say("shell.supply.page"), Lines: lines}
	list := &picker{kind: render.MenuSupply, title: s.Words.Say("shell.supply.title", "provider", name)}
	decline := func(s *shell) {
		if s.signing.noProvider {
			s.say(s.Words.Say("shell.login.offer_closed"))
		}
		s.note("note", s.Words.Say("shell.supply.declined", "command", missing.ByHand))
	}
	yes := answer{s.Words.Say("shell.supply.yes"), func(s *shell) { s.install(p, missing) }}
	s.askPage(page, list, yes, answer{s.Words.Say("shell.supply.no"), decline}, decline)
	s.menu.show(list)
}

// answer is one of the two to a yes or no: what it says and what it does.
type answer struct {
	text string
	then func(*shell)
}

// askPage shows page in place of the conversation, and has list ask about it
// with the no marked: Enter alone is no. closed is what closing the list without
// choosing does, if anything. The page goes with any of the three.
func (s *shell) askPage(page *render.Page, list *picker, yes, no answer, closed func(*shell)) {
	s.pane = page
	leaving := func(then func(*shell)) func(*shell) {
		return func(s *shell) {
			if s.pane == render.Pane(page) {
				s.pane = nil
			}
			if then != nil {
				then(s)
			}
		}
	}
	list.closed = leaving(closed)
	list.options = []option{
		{entry: render.MenuEntry{Text: yes.text}, then: leaving(yes.then)},
		{entry: render.MenuEntry{Text: no.text}, then: leaving(no.then)},
	}
	list.selected = 1
}

// install installs apart: messages and the way out go on meanwhile. Leaving
// cancels it.
func (s *shell) install(p chat.Provider, missing Supply) {
	done, ok := s.installs.install(cmp.Or(p.Name, p.ID))
	if !ok {
		return
	}
	s.unhint() // what is under way is seen
	s.aside(func(ctx context.Context, back comeBack) {
		defer done()
		err := missing.Install(ctx)
		back(drawn(func(s *shell) { s.installEnded(supplied{p, err}) }))
	})
}

// installEnded takes how an install ended: with nothing else going on it goes on
// to sign in.
func (s *shell) installEnded(t supplied) {
	name := s.installs.installed(t.err)
	if t.provider.ID == searchAddon {
		s.searchInstalled(t.err)
		return
	}
	if t.err != nil {
		s.note("error", s.Words.Say("shell.supply.failed", "provider", name, "why", s.Words.Error(t.err), "id", t.provider.ID))
		return
	}
	if s.busy() || s.menu.open != nil || s.feed.switching {
		s.note("note", s.Words.Say("shell.supply.done", "provider", name, "id", t.provider.ID))
		return
	}
	s.load(t.provider.ID, name)
}

// load has the engine take what was installed, and goes on to sign in.
func (s *shell) load(id, name string) {
	engine, reload := s.Chat, s.reload()
	s.underWay(s.Words.Say("shell.login.checking"))
	s.changing++
	s.apart(func() change {
		var providers []chat.Provider
		err := reload()
		if err == nil {
			providers, err = engine.Providers(id)
		}
		return change{then: func(s *shell) {
			s.unhint()
			i := slices.IndexFunc(providers, func(p chat.Provider) bool { return p.ID == id && !p.Install })
			if err == nil && i < 0 {
				err = words.NewFault("shell.supply.unlisted")
			}
			if err != nil {
				s.note("error", s.Words.Say("shell.supply.unloaded", "provider", name, "why", s.Words.Error(err), "id", id))
				return
			}
			s.ways(providers[i])
		}}
	})
}

// reload restarts the engine, apart, if something was installed.
func (s *shell) reload() func() error { return s.installs.reload(s.Chat.Restart) }

// note says something in the conversation, where it stays.
func (s *shell) note(level, text string) {
	s.chat.Apply(chat.Event{Type: chat.Notice, Level: level, Text: text})
	s.painter.Note(s.chat)
}

// waitInstall waits, once cancelled, for an install under way to clean up.
func (s *shell) waitInstall() { s.installs.wait(cancelWithin) }
