package pi

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// webDetails are the fields of the details of the tools of the web that are
// read, all of them together.
type webDetails struct {
	Error string `json:"error"`

	// of web_search
	QueryCount        int  `json:"queryCount"`
	SuccessfulQueries *int `json:"successfulQueries"`
	TotalResults      *int `json:"totalResults"`
	QueryProviders    []struct {
		Providers []string `json:"providers"`
	} `json:"queryProviders"`

	// of source_check
	SearchCount int  `json:"searchCount"`
	SourceCount *int `json:"sourceCount"`
	Artifact    *struct {
		Provider string      `json:"provider"`
		Sources  []chat.Page `json:"sources"`
		Errors   []struct {
			Error string `json:"error"`
		} `json:"errors"`
	} `json:"artifact"`

	// of fetch_content and get_search_content
	URLs        []string `json:"urls"`
	URL         string   `json:"url"`
	Title       string   `json:"title"`
	Successful  *int     `json:"successful"`
	Truncated   bool     `json:"truncated"`
	TotalChars  int      `json:"totalChars"`
	Length      int      `json:"contentLength"`
	Offset      int      `json:"offset"`
	Limit       int      `json:"limit"`
	Extractions []struct {
		URL   string `json:"url"`
		Error string `json:"error"`
	} `json:"extractions"`
}

var (
	// sourceLine is a result as web_search lists it.
	sourceLine = regexp.MustCompile(`(?m)^\d+\. (.*)\n {3}(https?://\S+)$`)
	// shownChars ends a page that was cut.
	shownChars = regexp.MustCompile(`Showing (\d+) of (\d+) chars`)
	// readLine is a page that was read, of several.
	readLine = regexp.MustCompile(`^- (.*) \(\d+ chars\)$`)

	// blockedAddress is what the extension says of an address that is not of the
	// internet, also of one it was sent to by a redirect.
	blockedAddress = regexp.MustCompile(`Blocked internal `)
	searchLimit    = regexp.MustCompile(`(?i)rate.?limit|quota|\b429\b`)
	// A searcher is a name that exists: not finding it is having no connection.
	// A page that is not found may only be a name that does not exist.
	noSearcher = regexp.MustCompile(`(?i)fetch failed|\bENOTFOUND\b|\bEAI_AGAIN\b|\bENETUNREACH\b|\bENETDOWN\b|search failed \(network\)`)
	noNetwork  = regexp.MustCompile(`\bEAI_AGAIN\b|\bENETUNREACH\b|\bENETDOWN\b`)
)

// web is what a tool of the web did, by what it says; nil for another tool or if
// it is not understood.
func (r *result) web(tool string, failed bool) *chat.Web {
	searching := actionOf(tool) == chat.ActionWebSearch
	if r == nil || !searching && actionOf(tool) != chat.ActionWebRead {
		return nil
	}
	var d webDetails
	if len(r.Details) > 0 && json.Unmarshal(r.Details, &d) != nil {
		return nil
	}
	// each block in its lines: nxy puts one before what the tool says
	var texts []string
	for _, b := range blocks(r.Content) {
		texts = append(texts, b.Text)
	}
	text := strings.Join(texts, "\n")
	if texts == nil {
		text = textOf(r.Content)
	}
	switch {
	case searching:
		return searched(tool, d, text, failed)
	default:
		return read(tool, d, text, failed)
	}
}

// searched is what web_search or source_check did.
func searched(tool string, d webDetails, text string, failed bool) *chat.Web {
	web := &chat.Web{}
	var names []string
	for _, q := range d.QueryProviders {
		names = append(names, q.Providers...)
	}
	if d.Artifact != nil && d.Artifact.Provider != "" {
		names = []string{d.Artifact.Provider}
	}
	var labels []string
	for _, name := range names {
		if name == "all" { // several at once, that did not say which
			continue
		}
		if label := searcherLabel(name); !slices.Contains(labels, label) {
			labels = append(labels, label)
		}
	}
	web.Searcher = strings.Join(labels, ", ")

	// why is what failed, if nothing could be searched
	why, none := "", false
	switch {
	case tool == "web_search" && d.QueryCount > 0 && d.SuccessfulQueries != nil:
		why, none = errorLines(text), *d.SuccessfulQueries == 0
	case tool == "source_check" && d.SearchCount > 0 && d.Artifact != nil:
		for _, e := range d.Artifact.Errors {
			why += e.Error + "\n"
		}
		none = len(d.Artifact.Errors) == d.SearchCount
	case failed && d.Error == "": // it was thrown, without details
		why, none = text, true
	default:
		return nil
	}
	if none {
		switch {
		case searchLimit.MatchString(why):
			web.Reason = chat.WebLimit
		case noSearcher.MatchString(why):
			web.Reason = chat.WebOffline
		default:
			return nil
		}
		return web
	}

	if tool == "source_check" {
		web.Pages, web.Found = d.Artifact.Sources, d.SourceCount
		return web
	}
	web.Pages = sources(text, d.QueryCount)
	web.Found = d.TotalResults
	// the total counts twice what two queries found
	if !d.Truncated && len(web.Pages) > 0 {
		n := len(web.Pages)
		web.Found = &n
	}
	return web
}

