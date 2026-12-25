package shell

import (
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
)

// found is what came of looking for a new version, for the list that waits it.
type found struct {
	list  *picker
	offer Offer
	err   error
}

// taken is how a download ended.
type taken struct {
	version string
	err     error
}

// update looks apart for a new version. Nothing is downloaded until the person
// says yes, and only one at a time.
func (s *shell) update(string) {
	s.newer = ""
	updates, ctx := s.Updates, s.ctx
	switch {
	case updates == nil:
		s.updatePage(s.Words.Say("update.install"), s.Install)
	case s.downloading != "":
		s.hint = s.Words.Say("shell.update.busy", "version", s.downloading)
	default:
		list := &picker{kind: render.MenuUpdate, title: s.Words.Say("shell.update.looking"), loading: true}
		s.menu = list
		s.aside(func() {
			offer, err := updates.Offer(ctx)
			select {
			case s.found <- found{list, offer, err}:
			case <-s.gone:
			}
		})
	}
}

// updatePage shows lines in place of the conversation.
func (s *shell) updatePage(lines ...string) *render.Page {
	page := &render.Page{Words: s.Words, NoColor: s.NoColor, Title: s.Words.Say("shell.update.page"), Lines: lines}
	s.pane = page
	return page
}

// offer shows what was found, and asks whether to install it.
func (s *shell) offer(f found) {
	if s.menu != f.list {
		return // it was closed meanwhile
	}
	if f.err != nil {
		s.menu, s.hint = nil, s.failure(f.err)
		return
	}
	o := f.offer
	lines := []string{s.Words.Say("update.current", "version", o.Current, "channel", o.Channel)}
	if o.Version == "" {
		s.menu = nil
		why := s.Words.Say("update.latest")
		if o.NoStable {
			why = s.Words.Say("update.no_stable", "version", o.Current)
		}
		s.updatePage(append(lines, why)...)
		return
	}
	lines = append(lines, s.Words.Say("update.offer", "version", o.Version), "")
	for _, n := range o.Notes {
		if n.Text == "" {
			lines = append(lines, s.Words.Say("update.note.link", "version", n.Version, "link", n.Link))
			continue
		}
		lines = append(lines, s.Words.Say("update.note", "version", n.Version))
		for line := range strings.Lines(n.Text) {
			lines = append(lines, "  "+strings.TrimRight(line, "\n"))
		}
	}
	page := s.updatePage(lines...)
	page.Foot = s.Words.Say("shell.update.foot")
	closePage := func(s *shell) {
		if s.pane == render.Pane(page) {
			s.pane = nil
		}
	}
	list := f.list
	list.title, list.loading, list.filter = s.Words.Say("shell.update.title", "version", o.Version), false, ""
	list.closed = closePage
	list.options = []option{
		{entry: render.MenuEntry{Text: s.Words.Say("shell.update.yes")}, then: func(s *shell) {
			closePage(s)
			s.download(o)
		}},
		{entry: render.MenuEntry{Text: s.Words.Say("shell.update.no")}, then: func(s *shell) {
			closePage(s)
			s.hint = s.Words.Say("update.declined")
		}},
	}
	list.selected = 1 // Enter alone is no
}

// download installs the offer apart: messages and the way out go on meanwhile.
// Leaving cancels it.
func (s *shell) download(o Offer) {
	s.downloading = o.Version
	s.hint = s.Words.Say("shell.update.downloading", "version", o.Version)
	ctx := s.ctx
	s.aside(func() {
		err := o.Take(ctx)
		select {
		case s.downloaded <- taken{o.Version, err}:
		case <-s.gone:
		}
	})
}

// installed tells how a download ended in the conversation, where it stays.
func (s *shell) installed(t taken) {
	if s.hint == s.Words.Say("shell.update.downloading", "version", t.version) {
		s.hint = ""
	}
	s.downloading = ""
	e := chat.Event{Type: chat.Notice, Level: "note", Text: s.Words.Say("update.done", "version", t.version)}
	if t.err != nil {
		e.Level, e.Text = "error", s.Words.Say("shell.update.failed", "why", s.Words.Error(t.err))
	}
	s.chat.Apply(e)
	s.painter.Note(s.chat)
}
