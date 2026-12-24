package render

import (
	"slices"
	"strings"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/brand"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
)

// The start of a conversation is what is in the main place until its first
// message: the dog and the name. The notices stay in sight under them.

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

// logo is the name in blocks, and under its end the cursor of the brand.
var logo = []string{"█▄  █ ▀▄ ▄▀ █   █", "█ ▀▄█   █    ▀█▀ ", "▀   ▀ ▀▀ ▀▀   ▀  "}

const logoCursor = "  ▀▀▀▀"

const (
	homeMargin = 2 // cells before what is at the start
	homeGap    = 3 // cells between the dog and the name
)

// home is the start as a Pane: said are the rows of the conversation so far.
type home struct {
	view    View
	said    Pane
	noColor bool
}

// Rows are the notices of the conversation, the dog and the name, and the saved
// conversations if there is no panel to list them. What does not fit gives way:
// first the dog gets small, then it goes.
func (h home) Rows(width, height int) [][]canvas.Cell {
	if height <= 0 {
		return nil
	}
	said := h.said.Rows(width, height)
	free := height - len(said)
	if len(said) > 0 {
		free-- // a row apart
	}
	var list []row
	if !h.view.paneled {
		list = recentSection(h.view, max(min(width-2*homeMargin, mostPanel), 0), h.noColor)
		if len(list) > free {
			list = list[:max(free, 0)]
		}
		for i, r := range list {
			list[i] = indent(r)
		}
	}
	room := free - len(list)
	if len(list) > 0 {
		room-- // a row apart
	}
	art := h.art(width, room)
	if len(art) > 0 && len(list) > 0 {
		art = append(art, row{})
	}
	// the notices stay where the conversation has them, at the top
	out := slices.Clip(said)
	if len(out) > 0 && len(art)+len(list) > 0 {
		out = append(out, nil)
	}
	for _, r := range append(art, list...) {
		out = append(out, r)
	}
	return out
}

func indent(r row) row {
	return append(row(canvas.Cells(strings.Repeat(" ", homeMargin), canvas.Style{})), r...)
}

// art is the big dog with the name, or the small one, or only the name, in at
// most width by height cells. There is no dog without colors.
func (h home) art(width, height int) []row {
	look := looks(h.noColor)
	var name []row
	for i, l := range logo {
		r := row(canvas.Cells(l, look(canvas.Text, 0, true)))
		if i == len(logo)-1 {
			r = append(r, canvas.Cells(logoCursor, look(canvas.Yellow, 0, true))...)
		}
		name = append(name, r)
	}
	nameWidth := name[len(name)-1].width()
	if !h.noColor {
		for _, drawing := range []func() [][]brand.Cell{brand.Home, brand.Panel} {
			art := drawing()
			dog := len(art[0])
			if len(art) > height || homeMargin+dog+homeGap+nameWidth > width {
				continue
			}
			out := make([]row, len(art))
			for y, cells := range art {
				out[y] = indent(brandRow(cells, 0, len(cells)))
				if i := y - (len(art)-len(name))/2; i >= 0 && i < len(name) {
					out[y] = append(out[y], canvas.Cells(strings.Repeat(" ", homeGap), canvas.Style{})...)
					out[y] = append(out[y], name[i]...)
				}
			}
			return out
		}
	}
	switch {
	case height >= len(name) && homeMargin+nameWidth <= width:
		for i := range name {
			name[i] = indent(name[i])
		}
		return name
	case height > 0:
		short := canvas.Cells(h.view.Words.Say("shell.box.nxy"), look(canvas.Yellow, 0, true))
		return []row{canvas.Truncate(indent(short), width)}
	}
	return nil
}
