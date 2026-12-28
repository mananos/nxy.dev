package pi

import (
	"cmp"
	_ "embed"
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// Searchers keeps the one yes of the person to search the web. Which searcher
// answers, and the change to another, is of the configuration of the extension.
type Searchers interface {
	Allowed() bool
	Allow() error
}

// errNoSearchers is a Session with nowhere to keep a yes.
var errNoSearchers = words.NewFault("pi.web.no_store")

// searchersSource says how each searcher is shown: its name and where it is.
// One that is not there, as those of the person, is shown by the name it goes
// by.
//
//go:embed searchers.json
var searchersSource []byte

var searcherInfo = func() (out map[string]struct{ Label, Site string }) {
	if err := json.Unmarshal(searchersSource, &out); err != nil {
		panic(err) // it is embedded: a test reads it
	}
	return out
}()

var searcherName = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]*$`)

// searcherFound is what the extension tells of the searchers a search would go
// to: their names and whether a key or an account is used, never which.
type searcherFound struct {
	Providers []string `json:"providers"`
	Key       bool     `json:"key"`
	Account   bool     `json:"account"`
}

// names are the searchers found; none if it cannot be told which they are.
func (f *searcherFound) names() []string {
	if f == nil {
		return nil
	}
	for _, name := range f.Providers {
		if name == "auto" || name == "all" || !searcherName.MatchString(name) {
			return nil
		}
	}
	return f.Providers
}

// searches reports whether the call is a search of the web.
func searches(p permissionRequest) bool {
	return p.Search != nil || p.Tool == "web_search" || p.Tool == "source_check"
}

// searchSaid is what the person is shown of a search.
func searchSaid(p permissionRequest) chat.Search {
	var in struct {
		Query   any      `json:"query"`
		Queries []string `json:"queries"`
		Claim   string   `json:"claim"`
	}
	// a field of another shape leaves the rest readable
	_ = json.Unmarshal(p.Input, &in)
	query, _ := in.Query.(string)
	said := chat.Search{Query: cmp.Or(strings.Join(in.Queries, "\n"), query, in.Claim)}
	names := p.Search.names()
	if len(names) == 0 {
		return said
	}
	labels, sites := make([]string, len(names)), []string{}
	for i, name := range names {
		info := searcherInfo[name]
		labels[i] = searcherLabel(name)
		if info.Site != "" && !slices.Contains(sites, info.Site) {
			sites = append(sites, info.Site)
		}
	}
	said.Searcher, said.Site = strings.Join(labels, ", "), strings.Join(sites, ", ")
	said.Key, said.Account = p.Search.Key, p.Search.Account
	// without a key, Exa may use what is searched to improve its service
	said.Reuses = !said.Key && slices.Contains(names, "exa")
	return said
}

// searcherLabel is the name a searcher is shown by.
func searcherLabel(name string) string {
	if info, known := searcherInfo[name]; known {
		return info.Label
	}
	return name
}

// searchConsent lets a search run if the person said yes to the web, and else
// asks, also without asking for the rest. Where it goes is said, and not fixed.
func (s *Session) searchConsent(request string, p permissionRequest) {
	known := s.opts.Searchers
	if known != nil && known.Allowed() && s.stopping == nil {
		if s.grants.mode == chat.ModeAuto {
			once := reach{covers: chat.CoversOnce}
			s.review(request, p, once, chat.Ask{Kind: chat.AskPermission, Tool: p.ID, Title: p.Tool,
				Message: cmp.Or(searchSaid(p).Query, string(p.Input)), Covers: once.covers})
			return
		}
		s.ran(p)
		s.decide(request, verdict{Allow: true})
		return
	}
	said := searchSaid(p)
	covers := chat.CoversCall // a yes for good
	if len(p.Search.names()) == 0 {
		covers = chat.CoversOnce // there is no saying where it goes
	}
	q := &question{id: request, kind: chat.AskPermission, reach: reach{covers: covers}, call: p, searching: true}
	s.open(q, chat.Ask{Kind: q.kind, Tool: p.ID, Title: p.Tool, Message: cmp.Or(said.Query, string(p.Input)), Covers: covers, Search: &said})
}

// searchAnswered answers the question of a search. A yes for good is kept; one
// that cannot be kept runs all the same, and is told.
func (s *Session) searchAnswered(q *question, a chat.Answer) {
	r := uiResponse{Type: "extension_ui_response", ID: q.id}
	if a.Cancelled {
		r.Cancelled = true
		s.respond(r)
		s.close(q, chat.Answer{Cancelled: true})
		return
	}
	yes := a.Confirmed != nil && *a.Confirmed
	always := yes && a.Always && q.reach.covers != chat.CoversOnce
	v := denied(s.opts.Words, a.Value)
	reason := a.Value
	if yes {
		reason = ""
		v = verdict{Allow: true}
		if always {
			if err := s.keepSearchers(); err != nil {
				s.emit(chat.Event{Type: chat.Notice, Level: "warning", Text: s.opts.Words.Say("pi.web.unsaved", "why", s.opts.Words.Error(err))})
			}
		}
		s.ran(q.call)
	}
	r.Value = encodeVerdict(v)
	s.respond(r)
	s.close(q, chat.Answer{Confirmed: &yes, Always: always, Value: reason})
}

func (s *Session) keepSearchers() error {
	if s.opts.Searchers == nil {
		return errNoSearchers
	}
	return s.opts.Searchers.Allow()
}
