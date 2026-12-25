package render

import (
	"slices"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
)

// List is the list over the box, of commands or of what follows one, which keeps
// the keys of writing.
type List struct {
	Title    string
	Plain    bool        // the entries are not commands: they have no /
	Entries  []ListEntry // the ones that go with what is written
	Selected int
	Total    int // of those there are
}

// ListEntry is one entry of a List.
type ListEntry struct {
	Name, About string
	Match       []int // the runes of Name that were written
}

// selectedBehind is behind the chosen row of a list. With 256 colors it is a
// grey that still stands out of the ground.
var selectedBehind = canvas.RGB(0x33270a)

// listMost are the entries of a List in view.
const listMost = 5

// listOver draws the list of v over a box of width cells, in at most most rows.
// A low one has no frame.
func listOver(v View, width, most int, noColor bool) []row {
	l := v.List
	framed := most >= 3 && v.Height >= compactBelow
	n := min(len(l.Entries), listMost, most)
	if framed {
		n = min(n, most-2)
	}
	if n <= 0 {
		return nil
	}
	look := looks(noColor)
	from := min(max(l.Selected-n+1, 0), len(l.Entries)-n)
	named := 0
	for _, e := range l.Entries {
		named = max(named, Width(oneLine(e.Name))+1)
	}
	inner := width
	if framed {
		inner = max(width-2, 1)
	}
	var out []row
	for i := from; i < from+n; i++ {
		e, on := l.Entries[i], i == l.Selected
		lead := "   "
		if on {
			lead = " › "
		}
		r := row(canvas.Cells(lead, look(canvas.Yellow, 0, true)))
		if !l.Plain {
			r = append(r, canvas.Cells("/", look(canvas.Yellow, 0, on))...)
		}
		for at, c := range []rune(oneLine(e.Name)) {
			st := look(canvas.Text, 0, on)
			if slices.Contains(e.Match, at) {
				st = look(canvas.Yellow, 0, on)
			}
			r = append(r, canvas.Cells(string(c), st)...)
		}
		if about := oneLine(e.About); about != "" {
			color := canvas.Secondary
			if on {
				color = canvas.Text
			}
			r = append(r, canvas.Cells(strings.Repeat(" ", max(named-Width(oneLine(e.Name))-1, 0)+3), canvas.Style{})...)
			r = append(r, canvas.Cells(about, look(color, 0, false))...)
		}
		if on {
			out = append(out, behind(r, selectedBehind, inner, noColor))
			continue
		}
		out = append(out, canvas.Truncate(r, inner))
	}
	if !framed {
		return out
	}
	st := edge(false, noColor)
	title := canvas.Cells(l.Title, look(canvas.Text, 0, true))
	title = append(title, canvas.Cells("  "+v.Words.Say("shell.list.count", "shown", n, "total", l.Total), look(canvas.Secondary, 0, false))...)
	var more []canvas.Cell
	if from+n < len(l.Entries) {
		more = canvas.Cells(v.Words.Say("shell.list.more"), look(canvas.Faint, 0, false))
	}
	framing := []row{frameTop(title, more, width, st)}
	for _, r := range out {
		framing = append(framing, sided(r, width, st))
	}
	return append(framing, frameBottom(width, st))
}
