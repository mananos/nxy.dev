package render

import (
	"encoding/json"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// The steps of the web. All they tell of a page is of someone else, so it goes
// through summed or oneLine before it is drawn.

const (
	webShown  = 2  // the pages a step names; the others are counted
	webColumn = 40 // the addresses up to this wide put their titles in a column
	webGap    = 3
	exaFree   = "Exa" // the searcher that takes searches without a key
)

func (s step) ofWeb() bool {
	return s.Action == chat.ActionWebSearch || s.Action == chat.ActionWebRead
}

// pageAddress is that of a page as it is shown: without how it is asked for.
func pageAddress(url string) string {
	out := summed(url)
	for _, scheme := range []string{"https://", "http://"} {
		out = strings.TrimPrefix(out, scheme)
	}
	return strings.TrimSuffix(out, "/")
}

// asked is what a tool of the web was given: what it searches, or the addresses
// it reads.
func (s step) asked() (sought, addresses []string) {
	var in struct {
		Query, Claim, URL string
		Queries, URLs     []string
	}
	if json.Unmarshal(s.Input, &in) != nil {
		return nil, nil
	}
	for _, q := range append([]string{in.Query, in.Claim}, in.Queries...) {
		if q != "" {
			sought = append(sought, q)
		}
	}
	for _, u := range append([]string{in.URL}, in.URLs...) {
		if u != "" {
			addresses = append(addresses, u)
		}
	}
	return sought, addresses
}

// webAbout is what a step of the web is about: what was searched for, the page
// that was read, or how many.
func (s step) webAbout(w *words.Words) []span {
	sought, addresses := s.asked()
	if s.Action == chat.ActionWebSearch {
		if len(sought) > 0 {
			return []span{{summed(strings.Join(sought, " · ")), plain}}
		}
		return []span{{s.what(), plain}}
	}
	if s.Web != nil && len(s.Web.Pages) > 0 {
		addresses = nil
		for _, p := range s.Web.Pages {
			addresses = append(addresses, p.URL)
		}
	}
	switch len(addresses) {
	case 0:
		return []span{{s.what(), plain}}
	case 1:
		return []span{{pageAddress(addresses[0]), plain}}
	}
	return []span{{w.Say("shell.step.web_pages", "n", len(addresses)), plain}}
}

// webResults are what was found or read by a step of the web that ended well.
func (s step) webResults(w *words.Words) []string {
	web := s.Web
	if web == nil || s.Failed {
		return nil
	}
	var out []string
	if s.Action == chat.ActionWebSearch {
		if web.Searcher != "" {
			out = append(out, oneLine(web.Searcher))
		}
		if web.Found != nil {
			out = append(out, w.Say("shell.step.web_pages", "n", *web.Found))
		}
	} else if web.Parts > 0 {
		out = append(out, w.Say("shell.step.web_part", "part", web.Part, "parts", web.Parts))
	}
	return out
}

// webReason is why a tool of the web could not, if it is known and it is what
// there is to say of it.
func (s step) webReason() chat.WebReason {
	if !s.ofWeb() || s.Web == nil || s.Open || s.denied || s.held || s.cancelled {
		return ""
	}
	return s.Web.Reason
}

// webStatus says why it could not.
func (s step) webStatus(w *words.Words) string {
	switch s.webReason() {
	case chat.WebLocal:
		return w.Say("shell.tool.web_local")
	case chat.WebOffline:
		return w.Say("shell.tool.web_offline")
	case chat.WebLimit:
		switch searcher := oneLine(s.Web.Searcher); searcher {
		case "":
			return w.Say("shell.tool.web_limit_unknown")
		case exaFree:
			return w.Say("shell.tool.web_limit_free", "searcher", searcher)
		default:
			return w.Say("shell.tool.web_limit", "searcher", searcher)
		}
	}
	return ""
}

// webPages are the rows under a step of the web: the first pages, each one on
// its row, and how many more there are.
func (s step) webPages(w *words.Words) []line {
	web := s.Web
	if web == nil || s.Open || s.Failed || !s.ran() || web.Reason != "" ||
		s.Action == chat.ActionWebRead && len(web.Pages) < 2 {
		return nil
	}
	shown := web.Pages[:min(len(web.Pages), webShown)]
	column := 0
	for _, p := range shown {
		column = max(column, min(Width(pageAddress(p.URL)), webColumn))
	}
	var out []line
	row := func(spans ...span) {
		out = append(out, line{spans: append([]span{{"  ", plain}}, spans...), hang: 2, lead: 2, cut: true})
	}
	for _, p := range shown {
		at := pageAddress(p.URL)
		spans := []span{{at, plain}}
		if title := summed(p.Title); title != "" {
			spans = append(spans, span{strings.Repeat(" ", max(column-Width(at), 0)+webGap) + title, dim})
		}
		row(spans...)
	}
	found := len(web.Pages)
	if s.Action == chat.ActionWebSearch && web.Found != nil {
		found = *web.Found
	}
	if more := found - len(shown); more > 0 {
		row(span{w.Say("shell.step.web_more", "n", more), dim})
	}
	return out
}

// webOutput are the rows under a step of the web. What a page says is for the
// model: only why it failed is shown, if no reason says it.
func webOutput(s scene, t step, open bool) []line {
	w := s.words
	note := func(key string) line {
		return line{spans: []span{{"  " + w.Say(key), dim}}, hang: 2, lead: 2}
	}
	fixed := t.Web != nil && t.Web.Fixed // a search that goes to no other
	switch {
	case t.denied:
		return stepOutput(s, t, open, lines(t.answer.Value), false)
	case t.held || t.cancelled || t.Open:
		return nil
	case t.webReason() == chat.WebLimit:
		if fixed {
			return []line{note("shell.step.web_limit_fixed")}
		}
		return []line{note("shell.step.web_limit_todo")}
	case t.webReason() != "":
		if fixed {
			return []line{note("shell.step.web_fixed")}
		}
		return nil
	case t.Blocked:
		return stepOutput(s, t, open, lines(t.Text), false)
	case t.Failed:
		out := stepOutput(s, t, open, lines(t.Text), false)
		if fixed {
			out = append(out, note("shell.step.web_fixed"))
		}
		return out
	case fixed && t.Web.Found == nil && len(t.Web.Pages) == 0: // it found nothing to tell
		return []line{note("shell.step.web_fixed")}
	}
	return t.webPages(w)
}
