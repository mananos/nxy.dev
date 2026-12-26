package shell

import (
	"cmp"
	"io"
	"slices"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/input"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
)

// wayKeys are the texts of the ways to sign in.
var wayKeys = map[chat.LoginWay]string{
	chat.LoginBrowser:   "shell.login.way.browser",
	chat.LoginNoBrowser: "shell.login.way.no_browser",
	chat.LoginKey:       "shell.login.way.key",
}

// login lists the providers to sign in to, or goes to the one named.
func (s *shell) login(arg string) {
	switch {
	case s.Login == nil:
		s.say(s.Words.Say("shell.login.none"))
		return
	case s.busy():
		s.say(s.Words.Say("shell.login.busy"))
		return
	}
	title, search := s.Words.Say("shell.menu.login"), s.Words.Say("shell.menu.search.login")
	s.open(render.MenuLogin, title, search, arg, s.loginOptions(), func(p *picker) string {
		p.filter = arg
		return ""
	})
}

// loginOptions reads the options of login.
func (s *shell) loginOptions() func() ([]option, error) {
	said, engine, reload := s.Words, s.Chat, s.reload()
	return func() ([]option, error) {
		if err := reload(); err != nil {
			return nil, err
		}
		providers, err := engine.Providers("")
		providers = slices.Clone(providers)
		// the ready ones first, and last those that have something to be installed
		rank := func(p chat.Provider) int {
			switch {
			case p.Install:
				return 2
			case p.Ready:
				return 0
			}
			return 1
		}
		slices.SortStableFunc(providers, func(a, b chat.Provider) int { return cmp.Compare(rank(a), rank(b)) })
		var out []option
		for _, p := range providers {
			group := said.Say("shell.login.missing")
			if p.Install {
				group = said.Say("shell.supply.group")
			} else if p.Ready {
				group = said.Say("shell.login.ready")
			}
			name := cmp.Or(p.Name, p.ID)
			if name != p.ID {
				name += " (" + p.ID + ")"
			}
			out = append(out, option{
				entry: render.MenuEntry{Group: group, Text: name},
				value: p.ID,
				then:  func(s *shell) { s.signInTo(p) },
			})
		}
		return out, err
	}
}

// offerLogin opens the list to sign in, because there is no provider ready.
// With pick, the list of sessions follows the login. The list starts on the
// provider of asked, the model asked for, or without one on that of the chat.
func (s *shell) offerLogin(pick bool, asked string) {
	s.noProvider, s.pick = true, pick
	s.underWay(s.Words.Say("shell.login.offer"))
	s.login("")
	if s.menu != nil {
		// read when it is used: the model of the chat may arrive later
		s.menu.start = func() string {
			provider, _, _ := strings.Cut(cmp.Or(asked, s.chat.Model), "/")
			return provider
		}
	}
}

// ways asks how to sign in to p, if there is more than one way.
func (s *shell) ways(p chat.Provider) {
	if len(p.Ways) == 1 {
		s.enter(p, p.Ways[0])
		return
	}
	menu := &picker{kind: render.MenuLogin, title: s.Words.Say("shell.menu.way", "provider", cmp.Or(p.Name, p.ID))}
	for _, way := range p.Ways {
		menu.options = append(menu.options, option{
			entry: render.MenuEntry{Text: s.Words.Say(wayKeys[way])},
			value: string(way),
			then:  func(s *shell) { s.enter(p, way) },
		})
	}
	s.menu = menu
}

// busy reports whether something is going on, which lending the terminal would
// leave unattended.
func (s *shell) busy() bool {
	return s.chat.Turn.Running || s.chat.Compacting || s.sending != nil || len(s.waiting) > 0 ||
		s.stopping || s.summing != nil || s.changing > 0 || s.ask != nil
}

