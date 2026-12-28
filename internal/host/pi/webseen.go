package pi

import (
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// webSeen are the addresses the chat already brought, which are read without
// asking. They live in memory: a Session that resumes a chat starts with none.
type webSeen struct {
	seen map[string]bool // told by the person or brought by the web
	// written are those the model put in a call of the web: coming back in a
	// result does not make them seen.
	written map[string]bool
	calls   map[string]webCall // of the web, that did not end yet
	// videos are the ids under which what a model wrote of a video is kept
	videos map[string]bool
}

// webCall is what says which part of a result no model wrote.
type webCall struct {
	search, fetch, stored bool
	queries               int
	input                 map[string]any
}

var urlText = regexp.MustCompile("(?i)https?://[^\\s<>\"'`|]+")

// addresses are those written in a text, without the punctuation around them.
func addresses(text string) []string {
	var out []string
	for _, found := range urlText.FindAllString(text, -1) {
		for {
			cut := strings.TrimRightFunc(found, after)
			for _, pair := range []string{"()", "[]", "{}"} {
				if strings.HasSuffix(cut, pair[1:]) && strings.Count(cut, pair[:1]) < strings.Count(cut, pair[1:]) {
					cut = cut[:len(cut)-1]
				}
			}
			if cut == found {
				break
			}
			found = cut
		}
		out = append(out, canonical(found))
	}
	return out
}

// after reports whether the rune closes what goes around an address. Out of
// ASCII, any punctuation does.
func after(r rune) bool {
	return strings.ContainsRune(".,;:!?*", r) || r > unicode.MaxASCII && unicode.IsPunct(r)
}

// canonical is the address to compare: whole and as written, but for the case of
// the scheme and the host and the slash of an empty path.
func canonical(raw string) string {
	scheme, rest, ok := strings.Cut(raw, "://")
	if !ok {
		return raw
	}
	end := strings.IndexAny(rest, "/?#")
	if end < 0 {
		end = len(rest)
	}
	host, path := rest[:end], rest[end:]
	at := strings.LastIndex(host, "@") + 1
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return strings.ToLower(scheme) + "://" + host[:at] + strings.ToLower(host[at:]) + path
}

// siteOf is the exact name of the host of an address.
func siteOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	return strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
}

// call follows a call that was asked about. Pi repeats the ids, so one that is
// not of the web forgets an earlier one that did not end.
func (w *webSeen) call(p permissionRequest) {
	delete(w.calls, p.ID)
	if !ofTheWeb(p) {
		return
	}
	var in map[string]any
	if json.Unmarshal(p.Input, &in) != nil {
		return
	}
	if w.calls == nil {
		w.calls = map[string]webCall{}
	}
	w.calls[p.ID] = webCall{
		search:  searches(p) || p.Web == "search",
		fetch:   fetches(p),
		stored:  p.Web == webStored || p.Tool == "get_search_content",
		queries: queriesOf(in),
		input:   in,
	}
	var walk func(v any)
	walk = func(v any) {
		switch v := v.(type) {
		case string:
			for _, address := range addresses(v) {
				w.written = with(w.written, address)
			}
		case []any:
			for _, e := range v {
				walk(e)
			}
		case map[string]any:
			for _, e := range v {
				walk(e)
			}
		}
	}
	walk(in)
}

// ended takes what a call brought, if it is of the web and did not fail.
func (w *webSeen) ended(id, text string, failed bool) {
	call, ok := w.calls[id]
	if !ok {
		return
	}
	delete(w.calls, id)
	if failed {
		return
	}
	for _, address := range w.brought(call, text) {
		if !w.written[address] {
			w.seen = with(w.seen, address)
		}
	}
}

// brought are the addresses of a result that no model wrote: the sources a
// search lists and those of a page that was read. An answer or a summary may
// have any address put together by the model that wrote it.
func (w *webSeen) brought(c webCall, text string) []string {
	var out []string
	switch {
	case c.search:
		var pages []chat.Page
		if sourceCheck.MatchString(text) {
			if at := checkSources.FindAllStringIndex(text, -1); at != nil {
				pages = sources(text[at[len(at)-1][0]:], 1)
			}
		} else {
			pages = sources(text, c.queries)
		}
		for _, page := range pages {
			out = append(out, addresses(page.URL)...)
		}
	case c.fetch:
		if slices.ContainsFunc(fetched(c.input), isVideo) {
			for _, m := range responseID.FindAllStringSubmatch(text, -1) {
				w.videos = with(w.videos, m[1])
			}
		} else if !modelWrote(c.input) {
			out = addresses(text)
		}
	case c.stored:
		// only a page starts so: a search has its answer, a check its reasons
		if id, _ := c.input["responseId"].(string); strings.HasPrefix(text, "# ") && !w.videos[id] {
			out = addresses(text)
		}
	}
	return out
}

