package render

import (
	"cmp"
	"math"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// Menu is a list that takes the place of the box: to choose from, or only to be
// read.
type Menu struct {
	Kind    MenuKind // what its plate says, if not only to be read
	Title   string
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
	// Levels are those to choose from of the entry chosen, and Level the one
	// marked, -1 for none.
	Levels []string
	Level  int
}

// menuRows draws a menu in at most most rows, which scroll to keep the
// selected entry in view, and finds where the cursor goes: after the filter. A
// framed one has its title on the line and its help under the frame.
func menuRows(w *words.Words, m Menu, width, most int, framed, noColor bool) (out []row, cursorCol int) {
	help := cmp.Or(m.Help, w.Say("shell.menu.help"))
	var title []canvas.Cell
	if m.Info {
		help = cmp.Or(m.Help, w.Say("shell.menu.help_info"))
		title = canvas.Cells(m.Title, theme(noColor)[bold])
	} else {
		said := []span{{m.Title + ": " + oneLine(m.Filter), bold}}
		if (m.Kind == MenuModel || m.Kind == MenuUpdate || m.Kind == MenuSupply) && strings.HasSuffix(m.Title, "?") {
			said = []span{{m.Title, bold}}
			if f := oneLine(m.Filter); f != "" {
				said = append(said, span{"  " + f, plain})
			}
		}
		title = titleOf(w.Say(plates[m.Kind]), false, false, said, noColor)
	}
	cursorCol = row(title).width()
	head, inner, over, lead := row(canvas.Truncate(title, width)), width, 1, 0
	st := edge(false, noColor)
	if framed {
		// the corner, a piece of line and a space are before the title; the list
		// has a space on each side
		head, inner, over, lead = frameTop(title, nil, width, st), max(width-4, 2), 2, talkMargin
		cursorCol += 3
	}
	out = []row{head}
	cursorCol = min(cursorCol, max(width-1, 0))
	n := most - over
	var foot []row
	if n >= 2 {
		if m.Help != "" && !m.Info {
			foot = []row{keyRow(help, width-lead, noColor)}
		} else {
			foot = wrap(line{spans: []span{{help, dim}}, cut: true}, width-lead, noColor)
		}
		n--
	}
	if n > 0 {
		// the models have more room: further from the side, and air around
		indent, side := 1, width
		if framed {
			side = max(width-2, 0)
			if m.Kind == MenuModel {
				indent, inner = 2, max(inner-1, 2)
			}
		}
		rows, chosen := listRows(w, m, inner, n, noColor)
		if framed {
			for i := range rows {
				rows[i] = indented(rows[i], indent)
			}
		}
		if chosen >= 0 && !noColor {
			rows[chosen] = striped(rows[chosen:chosen+1], selectedBehind, side)[0]
		}
		if framed && m.Kind == MenuModel && len(rows) <= n-2 {
			rows = append(append([]row{{}}, rows...), row{})
		}
		for _, r := range rows {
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
	return out, cursorCol
}

// levelLines is the line of the entry chosen with its levels, which go beside
// its name if they fit, or else below, and then only the marked one if need be.
func levelLines(w *words.Words, name line, e MenuEntry, width int, noColor bool) []line {
	chips := func(levels []string, marked int) row {
		out := row(canvas.Cells("   "+w.Say("shell.menu.levels")+" ", theme(noColor)[dim]))
		for i, level := range levels {
			st, chip := canvas.Style{Bg: canvas.RGB(0x2a2720)}, " "+level+" "
			switch {
			case noColor:
				st = canvas.Style{}
				if i == marked {
					st, chip = canvas.Style{Bold: true}, "["+level+"]"
				}
			case i == marked:
				st = canvas.Style{Bold: true, Fg: canvas.Background, Bg: canvas.Yellow}
			}
			out = append(out, canvas.Cells(" ", canvas.Style{})...)
			out = append(out, canvas.Cells(chip, st)...)
		}
		return out
	}
	drawn := func(cells row) line {
		return line{card: func(width int, _ bool) []row { return []row{canvas.Truncate(cells, width)} }}
	}
	under := chips(e.Levels, e.Level)
	var beside row
	for _, s := range name.spans {
		beside = append(beside, canvas.Cells(s.text, theme(noColor)[s.style])...)
	}
	beside = append(beside, under...)
	if beside.width() <= width {
		return []line{drawn(beside)}
	}
	if under.width() > width {
		one := max(e.Level, 0)
		under = chips(e.Levels[one:one+1], e.Level-one)
		if under.width() > width { // without the word before them
			under = under[len(under)-min(width, len(under)):]
		}
	}
	return []line{name, drawn(under)}
}

// listRows are the n rows of the entries that are shown, and which of them is
// that of the chosen one, -1 for none.
func listRows(w *words.Words, m Menu, width, n int, noColor bool) ([]row, int) {
	var all []line
	var group []int               // of each line, the one that names its group; -1 for none
	at, header, below := 0, -1, 0 // below: the rows of the chosen one after its own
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
		spans := []span{lead, {oneLine(e.Text), st}}
		if e.Current {
			spans = append(spans, span{"  " + cmp.Or(m.Note, w.Say("shell.menu.current")), code})
		}
		chosen := []line{{spans: spans, cut: true}}
		if i == m.Selected && len(e.Levels) > 0 {
			chosen = levelLines(w, chosen[0], e, width, noColor)
			below = len(chosen) - 1
		}
		for _, l := range chosen {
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
	note := 2 + Width(cmp.Or(m.Note, w.Say("shell.menu.current")))
	entries := 0
	for _, e := range m.Entries {
		n := 2 + Width(oneLine(e.Text)) // after the mark of the chosen one
		if e.Current {
			n += note
		}
		entries = max(entries, n, Width(oneLine(e.Group)))
	}
	entries += 5 // the frame, the room at its sides and that of the models
	help := keyRow(cmp.Or(m.Help, w.Say("shell.menu.help")), math.MaxInt, noColor).width() + talkMargin
	return max(entries, help)
}
