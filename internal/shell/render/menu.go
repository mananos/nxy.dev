package render

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// Menu is a list to choose from, or only to be read: over a conversation it is in
// a window, and at the start it takes the place of the box.
type Menu struct {
	Kind  MenuKind
	Title string
	// Search is what the row of the search says while empty: a list without it
	// is not searched.
	Search  string
	Filter  string      // what was written to narrow the list
	Empty   string      // said when there are no entries
	Entries []MenuEntry // the ones that pass the filter
	// All are those of the list, filtered or not: it keeps the size they ask for
	// while it is searched. Nil if Entries are all.
	All []MenuEntry
	// Selected is the entry chosen; of a list only to be read, the first row
	// shown.
	Selected int
	Info     bool // only to be read
	// Note says which entry is the one in use, and Help which keys it takes,
	// instead of what every list says.
	Note, Help string
	// Ask, if set, is a question under the entries, which takes the keys.
	Ask *MenuAsk
}

// MenuAsk is a question about an entry of a Menu.
type MenuAsk struct {
	Question, Note string // Note goes after the question
	Options        []string
	Marked         int // the chosen option
}

// MenuEntry is one line of a Menu. Entries of the same Group go together.
type MenuEntry struct {
	Group string
	// Lead goes before Text, dim, in a column as wide as the widest of the list.
	Lead    string
	Text    string
	Current bool // the one in use
	// About says what the entry is, under its name; empty says nothing.
	About string
	// Levels are those to choose from of the entry, and Level the one marked,
	// -1 for none.
	Levels []string
	Level  int
}

// menuRows draws a menu in at most most rows, with its help under it. It is how
// a list is seen out of a window. A framed one has its title on the line.
func menuRows(w *words.Words, m Menu, width, most int, framed, noColor bool) (out []row, cursorRow, cursorCol int) {
	n, lead := most-1, 0
	if framed {
		n, lead = most-2, talkMargin
	}
	var foot []row
	if n >= 2 {
		foot = menuKeys(w, m, width-lead, noColor)
		foot = foot[:min(len(foot), n-1)]
		n -= len(foot)
	}
	title, body, cursorRow, cursorCol, through := menuBody(w, m, width, n, framed, noColor)
	st := edge(true, noColor) // every window has the frame of the lists
	out = enclosed(title, body, width, framed, st)
	if framed {
		sidebar(out, through, width, st)
	}
	for _, r := range foot {
		out = append(out, indented(r, lead))
	}
	return out, cursorRow, min(cursorCol, max(width-1, 0))
}

// menuKeys are the rows that say which keys a menu takes, of width cells.
func menuKeys(w *words.Words, m Menu, width int, noColor bool) []row {
	said := "shell.menu.help"
	if m.Info {
		said = "shell.menu.help_info"
	}
	return keyRows(cmp.Or(m.Help, w.Say(said)), width, noColor)
}

// menuBody is what a menu of width cells says on the line of its title, and the
// rows under it, at most n of them, which scroll to keep the selected entry in
// view. The cursor goes after what is written in the search, and nowhere in a
// list without one: its row counts that of the title, and its column the sides
// of a framed one.
func menuBody(w *words.Words, m Menu, width, n int, framed, noColor bool) (title []canvas.Cell, out []row, cursorRow, cursorCol int, through scrolled) {
	cursorRow = noCursor
	searched := !m.Info && m.Search != "" && n >= 2
	// not oneLine: a space just written is seen
	filter := strings.ReplaceAll(Clean(m.Filter), "\n", " ")

	var onTitle []span // what was written, with no row for it
	if !m.Info && !searched && m.Search != "" && filter != "" {
		onTitle = []span{{filter, plain}}
	}
	title = titleOf(m.Title, false, true, onTitle, noColor)
	if onTitle != nil {
		cursorRow, cursorCol = 0, row(title).width()
		if framed { // the corner, a piece of line and a space are before it
			cursorCol += 3
		}
	}

	if n <= 0 {
		return title, nil, cursorRow, cursorCol, through
	}
	var search []row
	if searched {
		var field row
		field, cursorCol = searchRow(w, m, filter, width, framed, noColor)
		search, cursorRow = []row{field}, 1
		n--
	}
	var asked []row
	if m.Ask != nil {
		asked = askRows(m, width, framed, noColor)
		// in little room its options stay, and an entry
		asked = asked[max(len(asked)-max(n-1, 0), 0):]
		n -= len(asked)
	}
	rows, through := airedRows(w, m, width, n, searched, framed, noColor)
	through.at += len(search)
	return title, append(search, append(rows, asked...)...), cursorRow, cursorCol, through
}