// What the tools of the web write: how a check of sources starts, where its list
// is, and the id they keep a result under.
var (
	sourceCheck  = regexp.MustCompile(`^# Source check:`)
	checkSources = regexp.MustCompile(`(?m)^## Sources$`)
	responseID   = regexp.MustCompile(`responseId:? "([^"]+)"`)
)

// isVideo reports whether what is read of the address is told by a model.
func isVideo(address string) bool {
	site := siteOf(address)
	return site == "youtu.be" || site == "youtube.com" || strings.HasSuffix(site, ".youtube.com")
}

// modelWrote reports whether the call to read pages asks a model for the text.
func modelWrote(in map[string]any) bool {
	if mode, _ := in["mode"].(string); mode == "answer" || mode == "extract" {
		return true
	}
	return slices.ContainsFunc([]string{"prompt", "answerModel", "model", "fields"}, func(key string) bool {
		return in[key] != nil && in[key] != "" && in[key] != false
	})
}

// queriesOf is how many searches a call asks for.
func queriesOf(in map[string]any) int {
	list, _ := in["queries"].([]any)
	var found []string
	for _, q := range list {
		if text, ok := q.(string); ok && text != "" && !slices.Contains(found, text) {
			found = append(found, text)
		}
	}
	return max(len(found), 1)
}

// told takes the addresses of a message of the person.
func (w *webSeen) told(message string) {
	for _, address := range addresses(message) {
		w.seen = with(w.seen, address)
	}
}

// fetchConsent lets pages be read if every one of them was seen, is of a site
// with a yes or, out of Manual, carries no data, and else asks. With the session
// of the browser it asks every time, in every mode. In Auto what would be read
// without asking is reviewed, unless each site has its yes.
func (s *Session) fetchConsent(request string, p permissionRequest) {
	var in map[string]any
	_ = json.Unmarshal(p.Input, &in) // webBlocked already refused what is not one
	auth := in["auth"] != nil && in["auth"] != false
	auto := s.grants.mode == chat.ModeAuto
	manual := s.grants.mode != chat.ModeDynamic && s.grants.mode != chat.ModeYolo && !auto
	var sites []string
	for _, address := range fetched(in) {
		site := siteOf(address)
		if auth || !s.web.seen[canonical(address)] && !s.grants.sites[site] && (manual || carries(address)) {
			if !slices.Contains(sites, site) {
				sites = append(sites, site)
			}
		}
	}
	if !auth && len(sites) == 0 && s.stopping == nil {
		if auto {
			s.reviewFetch(request, p, fetched(in))
			return
		}
		s.decide(request, s.letRun(p))
		return
	}
	covers := reach{covers: chat.CoversSite, sites: sites}
	if auth || len(sites) == 0 {
		covers = reach{covers: chat.CoversOnce}
	}
	q := &question{id: request, kind: chat.AskPermission, reach: covers, call: p}
	s.open(q, chat.Ask{Kind: q.kind, Tool: p.ID, Title: p.Tool, Message: string(p.Input), Covers: covers.covers, Site: strings.Join(sites, ", ")})
}

// reviewFetch is fetchConsent in Auto of what would be read without asking.
func (s *Session) reviewFetch(request string, p permissionRequest, addresses []string) {
	var sites []string
	for _, address := range addresses {
		if site := siteOf(address); !s.grants.sites[site] && !slices.Contains(sites, site) {
			sites = append(sites, site)
		}
	}
	if len(addresses) > 0 && len(sites) == 0 {
		s.decide(request, s.letRun(p))
		return
	}
	covers := reach{covers: chat.CoversSite, sites: sites}
	if len(sites) == 0 {
		covers = reach{covers: chat.CoversOnce}
	}
	s.review(request, p, covers, chat.Ask{Kind: chat.AskPermission, Tool: p.ID, Title: p.Tool,
		Message: string(p.Input), Covers: covers.covers, Site: strings.Join(sites, ", ")})
}