// errorLines are those where web_search says why a query failed: the line of
// the error and, when several searchers were tried, the list under it.
func errorLines(text string) string {
	var out []string
	listed := false
	for _, l := range strings.Split(text, "\n") {
		listed = strings.HasPrefix(l, "Error: ") || listed && strings.HasPrefix(l, "  - ")
		if listed {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

// noTitle is what Exa writes of a page without one.
var noTitle = regexp.MustCompile(`^N/A$`)

// sources are the pages web_search lists for that many queries, without those an
// answer names before them: only what follows the last mark of a list counts, as
// an answer may write its own. More parts than queries were made up by one, and
// then only the last list of all is taken.
func sources(text string, queries int) []chat.Page {
	var out []chat.Page
	seen := map[string]bool{}
	parts := []string{text}
	if split := strings.Split(text, "\n## Query: "); queries > 1 && len(split) <= queries+1 {
		parts = split
	}
	for _, part := range parts {
		if i := strings.LastIndex(part, "**Sources:**"); i >= 0 {
			part = part[i:]
		}
		for _, m := range sourceLine.FindAllStringSubmatch(part, -1) {
			if !seen[m[2]] {
				seen[m[2]] = true
				out = append(out, chat.Page{URL: m[2], Title: noTitle.ReplaceAllString(m[1], "")})
			}
		}
	}
	return out
}

// read is what fetch_content or get_search_content read.
func read(tool string, d webDetails, text string, failed bool) *chat.Web {
	urls := d.URLs
	if tool == "get_search_content" {
		urls = nil
		if d.URL != "" {
			urls = []string{d.URL}
		}
	}
	all := func() []chat.Page {
		var out []chat.Page
		for _, u := range urls {
			out = append(out, chat.Page{URL: u})
		}
		return out
	}
	why := d.Error
	if why == "" && (d.Successful != nil && *d.Successful == 0 || failed) {
		why = text
	}
	if why != "" {
		web := &chat.Web{Pages: all()}
		switch {
		case blockedAddress.MatchString(why):
			web.Reason = chat.WebLocal
		case noNetwork.MatchString(why):
			web.Reason = chat.WebOffline
		default:
			return nil
		}
		return web
	}
	if len(urls) == 0 {
		return nil
	}
	if len(urls) == 1 {
		web := &chat.Web{Pages: []chat.Page{{URL: urls[0], Title: d.Title}}}
		web.Part, web.Parts = part(tool, d, text)
		return web
	}
	return &chat.Web{Pages: several(d, text)}
}

// several are the pages that could be read of those asked for at once.
func several(d webDetails, text string) []chat.Page {
	var out []chat.Page
	// the list has a line for each address, in their order
	var lines []string
	for _, l := range strings.Split(text, "\n") {
		if strings.HasPrefix(l, "- ") {
			lines = append(lines, l)
		}
	}
	for i, u := range d.URLs {
		page := chat.Page{URL: u}
		if slices.ContainsFunc(d.Extractions, func(e struct {
			URL   string `json:"url"`
			Error string `json:"error"`
		}) bool {
			return e.URL == u && e.Error != ""
		}) {
			continue
		}
		if len(lines) == len(d.URLs) {
			if strings.HasPrefix(lines[i], "- "+u+": Error - ") {
				continue
			}
			if m := readLine.FindStringSubmatch(lines[i]); m != nil && m[1] != u {
				page.Title = m[1]
			}
		}
		out = append(out, page)
	}
	return out
}

// part is which piece of a long page was read, and of how many; 0 and 0 if it
// came whole or it cannot be told.
func part(tool string, d webDetails, text string) (int, int) {
	n, parts := 1, 0
	switch {
	case tool == "fetch_content" && d.Truncated:
		// the notice is at the end: the page may say the same
		found := shownChars.FindAllStringSubmatch(text, -1)
		if found == nil {
			return 0, 0
		}
		shown, err := strconv.Atoi(found[len(found)-1][1])
		if err != nil || shown <= 0 {
			return 0, 0
		}
		parts = ceil(d.TotalChars, shown)
	case tool == "get_search_content" && d.Limit > 0 && d.Offset >= 0:
		// a piece may start before the end of a part, as the second one does
		n = ceil(d.Offset, d.Limit) + 1
		parts = max(ceil(d.Length, d.Limit), n)
	}
	if parts < 2 {
		return 0, 0
	}
	return n, parts
}

func ceil(n, by int) int {
	out := n / by
	if n%by > 0 {
		out++
	}
	return out
}