// askRows are the question of a list, after a row of air, and its options with
// the chosen one marked.
func askRows(m Menu, width int, framed, noColor bool) []row {
	inner, indent, _ := menuMargins(m, width, framed)
	asked := line{spans: []span{{oneLine(m.Ask.Question), attention}, {"  " + oneLine(m.Ask.Note), dim}}}
	out := []row{{}}
	for _, r := range wrap(asked, inner, noColor) {
		out = append(out, indented(r, indent))
	}
	options, from, _, _ := optionRows(m.Ask.Options, m.Ask.Marked, max(inner-2, 2), noColor)
	for i, r := range options {
		out = append(out, indented(r, indent+2))
		if i == from && !noColor {
			side := width
			if framed {
				side = max(width-2, 0)
			}
			out[len(out)-1] = striped(out[len(out)-1:], selectedBehind, side)[0]
		}
	}
	return out
}

// airy reports whether the list has more room: those of the models and of the
// modes.
func (m Menu) airy() bool { return (m.Kind == MenuModel || m.Kind == MenuMode) && !m.Info }

// menuMargins are the cells of the lines of a list of width cells and those
// before them. airy has an empty row over and under its entries.
func menuMargins(m Menu, width int, framed bool) (inner, indent int, airy bool) {
	// the list has a space on each side of the frame; the models have more room:
	// further from the side, and air around
	if !framed {
		return width, 0, false
	}
	inner = max(width-4, 2)
	if m.airy() {
		return max(inner-1, 2), 2, true
	}
	return inner, 1, false
}

// searchRow is the row of the search, with filter written in it, and the column
// of the cursor.
func searchRow(w *words.Words, m Menu, filter string, width int, framed, noColor bool) (out row, cursorCol int) {
	inner, indent, _ := menuMargins(m, width, framed)
	label := w.Say("shell.menu.search") + "  "
	shown := filter
	// of a long search the end is what is seen
	for Width(shown) > max(inner-Width(label)-1, 1) {
		g, _ := canvas.Cluster(shown)
		shown = shown[len(g):]
	}
	styles := theme(noColor)
	said := canvas.Cells(shown, styles[plain])
	if shown == "" {
		said = canvas.Cells(m.Search, styles[dim])
	}
	field := append(row(canvas.Cells(label, styles[dim])), said...)
	cursorCol = indent + Width(label) + Width(shown)
	if framed {
		cursorCol++ // the side of the frame
	}
	return indented(canvas.Truncate(field, inner), indent), cursorCol
}

// airedRows are the entries of a list in at most n rows, with their air and the
// chosen one marked; through tells where they start and what is not seen.
func airedRows(w *words.Words, m Menu, width, n int, searched, framed, noColor bool) ([]row, scrolled) {
	inner, indent, airy := menuMargins(m, width, framed)
	// air is what the rows of a list have around them in n rows
	air := func(rows []row, n int) (before, after int) {
		switch {
		case airy && len(rows) <= n-2:
			return 1, 1
		case searched && len(rows) < n:
			return 1, 0
		}
		return 0, 0
	}
	if !m.Info { // what is only read takes what there is
		n = min(n, menuMost)
	}
	// the rows that all the entries ask for are those it takes
	if m.All != nil {
		full := m
		full.Entries, full.Selected = m.All, 0
		all, _, _, _ := listRows(w, full, inner, n, noColor)
		before, after := air(all, n)
		n = before + len(all) + after
	}
	rows, chosen, above, below := listRows(w, m, inner, n, noColor)
	listed := len(rows)
	for i := range rows {
		rows[i] = indented(rows[i], indent)
	}
	if chosen >= 0 && !noColor {
		side := width
		if framed {
			side = max(width-2, 0)
		}
		rows[chosen] = striped(rows[chosen:chosen+1], selectedBehind, side)[0]
	}
	before, after := air(rows, n)
	through := scrolled{at: before, rows: listed, above: above, below: below}
	rows = append(append(make([]row, before), rows...), make([]row, after)...)
	for m.All != nil && len(rows) < n {
		rows = append(rows, row{})
	}
	return rows, through
}

