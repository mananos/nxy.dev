package pi

import (
	_ "embed"
	"path/filepath"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/version"
)

const webVersion = "0.49.0"

// webSource is the extension of nxy that loads Web: without it, or with it
// broken, Pi starts all the same and the extension says why.
//
//go:embed extension/web.ts
var webSource []byte

// webStatus is the status, reserved by nxy, with why Web did not load.
const webStatus = "nxy:web"

// webTools are the names of the tools of Web.
var webTools = []string{"web_enable", "web_search", "fetch_content", "get_search_content", "source_check"}

// webLaunch is what a Pi is given of the search of the web: the arguments and
// the environment. The copy of nxy is loaded from webSource; the one the person
// has in their Pi is loaded by it, and only turning it off reaches it.
func (s *Session) webLaunch() (args, env []string) {
	if s.opts.NoWeb {
		return []string{"--exclude-tools", strings.Join(webTools, ",")}, []string{"NXY_WEB=off"}
	}
	review := ""
	if s.opts.Unattended {
		review = "off"
	}
	// both are always said, so that nothing inherited decides them
	searcher := ""
	if _, known := searcherInfo[s.opts.Searcher]; known {
		searcher = s.opts.Searcher
	}
	env = []string{"NXY_WEB=", "NXY_WEB_REVIEW=" + review, "NXY_WEB_SEARCHER=" + searcher}
	if _, theirs := personAddon(Web, s.opts.Env); theirs {
		return nil, env
	}
	_, entry := ownAddon(Web)
	if entry == "" {
		return nil, env
	}
	wrapper, err := writeScript("web.ts", webSource)
	if err != nil {
		s.webFailed(err.Error())
		return nil, env
	}
	// the pages it keeps go in the folder of nxy, not in the one of Pi
	return []string{"--extension", wrapper},
		append(env, "NXY_WEB_ENTRY="+entry, "PI_WEB_ACCESS_CACHE_ROOT="+filepath.Join(s.home, "shell", "web-cache"))
}

// webFailed warns, once in the Session, that there is no search of the web.
func (s *Session) webFailed(why string) {
	if s.webTold {
		return
	}
	s.webTold = true
	s.webWhy.Store(&why)
	s.emit(chat.Event{Type: chat.Notice, Level: "warning", Text: s.opts.Words.Say("pi.web.failed", "why", why)})
}

// WebFailure opens the Pi of o to load the copy of nxy of Web, and says why it
// does not load; empty if it does, if the person has their own, which is not
// tried, or if Pi itself cannot be opened.
func WebFailure(o Options) string {
	if _, theirs := personAddon(Web, o.Env); theirs {
		return ""
	}
	s, err := Open(o)
	if err != nil {
		return ""
	}
	defer func() { _ = s.Close() }()
	_ = s.Ready() // what it says of the web comes before it is ready
	if why := s.webWhy.Load(); why != nil {
		return *why
	}
	return ""
}

// Web is the package that lets the model search and read the web. No provider
// needs it, and the shell works without it.
var Web = Addon{
	Program: "web-access",
	Name:    "pi-web-access",
	Version: webVersion,
	Entry:   "dist/index.js",
	Size:    70,
	ByHand:  "pi install npm:pi-web-access@" + webVersion,
}

// WebState says whether Web is there to be used, or else whether the copy of nxy
// was left incomplete. older is the version of the copy of nxy that is used and
// is lower than the pinned one; empty otherwise.
func WebState() (installed, broken bool, older string) {
	installed, broken = stateOf(Web)
	if _, theirs := personAddon(Web, nil); theirs {
		return installed, broken, ""
	}
	if folder, _ := ownAddon(Web); folder != "" && version.Compare(filepath.Base(folder), Web.Version) < 0 {
		older = filepath.Base(folder)
	}
	return installed, broken, older
}
