package shell

import (
	"context"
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
	s.installs.newer = ""
	updates := s.Updates
	switch {
	case updates == nil:
		s.updatePage(s.Words.Say("update.install"), s.Install)
	case s.installs.downloading != "":
		s.say(s.Words.Say("shell.update.busy", "version", s.installs.downloading))
	default:
		list := &picker{kind: render.MenuUpdate, title: s.Words.Say("shell.update.looking"), loading: true}
		s.menu.show(list)
		s.aside(func(ctx context.Context, back comeBack) {
			offer, err := updates.Offer(ctx)
			back(drawn(func(s *shell) { s.offer(found{list, offer, err}) }))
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
	if s.menu.open != f.list {
		return // it was closed meanwhile
	}
	if f.err != nil {
		s.menu.close()
		s.warn(s.failure(f.err))
		return
	}
	o := f.offer
	lines := []string{s.Words.Say("update.current", "version", o.Current, "channel", o.Channel)}
	if o.Version == "" {
		s.menu.close()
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
	list := f.list
	list.title, list.loading, list.filter = s.Words.Say("shell.update.title", "version", o.Version), false, ""
	yes := answer{s.Words.Say("shell.update.yes"), func(s *shell) { s.download(o) }}
	no := answer{s.Words.Say("shell.update.no"), func(s *shell) { s.say(s.Words.Say("update.declined")) }}
	s.askPage(page, list, yes, no, nil)
}

// download installs the offer apart: messages and the way out go on meanwhile.
// Leaving cancels it.
func (s *shell) download(o Offer) {
	if !s.installs.download(o.Version) {
		return
	}
	s.unhint() // what is under way is seen
	s.aside(func(ctx context.Context, back comeBack) {
		err := o.Take(ctx)
		back(drawn(func(s *shell) { s.installed(taken{o.Version, err}) }))
	})
}

// installed tells how a download ended in the conversation, where it stays.
func (s *shell) installed(t taken) {
	s.installs.downloaded()
	e := chat.Event{Type: chat.Notice, Level: "note", Text: s.Words.Say("update.done", "version", t.version)}
	if t.err != nil {
		e.Level, e.Text = "error", s.Words.Say("shell.update.failed", "why", s.Words.Error(t.err))
	}
	s.chat.Apply(e)
	s.painter.Note(s.chat)
}
