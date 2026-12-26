package render

import (
	"slices"
	"strconv"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// The sections of the memory, in the order they are shown.
const (
	MemoryRules = iota
	MemoryGlobal
	MemoryLearnings
	MemorySections
)

var (
	memoryNames = [MemorySections]string{"shell.memory.rules", "shell.memory.global", "shell.memory.learnings"}
	// memoryAbout says what each section is
	memoryAbout = [MemorySections]string{"shell.memory.rules_about", "shell.memory.global_about", "shell.memory.learnings_about"}
)

// MemoryItem is a rule or a learning.
type MemoryItem struct {
	ID          string // what it is deleted by
	Alias, Text string
	Question    string // the one a rule answers
	Rule        bool
	Global      bool     // of all the projects of the person
	Where       []string // the files a rule is for; none is all of the project
	Files       []string // those of a learning
	Used, Cited int      // times of a rule, 0 if not known
	Seen        int      // times a learning came up
}

// Memory is the memory of the project, a view in a frame: the Painter puts what
// is searched and the keys under it.
type Memory struct {
	Words   *words.Words
	NoColor bool
	Project string // empty without one
	Loading bool
	Failed  string // why there is no memory; empty if there is
	// Sections are what is shown of each: with a search, only what matches it.
	Sections [MemorySections][]MemoryItem
	// All are those of each, searched or not: the window is as tall as the longest
	// asks for while it is searched. Empty if Sections are all.
	All               [MemorySections][]MemoryItem
	Section, Selected int
	Query             string
	Cursor            int // byte of Query the cursor is before
	Searching         bool
	Confirm           bool // the chosen one is about to be deleted
	Yes               bool // while it is asked, yes is marked and not no

	top     int      // the first row of the list that is shown
	through scrolled // what of the list is not seen on the last Rows
}

// chosen is the item the arrows are on.
func (m *Memory) chosen() (MemoryItem, bool) {
	items := m.Sections[m.Section]
	if m.Selected < 0 || m.Selected >= len(items) {
		return MemoryItem{}, false
	}
	return items[m.Selected], true
}

// tabs is the line of the sections with how many each has, and where in it the
// chosen one is: after from cells, taking size.
func (m *Memory) tabs() (l line, from, size int) {
	for i, key := range memoryNames {
		if i > 0 {
			l.spans = append(l.spans, span{"   ", plain})
		}
		name, count := m.Words.Say(key), " "+strconv.Itoa(len(m.Sections[i]))
		if i == m.Section {
			for _, s := range l.spans {
				from += Width(s.text)
			}
			size = Width(name + count)
			if m.NoColor {
				size += Width("[]")
			}
		}
		switch {
		case i != m.Section:
			l.spans = append(l.spans, span{name + count, dim})
		case m.NoColor:
			l.spans = append(l.spans, span{"[" + name + count + "]", bold})
		default:
			l.spans = append(l.spans, span{name, bold}, span{count, attention})
		}
	}
	return l, from, size
}

// rule is the line under the sections, thick under the chosen one, which starts
// after from cells and takes size.
func (m *Memory) rule(width, from, size int) row {
	n := max(width-2*talkMargin, from+size)
	thin := looks(m.NoColor)(canvas.Border, 0, false)
	out := canvas.Cells(strings.Repeat(" ", talkMargin)+strings.Repeat("─", from), thin)
	out = append(out, canvas.Cells(strings.Repeat("━", size), theme(m.NoColor)[attention])...)
	return append(out, canvas.Cells(strings.Repeat("─", n-from-size), thin)...)
}

// detail are the lines under the chosen item.
func (m *Memory) detail(it MemoryItem) []line {
	w := m.Words
	var names, values []string
	add := func(key, value string) {
		if value != "" {
			names, values = append(names, w.Say(key)), append(values, value)
		}
	}
	where := oneLine(strings.Join(it.Where, "  "))
	switch {
	case where != "":
	case it.Global:
		where = w.Say("shell.memory.all_projects")
	default:
		where = w.Say("shell.memory.all_project")
	}
	add("shell.memory.answers", oneLine(it.Question))
	add("shell.memory.valid", where)
	add("shell.memory.files", oneLine(strings.Join(it.Files, "  ")))
	var used []string
	if it.Used > 0 {
		used = append(used, w.Say("shell.memory.times", "n", it.Used))
	}
	if it.Cited > 0 {
		used = append(used, w.Say("shell.memory.cited", "n", it.Cited))
	}
	add("shell.memory.used", strings.Join(used, ", "))
	if it.Seen > 0 {
		add("shell.memory.seen", w.Say("shell.memory.times", "n", it.Seen))
	}
	column := 0
	for _, n := range names {
		column = max(column, Width(n)+2)
	}
	var out []line
	for i, n := range names {
		out = append(out, line{spans: []span{{strings.Repeat(" ", memoryIndent), plain},
			{n + strings.Repeat(" ", column-Width(n)), dim}, {values[i], plain}}, hang: memoryIndent + column})
	}
	return out
}

// cut are the rows of lines of the memory on width cells.
func (m *Memory) cut(width int, lines ...line) []row {
	return wrapAll(margined(lines), width, m.NoColor)
}

// aliased is the alias of an item and what goes after it, among items.
func aliased(items []MemoryItem) func(MemoryItem) (alias, pad string) {
	column := 0
	for _, it := range items {
		column = max(column, Width(oneLine(it.Alias)))
	}
	return func(it MemoryItem) (alias, pad string) {
		alias = oneLine(it.Alias)
		return alias, strings.Repeat(" ", max(memoryIndent-2-Width(alias), column-Width(alias)+1))
	}
}

// opened are the rows of the chosen item.
func (m *Memory) opened(it MemoryItem, alias, pad string, width int) []row {
	out := m.cut(width, line{spans: []span{{"› ", attention}, {alias + pad, attention}, {oneLine(it.Text), bold}}, hang: memoryIndent})
	return append(out, m.cut(width, m.detail(it)...)...)
}

// full are the rows of the longest section on width cells, with its air and
// whichever of its items is chosen.
func (m *Memory) full(width int) int {
	if m.Failed != "" || m.Loading {
		return 0
	}
	all := m.All
	if len(all[MemoryRules])+len(all[MemoryGlobal])+len(all[MemoryLearnings]) == 0 {
		all = m.Sections
	}
	tabs, _, _ := m.tabs()
	head, ruled := len(m.cut(width, tabs)), 0
	if head == 1 {
		ruled = 1
	}
	most := 0
	for section, items := range all {
		need := len(m.cut(width, text(m.Words.Say("shell.memory.empty"), dim)))
		if len(items) > 0 {
			name, tallest := aliased(items), 0
			for _, it := range items {
				alias, pad := name(it)
				tallest = max(tallest, len(m.opened(it, alias, pad, width)))
			}
			need = tallest + 2*(len(items)-1) // the others, each after an empty row
		}
		about := len(m.cut(width, text(m.Words.Say(memoryAbout[section]), dim)))
		most = max(most, head+ruled+about+1+need)
	}
	return most
}

// Rows are the sections and the items of the one chosen, with that one opened
// and always in view.
func (m *Memory) Rows(width, height int) [][]canvas.Cell {
	if height <= 0 {
		return nil
	}
	var head, list []row
	from, to := 0, 0 // the rows of the chosen one
	switch {
	case m.Failed != "":
		list = m.cut(width, text(oneLine(m.Failed), attention))
	case m.Loading:
		list = m.cut(width, text(m.Words.Say("shell.memory.loading"), dim))
	default:
		var apart bool
		head, apart = m.heading(width, height)
		list, from, to = m.listed(width, apart)
	}
	return m.gone(head, list, from, to, height)
}

// nothing are the rows said instead of the items of a section without them.
func (m *Memory) nothing(width int) []row {
	key := "shell.memory.empty"
	if m.Query != "" {
		key = "shell.memory.no_match"
	}
	return m.cut(width, text(m.Words.Say(key), dim))
}

// heading are the rows over the list, in height rows, and whether there is air
// between its items.
func (m *Memory) heading(width, height int) (head []row, apart bool) {
	items := m.Sections[m.Section]
	tabs, start, size := m.tabs()
	head = m.cut(width, tabs)
	ruled := 0 // the rows of the rule: there is none under sections in two rows
	if len(head) == 1 {
		ruled = 1
	}
	about := m.cut(width, text(m.Words.Say(memoryAbout[m.Section]), dim))

	// the air goes by the height and by the tallest that the list can be, not by
	// the chosen one, so that nothing jumps as the arrows move
	name, tallest := aliased(items), 0
	for _, it := range items {
		alias, pad := name(it)
		tallest = max(tallest, len(m.opened(it, alias, pad, width)))
	}
	need, gaps := len(items)-1+tallest, max(len(items)-1, 0)
	if len(items) == 0 {
		need = len(m.nothing(width))
	}
	spare := height - len(head) - len(about) - need
	if height >= memoryRoomy {
		spare = ruled + 1 + gaps
	}
	if ruled == 1 && spare >= ruled {
		head = append(head, m.rule(width, start, size))
	}
	head = append(head, about...)
	if spare >= ruled+1 {
		head = append(head, row{})
	}
	return head, spare >= ruled+1+gaps
}

// listed are the rows of the items of the section, with air between them if
// apart, and those from and to which the chosen one goes.
func (m *Memory) listed(width int, apart bool) (list []row, from, to int) {
	items := m.Sections[m.Section]
	if len(items) == 0 {
		return m.nothing(width), 0, 0
	}
	name := aliased(items)
	for i, it := range items {
		if i > 0 && apart {
			list = append(list, row{})
		}
		alias, pad := name(it)
		if i != m.Selected {
			list = append(list, m.cut(width, line{spans: []span{{"  ", plain}, {alias + pad, dim}, {oneLine(it.Text), plain}}, cut: true})...)
			continue
		}
		from = len(list)
		list = append(list, m.opened(it, alias, pad, width)...)
		to = len(list)
	}
	return list, from, to
}

// gone is head over what of list is seen in height rows, gone through as little
// as it takes to see the chosen one, which goes from from to to.
func (m *Memory) gone(head, list []row, from, to, height int) [][]canvas.Cell {
	if len(head) >= height {
		head = head[:max(height-1, 0)]
	}
	room := height - len(head)
	m.top = max(min(m.top, from), min(to-room, from))
	m.top = max(min(m.top, len(list)-room), 0)
	to = min(m.top+room, len(list))
	m.through = scrolled{at: len(head), rows: to - m.top, above: m.top, below: len(list) - to}
	list = list[m.top:to]
	var out [][]canvas.Cell
	for _, r := range slices.Concat(head, list) {
		out = append(out, r)
	}
	return out
}

// keyRows are the rows of the keys, as many whether it is searched or not, for
// the window not to move.
func (m *Memory) keyRows(width int, noColor bool) []row {
	out := keyRows(m.keys(), width, noColor)
	most := len(out)
	for _, key := range []string{"shell.memory.keys", "shell.memory.keys_searching", "shell.memory.keys_empty"} {
		most = max(most, len(keyRows(m.Words.Say(key), width, noColor)))
	}
	return append(out, make([]row, most-len(out))...)
}

// keys are those that do something as the view is.
func (m *Memory) keys() string {
	_, any := m.chosen()
	switch {
	case m.Failed != "" || m.Loading:
		return m.Words.Say("shell.memory.keys_closed")
	case m.Confirm:
		return m.Words.Say("shell.memory.keys_confirm")
	case m.Searching:
		return m.Words.Say("shell.memory.keys_searching")
	case !any:
		return m.Words.Say("shell.memory.keys_empty")
	}
	return m.Words.Say("shell.memory.keys")
}

// confirmRows are the question before deleting it and its options, in at most
// room rows if it can: the option marked is always seen.
func (m *Memory) confirmRows(it MemoryItem, width, room int, noColor bool) []row {
	asked := line{spans: []span{{" " + m.Words.Say("shell.memory.confirm", "name", oneLine(it.Alias)), attention}}, hang: 1}
	question := wrap(asked, width, noColor)
	marked := 0
	if m.Yes {
		marked = 1
	}
	said := []string{m.Words.Say("shell.memory.confirm_no"), m.Words.Say("shell.memory.confirm_yes")}
	options, from, to, _ := optionRows(said, marked, max(width-1, 2), noColor)
	options = following(options, from, to, max(room-len(question), 1))
	out := question[:min(len(question), max(room-len(options), 0))]
	if room > len(out)+len(options) {
		out = append(out, row{})
	}
	for _, r := range options {
		out = append(out, indented(r, 1))
	}
	return out
}

// memoryAsks is what goes under the list, width cells wide and in at most room
// rows if it can: what is searched, with the column of the cursor in it, or the
// question before deleting, with noCursor.
func memoryAsks(m *Memory, width, room int, noColor bool) (out []row, cursorCol int) {
	if it, ok := m.chosen(); ok && m.Confirm {
		return m.confirmRows(it, width, room, noColor), noCursor
	}
	styles := theme(noColor)
	lead := canvas.Cells(" / ", styles[bold])
	shown := Clean(m.Query) // not oneLine: a space just written is seen
	at := len(Clean(m.Query[:min(max(m.Cursor, 0), len(m.Query))]))
	// of a long search the end is what is seen
	for Width(shown) > max(width-4, 1) && at > 0 {
		g, _ := canvas.Cluster(shown)
		shown, at = shown[len(g):], max(at-len(g), 0)
	}
	cursorCol = 3 + Width(shown[:min(at, len(shown))])
	said := canvas.Cells(shown, styles[plain])
	if shown == "" && !m.Searching {
		said = canvas.Cells(m.Words.Say("shell.memory.search"), styles[dim])
	}
	return []row{canvas.Truncate(append(row(lead), said...), width)}, cursorCol
}

// Folded is s as it is searched, without case or accents.
func Folded(s string) string { return string(fold(s)) }