// effortSaid is the level of the entry chosen, between the marks of the keys
// that change it: a dash if none is marked.
func effortSaid(level string) string { return "‹ " + cmp.Or(level, "—") + " ›" }

// effortWidth are the cells of the column of the levels, 0 without them: the
// same whichever is marked.
func effortWidth(entries []MenuEntry) (n int) {
	for _, e := range entries {
		for _, level := range e.Levels {
			n = max(n, Width(effortSaid(oneLine(level))))
		}
	}
	return n
}

// levelOf is the level marked of e, empty if none is.
func levelOf(e MenuEntry) string {
	if e.Level < 0 || e.Level >= len(e.Levels) {
		return ""
	}
	return oneLine(e.Levels[e.Level])
}

// noteOf says that an entry is the one in use; the models have a mark before it.
func noteOf(w *words.Words, m Menu) string {
	if m.Note != "" {
		return "✓ " + m.Note
	}
	return w.Say("shell.menu.current")
}

// listRows are the n rows of the entries that are shown, which of them is
// that of the chosen one, -1 for none, and how many are over and under them.
func listRows(w *words.Words, m Menu, width, n int, noColor bool) ([]row, int, int, int) {
	if m.Info {
		return readRows(m, width, n, noColor)
	}
	return aroundChosen(entryLines(w, m, width), m, width, n, noColor)
}

// readRows are those of a list only to be read, from the row Selected: nothing
// of it is cut.
func readRows(m Menu, width, n int, noColor bool) ([]row, int, int, int) {
	var all []line
	for _, e := range m.Entries {
		all = append(all, text(oneLine(e.Text), plain))
	}
	if len(all) == 0 {
		all = []line{text(m.Empty, dim)}
	}
	var rows []row
	for _, l := range all {
		rows = append(rows, wrap(l, width, noColor)...)
	}
	from := max(min(m.Selected, len(rows)-n), 0)
	to := min(from+n, len(rows))
	return rows[from:to], -1, from, len(rows) - to
}

// entryColumns are where the parts of an entry go: the name, the mark of the one
// in use and, at the right, the level.
type entryColumns struct {
	width, column, levels int
	note                  string
	lead                  int  // cells of the column of the leads, with its air; 0 without them
	others                bool // there is room for the levels of those not chosen
}

// entryColumnsOf are those of the entries of m on width cells. With no room for
// them, the levels of those not chosen give way.
func entryColumnsOf(w *words.Words, m Menu, width int) entryColumns {
	names := 0
	for _, e := range m.Entries {
		names = max(names, Width(oneLine(e.Text)))
	}
	c := entryColumns{width: width, column: max(names+3, min(width/menuColumnPart, menuColumnMost)),
		levels: effortWidth(m.Entries), note: noteOf(w, m), lead: leadWidth(m.Entries)}
	c.others = !slices.ContainsFunc(m.Entries, func(e MenuEntry) bool { return c.taken(e)+2+c.levels > width })
	return c
}

// leadWidth are the cells of the column of the leads, 0 without them.
func leadWidth(entries []MenuEntry) (n int) {
	for _, e := range entries {
		if said := oneLine(e.Lead); said != "" {
			n = max(n, Width(said)+leadAir)
		}
	}
	return n
}

// leadAir are the cells between a lead and its text.
const leadAir = 3

// gap are the cells between the name of the one in use and its mark.
func (c entryColumns) gap(name string) int {
	if c.levels > 0 && 2+c.column+Width(c.note) <= c.width-c.levels-2 {
		return c.column - Width(name)
	}
	return 2
}

// taken are the cells of the name and the mark of e.
func (c entryColumns) taken(e MenuEntry) int {
	name := oneLine(e.Text)
	if !e.Current {
		return 2 + c.lead + Width(name)
	}
	return 2 + c.lead + Width(name) + c.gap(name) + Width(c.note)
}

