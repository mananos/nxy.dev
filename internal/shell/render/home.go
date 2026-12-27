package render

import (
	"slices"
	"strings"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// The start of a conversation is what is on the screen until its first message:
// the dog, the name, the saved conversations and the box, all centered, with no
// header nor panel. The notices stay in sight over them.

// Recent is a saved conversation that can be gone on with from the start.
type Recent struct {
	Title   string
	Updated time.Time // zero if it is not known
}

// Start reports whether a conversation is at its start: nothing was said, and
// nothing is on its way.
func Start(c chat.Chat) bool {
	return !c.Turn.Running && len(c.Queue.Steering) == 0 && len(c.Queue.FollowUp) == 0 &&
		!slices.ContainsFunc(c.Items, func(it chat.Item) bool { return it.Kind == chat.KindUser })
}

// untouched reports whether there is nothing of a conversation to read yet, but
// for its notices: the start is drawn then.
func untouched(c chat.Chat) bool {
	return Start(c) && !slices.ContainsFunc(c.Items, func(it chat.Item) bool { return it.Kind != chat.KindNotice })
}

// homed reports whether the screen is laid out as the start, which stays under
// a list or another view: in a low window it is that of a conversation.
func homed(v View) bool {
	return v.Height >= compactBelow && v.Sent.Text == "" && untouched(v.Chat) && asked(v) == nil
}

// AtHome reports whether the start has the screen, and its keys with it.
func AtHome(v View) bool { return v.Menu == nil && v.Pane == nil && homed(v) }

// logo is the name in blocks, and around it the mark of the brand: what goes
// before it and, after its last row, the cursor.
var (
	logoBefore = []string{"▀▄   ", " ▄▀  ", "▀    "}
	logo       = []string{"█▄  █ ▀▄ ▄▀ █   █", "█ ▀▄█  ▄▀▄   ▀█▀ ", "▀   ▀ ▀   ▀   ▀  "}
)

const logoCursor = " ▀▀"

// Logo are the rows of the mark with its name in blocks, all of them starting
// at the same column.
func Logo(noColor bool) [][]canvas.Cell {
	look := looks(noColor)
	mark := look(canvas.Yellow, 0, true)
	var out [][]canvas.Cell
	for i, l := range logo {
		r := canvas.Cells(logoBefore[i], mark)
		r = append(r, canvas.Cells(l, look(canvas.Text, 0, true))...)
		if i == len(logo)-1 {
			r = append(r, canvas.Cells(logoCursor, mark)...)
		}
		out = append(out, r)
	}
	return out
}

// markRow is the mark of the brand in one row.
func markRow(w *words.Words, noColor bool) row {
	look := looks(noColor)
	gold := look(canvas.Gold, 0, true)
	out := row(canvas.Cells("> ", gold))
	out = append(out, canvas.Cells(w.Say("shell.mark"), look(canvas.Text, 0, true))...)
	return append(out, canvas.Cells("_", gold)...)
}

// homeColumn is the column of the box and of the saved conversations in one of
// width cells: how wide it is and the cells before it.
func homeColumn(width int) (wide, pad int) {
	wide = min(width, homeWidth)
	return wide, (width - wide) / 2
}

// home is the start as a Pane: said are the rows of the conversation so far.
type home struct {
	view    View
	said    Pane
	noColor bool
}

// Rows are the notices of the conversation and, down to the box or the list in
// its place, the dog, the name and the saved conversations, which are left out
// with a list open. What does not fit gives way: first a smaller dog is taken,
// then there is none. The dog, the name and the saved conversations are seen
// whole or not at all.
func (h home) Rows(width, height int) [][]canvas.Cell {
	if height <= 0 {
		return nil
	}
	said := h.said.Rows(width, height)
	if h.view.Recents.Marked > 0 && len(said) >= height { // the one marked is seen
		said = said[len(said)-height+1:]
	}
	free := height - len(said)
	if len(said) > 0 {
		free-- // a row apart
	}
	wide, pad := homeColumn(width)
	var list []row
	// with a list or another view open the keys are its
	if h.view.Menu == nil && h.view.List == nil && h.view.Pane == nil {
		list = recentRows(h.view, wide, free, h.noColor)
		if h.view.Recents.Marked > 0 && len(list) == 0 {
			list = recentRows(h.view, wide, height-len(said), h.noColor)
		}
	}
	for i := range list {
		list[i] = indented(list[i], pad)
	}
	room := free - len(list)
	if len(list) > 0 {
		room-- // a row apart
	}
	art := h.art(width, room)
	if len(art) > 0 && len(list) > 0 {
		art = append(art, row{})
	}
	art = append(art, list...)
	// the notices stay where the conversation has them, at the top
	out := slices.Clip(said)
	if len(out) > 0 && len(art) > 0 && len(out)+len(art) < height {
		out = append(out, nil)
	}
	for range height - len(out) - len(art) {
		out = append(out, nil)
	}
	for _, r := range art {
		out = append(out, r)
	}
	return out
}

// recentRows are the saved conversations to go on with, each with how long ago
// it was, under their title and in at most height rows, among which is the one
// marked.
func recentRows(v View, width, height int, noColor bool) []row {
	if len(v.Recents.List) == 0 || height <= 0 {
		return nil
	}
	look := looks(noColor)
	var out []row
	for i, r := range v.Recents.List {
		marked := v.Recents.Marked == i+1
		lead := canvas.Cells("    ", canvas.Style{})
		if marked {
			lead = append(canvas.Cells("  ", canvas.Style{}), canvas.Cells("› ", look(canvas.Yellow, 0, true))...)
		}
		var age []canvas.Cell
		if said := agoWords(v.Words, v.Now, r.Updated); said != "" {
			age = canvas.Cells("  "+said, look(canvas.Faint, 0, false))
		}
		room := max(width-row(lead).width()-row(age).width()-2, 1)
		line := append(row(lead), canvas.Truncate(canvas.Cells(oneLine(r.Title), look(canvas.Text, 0, marked)), room)...)
		line = append(line, canvas.Cells(strings.Repeat(" ", max(width-2-line.width()-row(age).width(), 0)), canvas.Style{})...)
		out = append(out, canvas.Truncate(append(line, age...), width))
	}
	title := canvas.Truncate(indented(canvas.Cells(v.Words.Say("shell.home.title"), look(canvas.Secondary, 0, false)), talkMargin), width)
	if len(out) < height {
		return append([]row{title}, out...)
	}
	out, _ = window(out, max(v.Recents.Marked-1, 0), height)
	return out
}

// art is the biggest dog that fits whole over the name, or the smallest one
// beside it, or only the name, in at most width by height cells and centered.
func (h home) art(width, height int) (out []row) {
	var name []row
	for _, r := range Logo(h.noColor) {
		name = append(name, r)
	}
	nameWidth := name[len(name)-1].width()
	if height < len(name) || nameWidth > width {
		if height <= 0 {
			return nil
		}
		short := canvas.Truncate(markRow(h.view.Words, h.noColor), width)
		return []row{indented(short, (width-row(short).width())/2)}
	}
	centered := func() []row {
		for i := range name {
			name[i] = indented(name[i], (width-nameWidth)/2)
		}
		return name
	}
	dogs := Dogs(h.noColor)
	last := len(dogs) - 1
	for _, art := range dogs[:last] {
		dog := row(art[0]).width()
		if len(art)+len(name) > height || dog > width {
			continue
		}
		for _, cells := range art {
			out = append(out, indented(cells, (width-dog)/2))
		}
		if len(out)+len(name) < height { // the row of air gives way first
			out = append(out, row{})
		}
		return append(out, centered()...)
	}
	art := dogs[last]
	wide := row(art[0]).width() + besideGap + nameWidth
	if len(art) > height || wide > width {
		return centered()
	}
	top := (len(art) - len(name)) / 2
	for y, cells := range art {
		line := append(indented(cells, (width-wide)/2), canvas.Cells(strings.Repeat(" ", besideGap), canvas.Style{})...)
		if y >= top && y < top+len(name) {
			line = append(line, name[y-top]...)
		}
		out = append(out, line)
	}
	return out
}

// homeTitle is what the line of the box says at the start: the project and the
// branch at its start, the model and the effort at its end.
func homeTitle(v View, noColor bool) (title, right []canvas.Cell) {
	look := looks(noColor)
	title = canvas.Cells(oneLine(v.Project), look(canvas.Secondary, 0, false))
	if branch := oneLine(v.Branch); v.Project != "" && branch != "" {
		title = append(title, canvas.Cells("  ·  ", look(canvas.Faint, 0, false))...)
		title = append(title, canvas.Cells(branch, look(canvas.Gold, 0, false))...)
	}
	if _, model := modelName(v); model != "" {
		if effort := oneLine(v.Chat.Effort); effort != "" {
			model += "  " + effort
		}
		right = canvas.Cells(model, look(canvas.Secondary, 0, false))
	}
	return title, right
}

// homeKeys are the keys under the box at the start.
func homeKeys(v View) string {
	switch {
	case v.Recents.Marked > 0:
		return v.Words.Say("shell.home.keys.marked")
	case unseen(v):
		return v.Words.Say("shell.box.keys_blind")
	case len(v.Images) > 0:
		return imageKeys(v)
	case v.Text != "":
		return v.Words.Say("shell.box.keys")
	}
	keys := v.Words.Say("shell.home.keys.empty")
	if len(v.Recents.List) > 0 {
		keys = v.Words.Say("shell.home.keys.down") + " · " + keys
	}
	return keys
}