// enter lends the terminal to the program of p, and then sees how it went.
func (s *shell) enter(p chat.Provider, way chat.LoginWay) {
	if s.busy() { // something may have started since it was asked for
		s.say(s.Words.Say("shell.login.busy"))
		return
	}
	name := cmp.Or(p.Name, p.ID)
	s.unhint()
	s.menu = nil
	// the program has the normal screen of the terminal
	notice := s.before + s.Words.Say("shell.login.lending", "provider", name) + "\r\n"
	var (
		ran   bool
		ended Entered
		err   error
	)
	lost := s.Screen.Full(false)
	if lost == nil {
		_, lost = io.WriteString(s.Screen, notice)
	}
	if lost == nil {
		lost = s.Screen.Lend(func() {
			ran = true
			ended, err = s.Login(p.ID, way)
		})
	}
	// what was half read before lending does not go on after it
	s.keys, s.leaving = input.Decoder{}, nil
	s.alerts.title = "" // lending gave the title of before back: it is written again
	if ran {
		// the program may have left the cursor in the middle of a line
		s.before = "\r\n"
	} else {
		s.before = ""
	}
	if lost == nil || !ran { // the terminal is held: all of it is drawn again
		s.painter.Invalidate()
		if err := s.Screen.Full(true); err != nil {
			s.fatal = err
			return
		}
	}
	switch {
	case lost != nil && ran:
		s.fatal = lost
	case lost != nil:
		s.loginFailed(p.ID, name, lost)
	case err != nil:
		s.loginFailed(p.ID, name, err)
	default:
		s.check(p.ID, name, ended)
	}
}

func (s *shell) loginFailed(id, name string, why any) {
	s.warn(s.Words.Say("shell.login.failed", "provider", name, "why", why, "id", id))
}

// check has the engine read the provider again, and says how signing in went.
// Messages wait for it, so that they go with what there is now.
func (s *shell) check(id, name string, ended Entered) {
	engine := s.Chat
	s.underWay(s.Words.Say("shell.login.checking"))
	s.changing++
	s.apart(func() change {
		providers, err := engine.Providers(id)
		var models []chat.ModelInfo
		var unlisted error
		if err == nil {
			models, unlisted = engine.Models()
		}
		return change{then: func(s *shell) {
			ready := slices.ContainsFunc(providers, func(p chat.Provider) bool { return p.ID == id && p.Ready })
			switch {
			// a Ctrl+C after the credential was saved does not undo the login
			case ended.Interrupted && (ended.Code != 0 || err == nil && !ready):
				s.say(s.Words.Say("shell.login.cancelled", "provider", name, "id", id))
			case ended.Code != 0: // a Ctrl+C read in raw mode ends like a failure
				s.warn(s.Words.Say("shell.login.incomplete", "provider", name, "code", ended.Code, "id", id))
			case err != nil: // the program ended well: the credential may be saved
				s.warn(s.Words.Say("shell.login.unchecked", "provider", name, "why", err))
			case !ready:
				s.warn(s.Words.Say("shell.login.still_out", "provider", name, "id", id))
			default:
				s.say(s.Words.Say("shell.login.done", "provider", name))
				s.signedIn(id, models, unlisted)
			}
		}}
	})
}

// signedIn gives back what the lack of a login had rejected, and opens the
// models of the provider if the conversation has none it can use. If the list of
// sessions was to open at the start it goes first, and the models follow if it
// is closed without choosing.
func (s *shell) signedIn(id string, models []chat.ModelInfo, unlisted error) {
	pick := s.pick
	s.noProvider, s.pick = false, false
	if s.rejected != "" && !strings.Contains(s.box.Text(), s.rejected) {
		s.box.Restore([]string{s.rejected})
	}
	s.rejected = ""
	if pick && s.ask == nil {
		s.sessions("")
		if s.menu != nil {
			s.menu.closed = func(s *shell) { s.needModel(id, models, unlisted) }
		}
		return
	}
	s.needModel(id, models, unlisted)
}

// needModel opens the models of the provider id if the conversation has none it
// can use.
func (s *shell) needModel(id string, models []chat.ModelInfo, unlisted error) {
	usable := !s.unusable && slices.ContainsFunc(models, func(m chat.ModelInfo) bool {
		return m.Provider+"/"+m.ID == s.chat.Model
	})
	if unlisted == nil && !usable && s.ask == nil {
		s.models("")
		s.menu.filter = id + "/"
	}
}