// entry are the lines of e: its own and, under it, that of the level of the
// chosen one if it does not fit.
func (c entryColumns) entry(e MenuEntry, chosen bool) []line {
	lead, st := span{"  ", plain}, plain
	if chosen {
		lead, st = span{"› ", live}, bold
	}
	name := oneLine(e.Text)
	spans := []span{lead}
	if c.lead > 0 {
		date := oneLine(e.Lead)
		spans = append(spans, span{date + strings.Repeat(" ", c.lead-Width(date)), dim})
	}
	spans = append(spans, span{name, st})
	if e.Current {
		spans = append(spans, span{strings.Repeat(" ", c.gap(name)) + c.note, code})
	}
	var under []line
	if len(e.Levels) > 0 {
		said, look := levelOf(e), dim
		if chosen {
			said, look = effortSaid(said), plain
		} else if !c.others {
			said = ""
		}
		switch space := c.width - c.levels - c.taken(e); {
		case said == "":
		case space >= 2:
			spans = append(spans, span{strings.Repeat(" ", space) + said, look})
		case chosen: // that of the chosen one is never left out
			under = []line{{spans: []span{{"    " + said, look}}, cut: true}}
		}
	}
	if e.About != "" {
		under = append(under, line{spans: []span{{"    " + oneLine(e.About), dim}}, cut: true})
	}
	return append([]line{{spans: spans, cut: true}}, under...)
}

// listLines are the lines of all the entries of a list.
type listLines struct {
	lines     []line
	group     []int // of each line, the one that names its group; -1 for none
	at, below int   // the line of the chosen one and those of it after its own
}

// add appends lines of the group named at header.
func (l *listLines) add(header int, lines ...line) {
	for _, one := range lines {
		l.lines, l.group = append(l.lines, one), append(l.group, header)
	}
}

// entryLines are those of the entries of m on width cells, each group after its
// name.
func entryLines(w *words.Words, m Menu, width int) listLines {
	var out listLines
	columns, header := entryColumnsOf(w, m, width), -1
	for i, e := range m.Entries {
		if e.Group != "" && (i == 0 || e.Group != m.Entries[i-1].Group) {
			if len(out.lines) > 0 { // air between the groups
				out.add(-1, line{})
			}
			header = len(out.lines)
			out.add(header, text(oneLine(e.Group), bold))
		}
		lines := columns.entry(e, i == m.Selected)
		if i == m.Selected {
			out.at, out.below = len(out.lines), len(lines)-1
		}
		out.add(header, lines...)
	}
	if len(out.lines) == 0 {
		out.add(-1, text(m.Empty, dim))
	}
	return out
}

// aroundChosen are the n rows of all around the chosen one, as listRows tells
// them.
func aroundChosen(all listLines, m Menu, width, n int, noColor bool) ([]row, int, int, int) {
	at := all.at
	from := max(min(at-n/2, len(all.lines)-n), 0)
	if n > all.below {
		from = max(from, at+all.below+1-n)
	}
	shown := all.lines[from:min(from+n, len(all.lines))]
	var rows []row
	for i, l := range shown {
		// the group of the first one shown stays in view
		if i == 0 && n > 1 && from != at && all.group[from] >= 0 {
			l = all.lines[all.group[from]]
		}
		rows = append(rows, wrap(l, width, noColor)[0])
	}
	chosen := -1
	if len(m.Entries) > 0 && at-from < len(rows) {
		chosen = at - from
	}
	return rows, chosen, from, len(all.lines) - from - len(shown)
}

// menuWidth are the cells a framed list takes for none of its lines to be cut.
func menuWidth(w *words.Words, m Menu, noColor bool) int {
	help := keyRow(cmp.Or(m.Help, w.Say("shell.menu.help")), math.MaxInt, noColor).width() + talkMargin
	return max(menuEntries(w, m, noColor), help)
}

// menuEntries are those it takes for none of its entries to be cut.
func menuEntries(w *words.Words, m Menu, noColor bool) int {
	all := m.All // it is as wide while it is searched
	if all == nil {
		all = m.Entries
	}
	note, levels := 2+Width(noteOf(w, m)), effortWidth(all)
	if levels > 0 {
		levels += 2
	}
	entries, leads := 0, leadWidth(all)
	for _, e := range all {
		n := 2 + leads + Width(oneLine(e.Text)) // after the mark of the chosen one
		if e.Current {
			n += note
		}
		entries = max(entries, n+levels, Width(oneLine(e.Group)))
		if e.About != "" {
			entries = max(entries, 4+Width(oneLine(e.About))) // under the name
		}
	}
	return entries + 5 // the frame, the room at its sides and that of the models
}
