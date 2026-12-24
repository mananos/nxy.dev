package render

import "github.com/mananos/nxy.dev/v2/internal/words"

// Menu is a list that takes the place of the box: to choose from, or only to be
// read.
type Menu struct {
	Title   string
	Filter  string      // what was written to narrow the list
	Empty   string      // said when there are no entries
	Entries []MenuEntry // the ones that pass the filter
	// Selected is the entry chosen; of a list only to be read, the first row
	// shown.
	Selected int
	Info     bool // only to be read
}

// MenuEntry is one line of a Menu. Entries of the same Group go together.
type MenuEntry struct {
	Group   string
	Text    string
	Current bool // the one in use
}

// menuRows draws a menu in at most `most` rows, which scroll to keep the
// selected entry in view, and finds where the cursor goes: after the filter.
func menuRows(w *words.Words, m Menu, width, most int, noColor bool) (out []row, cursorCol int) {
	title, help := m.Title, w.Say("shell.menu.help")
	if m.Info {
		help = w.Say("shell.menu.help_info")
	} else {
		title += ": " + oneLine(m.Filter)
	}
	head := wrap(line{spans: []span{{title, attention}}, cut: true}, width, noColor)[0]
	out = []row{head}
	cursorCol = min(head.width, max(width-1, 0))
	n := most - 1
	var foot []row
	if n >= 3 {
		foot = wrap(line{spans: []span{{help, dim}}, cut: true}, width, noColor)
		n--
	}
	if n > 0 {
		out = append(out, listRows(w, m, width, n, noColor)...)
	}
	return append(out, foot...), cursorCol
}

// listRows are the n rows of the entries that are shown.
func listRows(w *words.Words, m Menu, width, n int, noColor bool) []row {
	var all []line
	var group []int // of each line, the one that names its group; -1 for none
	at, header := 0, -1
	for i, e := range m.Entries {
		if m.Info {
			all = append(all, text(oneLine(e.Text), plain))
			continue
		}
		if e.Group != "" && (i == 0 || e.Group != m.Entries[i-1].Group) {
			header = len(all)
			all, group = append(all, text(oneLine(e.Group), dim)), append(group, header)
		}
		lead, st := "  ", plain
		if i == m.Selected {
			lead, st, at = "→ ", bold, len(all)
		}
		s := lead + oneLine(e.Text)
		if e.Current {
			s += " · " + w.Say("shell.menu.current")
		}
		all, group = append(all, line{spans: []span{{s, st}}, cut: true}), append(group, header)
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
		return rows[from:min(from+n, len(rows))]
	}
	from := max(min(at-n/2, len(all)-n), 0)
	shown := all[from:min(from+n, len(all))]
	for i, l := range shown {
		// the group of the first one shown stays in view
		if i == 0 && n > 1 && from != at && group[from] >= 0 {
			l = all[group[from]]
		}
		rows = append(rows, wrap(l, width, noColor)[0])
	}
	return rows
}
