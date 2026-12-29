package scout

import (
	"cmp"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/jscompat"
	"github.com/mananos/nxy.dev/v2/internal/repomap"
)

const (
	maxPlaces        = 12
	maxPlacesPerFile = 3
)

// Place is somewhere to read: the file, the line and what there is there. Kind is the one of the
// definition, or "use" where something is only named. Source is "index", "text" or "codegraph".
type Place struct {
	Path   string `json:"path"`
	Line   int    `json:"line"`
	Kind   string `json:"kind"`
	Name   string `json:"name,omitempty"`
	Text   string `json:"text,omitempty"`
	Source string `json:"source"`
}

// Found is what Places answers. Codegraph is empty when it was not asked for.
type Found struct {
	Places    []Place
	Terms     []string
	Degraded  []string
	Codegraph string
}

var (
	symbolQuery = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]*(\.[A-Za-z_$][A-Za-z0-9_$]*)*$`)
	ansiCodes   = regexp.MustCompile("\x1b\\[[0-9;]*m")
	// a line that is only a place, which may have spaces in its name, and a place among other words
	wholePlace = regexp.MustCompile(`^(.+\.[A-Za-z0-9]+):(\d+)$`)
	somePlace  = regexp.MustCompile(`((?:[A-Za-z]:)?[^\s:()]+\.[A-Za-z0-9]+):(\d+)`)
	testFile   = regexp.MustCompile(`(?i:(^|/)(tests?|__tests__|testdata|spec|docs?)/|_test\.[a-z]+$|\.(test|spec)\.[a-z]+$|(^|/)test_[^/]*\.py$|\.(md|mdx|txt|rst|adoc)$)|Tests?\.(java|kt|cs|php|swift)$`)
)

// symbolOf is the name to look for when the query is one name and not a question.
func symbolOf(query string) string {
	q := strings.TrimSuffix(strings.Trim(query, " \t\r\n`\"'"), "()")
	if !symbolQuery.MatchString(q) {
		return ""
	}
	if dot := strings.LastIndex(q, "."); dot >= 0 {
		if repomap.RulesFor(repomap.Ext(q)) != nil {
			return "" // the name of a file
		}
		return q[dot+1:]
	}
	return q
}

// candidate is a place and what orders it: the group first (lower goes before), then how many
// terms it names and how many it has around.
type candidate struct {
	Place
	group, named, total int
}

type gathered struct {
	seen map[string]bool
	all  []candidate
}

func (g *gathered) add(c candidate) {
	k := c.Path + ":" + strconv.Itoa(c.Line)
	if g.seen[k] {
		return
	}
	g.seen[k] = true
	c.Text = jscompat.UTF16Prefix(c.Text, 200)
	g.all = append(g.all, c)
}

// few orders the places and keeps a short list: tests and documents at the end, a handful per file
// and none of a hidden one.
func (g *gathered) few(hidden func(string) bool) []Place {
	low := func(c candidate) int {
		if testFile.MatchString(c.Path) {
			return 1
		}
		return 0
	}
	// among tests and documents, what defines goes before what only names
	group := func(c candidate) int {
		if low(c) == 1 && c.Kind != "use" {
			return -1
		}
		return c.group
	}
	slices.SortStableFunc(g.all, func(a, b candidate) int {
		return cmp.Or(cmp.Compare(low(a), low(b)), cmp.Compare(group(a), group(b)),
			cmp.Compare(b.named, a.named), cmp.Compare(b.total, a.total),
			cmp.Compare(path.Clean(a.Path), path.Clean(b.Path)), cmp.Compare(a.Line, b.Line))
	})
	out := []Place{}
	perFile := map[string]int{}
	for _, c := range g.all {
		if len(out) == maxPlaces {
			break
		}
		if perFile[c.Path] == maxPlacesPerFile || hidden != nil && hidden(c.Path) {
			continue
		}
		perFile[c.Path]++
		out = append(out, c.Place)
	}
	return out
}

func definition(r repomap.Row) Place {
	return Place{Path: r.Path, Line: r.Line, Kind: r.Kind, Name: r.Name, Text: r.Sig, Source: "index"}
}

func naming(text string, terms []string) int {
	low, n := strings.ToLower(text), 0
	for _, t := range terms {
		if strings.Contains(low, strings.ToLower(t)) {
			n++
		}
	}
	return n
}

