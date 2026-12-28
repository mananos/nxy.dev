package render

import (
	"math"
	"slices"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// SettingRow is one option as it is seen, with everything already said.
type SettingRow struct {
	Name, Value string
	Note        string // empty says nothing
	Origin      string // whose the value is
	Own         bool   // it is the person's, which is lit
}

// SettingGroup are the options of one kind.
type SettingGroup struct {
	Name  string
	About string // what goes beside the name; empty says nothing
	Rows  []SettingRow
}

// Settings are the options of the person, a view in a frame: what is searched is
// over them, and the Painter puts the keys under them.
type Settings struct {
	Words   *words.Words
	NoColor bool
	Loading bool
	Warning string // why nothing can be changed; empty if it can
	// Groups are what is shown: with a search, only what matches it. All are
	// those of each, searched or not, empty if Groups are all: they keep the
	// columns and the window in place.
	Groups, All []SettingGroup
	Selected    int // among the rows of Groups
	Query       string
	Cursor      int // byte of Query the cursor is before

	top     int      // the first row of the list that is shown
	through scrolled // what of the list is not seen on the last Rows
}

func (s *Settings) all() []SettingGroup {
	if len(s.All) > 0 {
		return s.All
	}
	return s.Groups
}

// settingColumns are the cells of the names, of the values with their arrows and
// of whose they are.
type settingColumns struct{ name, value, origin int }

func (s *Settings) columns() (c settingColumns) {
	for _, g := range s.all() {
		for _, r := range g.Rows {
			c.name = max(c.name, Width(r.Name)+1)
			c.value = max(c.value, Width(r.Value)+4)
			c.origin = max(c.origin, Width(r.Origin))
		}
	}
	return c
}

// entry are the rows of one option. In a narrow one, what does not fit beside it
// goes under the chosen one.
func (s *Settings) entry(r SettingRow, chosen bool, c settingColumns, width int) []row {
	lead, name, value := span{"  ", plain}, plain, "  "+r.Value
	if chosen {
		lead, name, value = chosenLead, bold, "‹ "+r.Value+" ›"
	}
	origin := span{r.Origin, dim}
	if r.Own {
		origin.style = attention
	}
	spans := []span{{" ", plain}, lead}
	left := 1 + Width(lead.text) + c.name + c.value
	var under []line
	below := func(sp span) {
		if chosen && sp.text != "" {
			under = append(under, line{spans: []span{{"     ", plain}, sp}, hang: 5})
		}
	}
	if wide := left+c.origin+1 <= width; wide {
		spans = append(spans, span{r.Name + strings.Repeat(" ", c.name-Width(r.Name)), name},
			span{value + strings.Repeat(" ", c.value-Width(value)), plain})
		room := width - left - c.origin - 3 // two or more spaces before whose it is
		if r.Note != "" && Width(r.Note) <= room {
			spans = append(spans, span{r.Note, dim})
			left += Width(r.Note)
		} else {
			below(span{r.Note, dim})
		}
		used := 0
		for _, sp := range spans {
			used += Width(sp.text)
		}
		spans = append(spans, span{strings.Repeat(" ", max(width-1-used-Width(r.Origin), 1)), plain}, origin)
	} else {
		spans = append(spans, span{r.Name, name}, span{" " + value, plain})
		below(span{r.Note, dim})
		below(origin)
	}
	out := wrap(line{spans: spans, hang: 3}, width, s.NoColor)
	for _, l := range under {
		out = append(out, wrap(l, width, s.NoColor)...)
	}
	if chosen && !s.NoColor {
		out = striped(out, selectedBehind, width)
	}
	return out
}

// listed are the rows of the groups, and those from and to which the chosen
// option goes, with the name of its group if it is the first of it. -1 chooses
// none.
func (s *Settings) listed(groups []SettingGroup, selected, width int) (list []row, from, to int) {
	c := s.columns()
	n := 0
	for i, g := range groups {
		if i > 0 {
			list = append(list, row{})
		}
		start := len(list)
		head := line{spans: []span{{" ", plain}, {g.Name, bold}}, hang: 1}
		if g.About != "" {
			head.spans = append(head.spans, span{"  " + g.About, dim})
		}
		list = append(list, wrap(head, width, s.NoColor)...)
		for j, r := range g.Rows {
			at := len(list)
			list = append(list, s.entry(r, n == selected, c, width)...)
			if n == selected {
				from, to = at, len(list)
				if j == 0 {
					from = start
				}
			}
			n++
		}
	}
	return list, from, to
}

// searched is what is seen of the search, with the column of the cursor in it.
func (s *Settings) searched(width int) (out row, cursorCol int) {
	styles := theme(s.NoColor)
	label := " " + s.Words.Say("shell.config.search") + "  "
	room := max(width-Width(label)-1, 1)
	shown := Clean(s.Query) // not oneLine: a space just written is seen
	at := len(Clean(s.Query[:min(max(s.Cursor, 0), len(s.Query))]))
	for Width(shown) > room && at > 0 { // of a long one the end is what is seen
		g, _ := canvas.Cluster(shown)
		shown, at = shown[len(g):], max(at-len(g), 0)
	}
	cursorCol = Width(label) + Width(shown[:min(at, len(shown))])
	said := canvas.Cells(shown, styles[plain])
	if s.Query == "" {
		said = canvas.Cells(s.Words.Say("shell.config.search_hint"), styles[dim])
	}
	return canvas.Truncate(append(row(canvas.Cells(label, styles[bold])), said...), width), min(cursorCol, max(width-1, 0))
}

// heading are the rows over the list.
func (s *Settings) heading(width int) []row {
	search, _ := s.searched(width)
	head := []row{search, {}}
	if s.Warning != "" {
		head = append(head, wrap(line{spans: []span{{" " + oneLine(s.Warning), attention}}, hang: 1}, width, s.NoColor)...)
		head = append(head, row{})
	}
	return head
}

// full are the rows of all the options on width cells, with one to spare.
func (s *Settings) full(width int) int {
	if s.Loading {
		return 0
	}
	list, _, _ := s.listed(s.all(), -1, width)
	return len(s.heading(width)) + len(list) + 1
}

// Rows are the search and the options, with the chosen one always in view.
func (s *Settings) Rows(width, height int) [][]canvas.Cell {
	if height <= 0 {
		return nil
	}
	var head, list []row
	from, to := 0, 0
	if s.Loading {
		list = wrap(text(" "+s.Words.Say("shell.config.loading"), dim), width, s.NoColor)
	} else {
		head = s.heading(width)
		list, from, to = s.listed(s.Groups, s.Selected, width)
		if len(list) == 0 && s.Query != "" {
			list = wrap(text(" "+s.Words.Say("shell.config.no_match"), dim), width, s.NoColor)
		}
	}
	var out [][]canvas.Cell
	out, s.top, s.through = gone(s.top, head, list, from, to, height)
	return out
}

// keys are those that do something as the view is.
func (s *Settings) keys() string {
	switch {
	case s.Loading:
		return s.Words.Say("shell.config.keys_closed")
	case s.Query == "":
		return s.Words.Say("shell.config.keys")
	case len(s.Groups) == 0:
		return s.Words.Say("shell.config.keys_empty")
	}
	return s.Words.Say("shell.config.keys_searching")
}

// keyRows are the rows of the keys, as many whatever is searched, for the window
// not to move.
func (s *Settings) keyRows(width int, noColor bool) []row {
	out := keyRows(s.keys(), width, noColor)
	most := len(out)
	for _, said := range []string{s.Words.Say("shell.config.keys"), s.Words.Say("shell.config.keys_searching")} {
		most = max(most, len(keyRows(said, width, noColor)))
	}
	return append(out, make([]row, most-len(out))...)
}

// settingsChrome is what goes around the options.
func settingsChrome(s *Settings, inner int, framed, noColor bool) paneChrome {
	out := paneChrome{title: titleOf(s.Words.Say("shell.config.title"), false, true, nil, noColor), width: inner}
	if !s.Loading {
		_, col := s.searched(inner)
		out.typing, out.atTop, out.cursorCol = true, true, col
		if framed {
			out.cursorCol++ // the side of the frame
		}
	}
	out.keys = func(bool) []row { return beside(s.keyRows(max(inner-2, 2), noColor)) }
	return out
}

// gone is head over what of list is seen in height rows, from the row top on,
// gone through as little as it takes to see the chosen one, which goes from from
// to to. It tells the row it starts on and what is not seen.
func gone(top int, head, list []row, from, to, height int) (out [][]canvas.Cell, first int, through scrolled) {
	if len(head) >= height {
		head = head[:max(height-1, 0)]
	}
	room := height - len(head)
	if height == math.MaxInt {
		room = math.MaxInt - len(head)
	}
	top = max(min(top, from), min(to-room, from))
	top = max(min(top, len(list)-room), 0)
	to = top + min(room, len(list)-top)
	through = scrolled{at: len(head), rows: to - top, above: top, below: len(list) - to}
	for _, r := range slices.Concat(head, list[top:to]) {
		out = append(out, r)
	}
	return out, top, through
}
