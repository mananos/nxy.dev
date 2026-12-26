package render

import (
	"math"
	"slices"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
)

// spot is a cell of the conversation: a column of one of its rows.
type spot struct {
	place
	col int
}

// selection is what goes from where the mouse was pressed to where it is now.
type selection struct {
	from, to spot
	moved    bool
}

// ends are those of the selection, in the order of the conversation.
func (s selection) ends() (first, last spot) {
	first, last = s.from, s.to
	if last.block < first.block || last.block == first.block &&
		(last.row < first.row || last.row == first.row && last.col < first.col) {
		first, last = last, first
	}
	return first, last
}

// pieces are the rows of block b, one for each of block.
func (t *talk) pieces(b, width int) []piece {
	var lines []line
	i := b / 2
	switch {
	case b < 2*t.from:
		lines = []line{t.earlier()}
	case b%2 == 1:
		lines = itemLines(t.scene(), i)
	default:
		for e, end := range t.ends {
			if end.at == i || i == len(t.chat.Items) && end.at > i {
				lines = append(lines, t.endsAt(e)...)
			}
		}
	}
	var out []piece
	for _, l := range margined(lines) {
		out = append(out, pieces(l, width, t.noColor)...)
	}
	return out
}

// marked are the cells of a row of block b that the selection takes: those of its
// text from the first of them to before to.
func marked(p piece, at place, first, last spot) (from, to int) {
	low, high := 0, math.MaxInt
	if at == first.place {
		low = first.col
	}
	if at == last.place {
		high = last.col
	}
	from, to = p.to, p.to
	x := 0
	for i, c := range p.cells[:p.to] {
		if i >= p.from && x+c.Width > low && x <= high {
			from, to = min(from, i), i+1
		}
		x += c.Width
	}
	return from, to
}

func (at place) before(other place) bool {
	return at.block < other.block || at.block == other.block && at.row < other.row
}

// invert shows as marked what is selected of the rows of the last Rows.
func (t *talk) invert(rows [][]canvas.Cell, width int) {
	if t.mark == nil || !t.mark.moved {
		return
	}
	first, last := t.mark.ends()
	for i, at := range t.shown {
		if at.block < 0 || at.before(first.place) || last.place.before(at) {
			continue
		}
		parts := t.pieces(at.block, width)
		if at.row >= len(parts) {
			continue
		}
		from, to := marked(parts[at.row], at, first, last)
		painted := slices.Clone(rows[i])
		for k := from; k < min(to, len(painted)); k++ {
			painted[k].Style.Reverse = true
		}
		rows[i] = painted
	}
}

// selected is the text of the selection, without what goes around it and with
// the rows that were cut put together again.
func (t *talk) selected(width int) string {
	first, last := t.mark.ends()
	var out []string
	var whole strings.Builder // the line being put together
	started := false
	end := func() {
		out = append(out, strings.TrimRight(whole.String(), " "))
		whole.Reset()
	}
	for b := first.block; b <= last.block && b <= t.last(); b++ {
		for k, p := range t.pieces(b, width) {
			at := place{b, k}
			if at.before(first.place) || last.place.before(at) {
				continue
			}
			if p.air {
				continue
			}
			switch {
			case !started:
			case p.joins:
				whole.WriteString(p.gap)
			default:
				end()
			}
			started = true
			from, to := marked(p, at, first, last)
			for _, c := range p.cells[from:to] {
				whole.WriteString(c.Text)
			}
		}
	}
	end()
	return strings.Trim(strings.Join(out, "\n"), "\n")
}

// spot is what is at a cell of the last screen; over or under the rows of the
// conversation, the first or the last of them. It reports false if there is none.
func (p *Painter) spot(col, row int) (spot, bool) {
	shown := p.talk.shown
	y := row - p.top
	col = max(col-p.left, 0)
	switch {
	case y < 0:
		y, col = 0, 0
	case y >= len(shown):
		y, col = len(shown)-1, math.MaxInt
	}
	for ; y >= 0 && y < len(shown); y++ {
		if shown[y].block >= 0 {
			return spot{shown[y], col}, true
		}
		col = 0
	}
	return spot{}, false
}

// Press starts marking at a cell of the screen, if it is of the conversation.
func (p *Painter) Press(col, row int) {
	p.talk.mark = nil
	// behind a window nothing is marked
	if p.windowed || col-p.left >= p.width || row < p.top || row >= p.top+p.room {
		return
	}
	if at, ok := p.spot(col, row); ok {
		p.talk.mark = &selection{from: at, to: at}
	}
}

// Drag marks up to a cell of the screen. Over or under the conversation, it moves
// it a row.
func (p *Painter) Drag(col, row int) {
	m := p.talk.mark
	if m == nil {
		return
	}
	switch {
	case row < p.top:
		p.Scroll(-1)
		p.talk.Rows(p.width, p.room)
	case row >= p.top+p.room:
		p.Scroll(1)
		p.talk.Rows(p.width, p.room)
	}
	if at, ok := p.spot(col, row); ok {
		m.to, m.moved = at, m.moved || at != m.from
	}
}

// Release ends the marking at a cell of the screen and returns the text marked,
// "" if nothing was.
func (p *Painter) Release(col, row int) string {
	m := p.talk.mark
	if m == nil {
		return ""
	}
	defer func() { p.talk.mark = nil }()
	if at, ok := p.spot(col, row); ok {
		m.to, m.moved = at, m.moved || at != m.from
	}
	if !m.moved {
		return ""
	}
	return p.talk.selected(p.width)
}