// Places answers where to read for a question or a symbol: a short list without repeats, out of the
// index, the exact text and, for who uses a symbol, codegraph. The index is brought up to date
// first. It never fails; what is missing is in Degraded.
func Places(query string, opts SearchOpts, e Engines) Found {
	symbol := symbolOf(query)
	identifiers, terms := []string{}, []string{symbol}
	if symbol == "" {
		identifiers, terms = QueryTerms(query)
	}
	f := Found{Places: []Place{}, Terms: terms}
	if len(terms) == 0 {
		f.Degraded = []string{"no-terms"}
		return f
	}
	if _, err := e.Build(opts.Rebuild); err != nil {
		f.Degraded = append(f.Degraded, "repomap:error")
	}
	g := &gathered{seen: map[string]bool{}}
	if symbol != "" {
		symbolPlaces(symbol, opts, e, g, &f)
	} else {
		questionPlaces(identifiers, terms, e, g, &f)
	}
	f.Places = g.few(e.Hidden)
	return f
}

func questionPlaces(identifiers, terms []string, e Engines, g *gathered, f *Found) {
	for _, t := range terms {
		for _, r := range e.Query(t, 100) {
			c := candidate{Place: definition(r), named: naming(r.Name, terms), total: naming(r.Name+" "+r.Path, terms)}
			if c.named == 0 {
				c.group = 2 // only its folder or file names a term
			}
			g.add(c)
		}
	}
	if !e.RgFound() {
		f.Degraded = append(f.Degraded, "rg:missing")
		return
	}
	asked := append(append([]string{}, identifiers...), terms...)
	for _, t := range asked[:min(len(asked), 5)] {
		for _, r := range e.Rg(t, RgOpts{MaxRows: 200}).Rows {
			n := naming(r.Text, terms)
			g.add(candidate{Place: Place{Path: r.Path, Line: r.Line, Kind: "use", Text: r.Text, Source: "text"}, group: 1, named: n, total: n})
		}
	}
}

// symbolPlaces gathers where the symbol is defined, who uses it and what else is named like it.
func symbolPlaces(symbol string, opts SearchOpts, e Engines, g *gathered, f *Found) {
	rows := e.Query(symbol, 200)
	for _, r := range rows {
		if strings.EqualFold(r.Name, symbol) {
			g.add(candidate{Place: definition(r)})
		}
	}
	users := 0
	if opts.Codegraph {
		res := e.Relations("callers", symbol)
		f.Codegraph = "ok"
		if res.OK {
			for _, p := range callersIn(res.Text) {
				users++
				g.add(candidate{Place: p, group: 1})
			}
		} else {
			f.Codegraph = res.Reason
			f.Degraded = append(f.Degraded, "codegraph:"+res.Reason)
		}
	} else {
		f.Codegraph = "disabled"
	}
	if users == 0 {
		if !e.RgFound() {
			f.Degraded = append(f.Degraded, "rg:missing")
		} else {
			for _, r := range e.Rg(symbol, RgOpts{Word: true, MaxRows: 200, MaxPerFile: maxPlacesPerFile + 1}).Rows {
				g.add(candidate{Place: Place{Path: r.Path, Line: r.Line, Kind: "use", Name: symbol, Text: r.Text, Source: "text"}, group: 1})
			}
		}
	}
	for _, r := range rows {
		g.add(candidate{Place: definition(r), group: 2})
	}
}

// callersIn reads the places codegraph callers prints: a line with the kind and the name of who
// calls and, under it, its file and line. The line of the definition asked about (with "—") is not one.
func callersIn(text string) []Place {
	var out []Place
	name := ""
	for _, line := range strings.Split(ansiCodes.ReplaceAllString(text, ""), "\n") {
		line = strings.TrimSpace(line)
		if strings.Contains(line, " — ") {
			continue
		}
		m := wholePlace.FindStringSubmatch(line)
		if m == nil {
			m = somePlace.FindStringSubmatch(line)
		}
		if m == nil {
			name = ""
			if words := strings.Fields(line); len(words) == 2 {
				name = words[1]
			}
			continue
		}
		n, _ := strconv.Atoi(m[2])
		p := strings.TrimPrefix(strings.ReplaceAll(m[1], `\`, "/"), "./")
		out = append(out, Place{Path: p, Line: n, Kind: "use", Name: name, Source: "codegraph"})
		name = ""
	}
	return out
}
