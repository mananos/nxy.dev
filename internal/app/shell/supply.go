package shell

import (
	"cmp"
	"slices"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// cancelWithin is how long leaving waits for an install under way to clean up.
const cancelWithin = 10 * time.Second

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
	case s.installing != "":
		s.hint = s.Words.Say("shell.supply.busy", "provider", s.installing)
		return
	case s.busy():
		s.hint = s.Words.Say("shell.login.busy")
		return
	case !known:
		s.hint = s.Words.Say("shell.login.none")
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
	s.pane = page
	closePage := func(s *shell) {
		if s.pane == render.Pane(page) {
			s.pane = nil
		}
	}
	decline := func(s *shell) {
		closePage(s)
		if s.noProvider {
			s.hint = s.Words.Say("shell.login.offer_closed")
		}
		s.note("note", s.Words.Say("shell.supply.declined", "command", missing.ByHand))
	}
	s.menu = &picker{kind: render.MenuSupply, title: s.Words.Say("shell.supply.title", "provider", name), closed: decline,
		options: []option{
			{entry: render.MenuEntry{Text: s.Words.Say("shell.supply.yes")}, then: func(s *shell) {
				closePage(s)
				s.install(p, missing)
			}},
			{entry: render.MenuEntry{Text: s.Words.Say("shell.supply.no")}, then: decline},
		},
		selected: 1, // Enter alone is no
	}
}

// install installs apart: messages and the way out go on meanwhile. Leaving
// cancels it.
func (s *shell) install(p chat.Provider, missing Supply) {
	s.installing = cmp.Or(p.Name, p.ID)
	s.hint = s.Words.Say("shell.supply.installing", "provider", s.installing)
	ctx := s.ctx
	s.supplying.Add(1)
	s.aside(func() {
		defer s.supplying.Done()
		err := missing.Install(ctx)
		select {
		case s.supplies <- supplied{p, err}:
		case <-s.gone:
		}
	})
}

// installEnded takes how an install ended: with nothing else going on it goes on
// to sign in.
func (s *shell) installEnded(t supplied) {
	if s.hint == s.Words.Say("shell.supply.installing", "provider", s.installing) {
		s.hint = ""
	}
	name := s.installing
	s.installing = ""
	if t.err != nil {
		s.note("error", s.Words.Say("shell.supply.failed", "provider", name, "why", s.Words.Error(t.err), "id", t.provider.ID))
		return
	}
	s.stale.Store(true)
	if s.busy() || s.menu != nil || s.switching {
		s.note("note", s.Words.Say("shell.supply.done", "provider", name, "id", t.provider.ID))
		return
	}
	s.load(t.provider.ID, name)
}

// load has the engine take what was installed, and goes on to sign in.
func (s *shell) load(id, name string) {
	engine, reload := s.Chat, s.reload()
	s.hint = s.Words.Say("shell.login.checking")
	s.changing++
	s.apart(func() change {
		var providers []chat.Provider
		err := reload()
		if err == nil {
			providers, err = engine.Providers(id)
		}
		return change{then: func(s *shell) {
			s.hint = ""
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

// reload is what has to run, apart, before asking the engine about its providers:
// it launches it again if something was installed that it has not loaded. A
// launch that fails is tried again the next time.
func (s *shell) reload() func() error {
	engine := s.Chat
	return func() error {
		if !s.stale.CompareAndSwap(true, false) {
			return nil
		}
		err := engine.Restart()
		if err != nil {
			s.stale.Store(true)
		}
		return err
	}
}

// note says something in the conversation, where it stays.
func (s *shell) note(level, text string) {
	s.chat.Apply(chat.Event{Type: chat.Notice, Level: level, Text: text})
	s.painter.Note(s.chat)
}

// waitInstall waits, once cancelled, for an install under way to clean up.
func (s *shell) waitInstall() {
	done := make(chan struct{})
	go func() {
		s.supplying.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(cancelWithin):
	}
}
