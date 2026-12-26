package render

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// Menu is a list that takes the place of the box: to choose from, or only to be
// read.
type Menu struct {
	Kind  MenuKind
	Title string
	// Search is what the row of the search says while empty: a list without it
	// is not searched.
	Search  string
	Filter  string      // what was written to narrow the list
	Empty   string      // said when there are no entries
	Entries []MenuEntry // the ones that pass the filter
	// Selected is the entry chosen; of a list only to be read, the first row
	// shown.
	Selected int
	Info     bool // only to be read
	// Note says which entry is the one in use, and Help which keys it takes,
	// instead of what every list says.
	Note, Help string
}

// MenuEntry is one line of a Menu. Entries of the same Group go together.
type MenuEntry struct {
	Group   string
	Text    string
	Current bool // the one in use
	// Levels are those to choose from of the entry, and Level the one marked,
	// -1 for none.
	Levels []string
	Level  int
}

// menuRows draws a menu in at most most rows, which scroll to keep the
// selected entry in view, and finds where the cursor goes: after what is written
// in the search, and nowhere in a list without one. A framed one has its title on
// the line and its help under the frame.
func menuRows(w *words.Words, m Menu, width, most int, framed, noColor bool) (out []row, cursorRow, cursorCol int) {
	cursorRow = noCursor
	n, lead := most-1, 0
	if framed {
		n, lead = most-2, talkMargin
	}
	var foot []row
	if n >= 2 {
		n--
		if m.Info {
			said := cmp.Or(m.Help, w.Say("shell.menu.help_info"))
			foot = wrap(line{spans: []span{{said, dim}}, cut: true}, width-lead, noColor)
		} else {
			foot = []row{keyRow(cmp.Or(m.Help, w.Say("shell.menu.help")), width-lead, noColor)}
		}
	}
	// the list has a space on each side of the frame; the models have more room:
	// further from the side, and air around
	inner, indent, airy := width, 0, false
	if framed {
		inner, indent = max(width-4, 2), 1
		if m.Kind == MenuModel && !m.Info {
			inner, indent, airy = max(inner-1, 2), 2, true
		}
	}
	searched := !m.Info && m.Search != "" && n >= 2
	// not oneLine: a space just written is seen
	filter := strings.ReplaceAll(Clean(m.Filter), "\n", " ")

	var title []canvas.Cell
	var onTitle []span // what was written, with no row for it
	if m.Info {
		title = canvas.Cells(m.Title, theme(noColor)[bold])
	} else {
		if !searched && m.Search != "" && filter != "" {
			onTitle = []span{{filter, plain}}
		}
		title = titleOf(m.Title, false, true, onTitle, noColor)
	}
	st := edge(!m.Info, noColor)
	head := row(canvas.Truncate(title, width))
	if framed {
		// the corner, a piece of line and a space are before the title
		head = frameTop(title, nil, width, st)
	}
	if onTitle != nil {
		cursorRow, cursorCol = 0, row(title).width()
		if framed {
			cursorCol += 3
		}
	}
	out = []row{head}

	if n > 0 {
		var search []row
		if searched {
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
			search = []row{indented(canvas.Truncate(field, inner), indent)}
			cursorRow, cursorCol = 1, indent+Width(label)+Width(shown)
			if framed {
				cursorCol++ // the side of the frame
			}
			n--
		}
		rows, chosen := listRows(w, m, inner, n, noColor)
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
		switch {
		case airy && len(rows) <= n-2:
			rows = append(append([]row{{}}, rows...), row{})
		case searched && len(rows) < n:
			rows = append([]row{{}}, rows...)
		}
		for _, r := range append(search, rows...) {
			if framed {
				r = sided(r, width, st)
			}
			out = append(out, r)
		}
	}
	if framed {
		out = append(out, frameBottom(width, st))
	}
	for _, r := range foot {
		out = append(out, indented(r, lead))
	}
	return out, cursorRow, min(cursorCol, max(width-1, 0))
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

// listRows are the n rows of the entries that are shown, and which of them is
// that of the chosen one, -1 for none.
func listRows(w *words.Words, m Menu, width, n int, noColor bool) ([]row, int) {
	var all []line
	var group []int               // of each line, the one that names its group; -1 for none
	at, header, below := 0, -1, 0 // below: the rows of the chosen one after its own

	// in columns: the name, the mark of the one in use and, at the right, the
	// level. With no room for them, those of the others give way
	note, levels, names := noteOf(w, m), effortWidth(m.Entries), 0
	for _, e := range m.Entries {
		names = max(names, Width(oneLine(e.Text)))
	}
	column := max(names+3, min(width/3, 28))
	// gap are the cells between the name of the one in use and its mark
	gap := func(name string) int {
		if levels > 0 && 2+column+Width(note) <= width-levels-2 {
			return column - Width(name)
		}
		return 2
	}
	taken := func(e MenuEntry) int { // the cells of the name and the mark
		name := oneLine(e.Text)
		if !e.Current {
			return 2 + Width(name)
		}
		return 2 + Width(name) + gap(name) + Width(note)
	}
	others := !slices.ContainsFunc(m.Entries, func(e MenuEntry) bool { return taken(e)+2+levels > width })

	for i, e := range m.Entries {
		if m.Info {
			all = append(all, text(oneLine(e.Text), plain))
			continue
		}
		if e.Group != "" && (i == 0 || e.Group != m.Entries[i-1].Group) {
			if len(all) > 0 { // air between the groups
				all, group = append(all, line{}), append(group, -1)
			}
			header = len(all)
			all, group = append(all, text(oneLine(e.Group), bold)), append(group, header)
		}
		lead, st := span{"  ", plain}, plain
		if i == m.Selected {
			lead, st, at = span{"› ", live}, bold, len(all)
		}
		name := oneLine(e.Text)
		spans := []span{lead, {name, st}}
		if e.Current {
			spans = append(spans, span{strings.Repeat(" ", gap(name)) + note, code})
		}
		var under []line
		if len(e.Levels) > 0 {
			said, look := levelOf(e), dim
			if i == m.Selected {
				said, look = effortSaid(said), plain
			} else if !others {
				said = ""
			}
			switch space := width - levels - taken(e); {
			case said == "":
			case space >= 2:
				spans = append(spans, span{strings.Repeat(" ", space) + said, look})
			case i == m.Selected: // that of the chosen one is never left out
				under = []line{{spans: []span{{"    " + said, look}}, cut: true}}
				below = len(under)
			}
		}
		for _, l := range append([]line{{spans: spans, cut: true}}, under...) {
			all, group = append(all, l), append(group, header)
		}
	}
	if len(all) == 0 {
		all = []line{text(m.Empty, dim)}
		group = []int{-1}
	}

	var rows []row
	if m.Info { // nothing of what is to be read is cut
		for _, l := range all {
			rows = append(rows, wrap(l, width, noColor)...)
		}
		from := max(min(m.Selected, len(rows)-n), 0)
		return rows[from:min(from+n, len(rows))], -1
	}
	from := max(min(at-n/2, len(all)-n), 0)
	if n > below {
		from = max(from, at+below+1-n)
	}
	shown := all[from:min(from+n, len(all))]
	for i, l := range shown {
		// the group of the first one shown stays in view
		if i == 0 && n > 1 && from != at && group[from] >= 0 {
			l = all[group[from]]
		}
		rows = append(rows, wrap(l, width, noColor)[0])
	}
	chosen := -1
	if len(m.Entries) > 0 && at-from < len(rows) {
		chosen = at - from
	}
	return rows, chosen
}

// menuWidth are the cells a framed list takes for none of its lines to be cut.
func menuWidth(w *words.Words, m Menu, noColor bool) int {
	note, levels := 2+Width(noteOf(w, m)), effortWidth(m.Entries)
	if levels > 0 {
		levels += 2
	}
	entries := 0
	for _, e := range m.Entries {
		n := 2 + Width(oneLine(e.Text)) // after the mark of the chosen one
		if e.Current {
			n += note
		}
		entries = max(entries, n+levels, Width(oneLine(e.Group)))
	}
	entries += 5 // the frame, the room at its sides and that of the models
	help := keyRow(cmp.Or(m.Help, w.Say("shell.menu.help")), math.MaxInt, noColor).width() + talkMargin
	return max(entries, help)
}
