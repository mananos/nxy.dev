package render

import "github.com/mananos/nxy.dev/v2/internal/shell/canvas"

// The position bar is a thin line at the right of the conversation, or of a
// frame, that tells which part of what is gone through is seen.

// scrolled is what is not seen of a view that is gone through: those seen are
// rows rows from row at of its body.
type scrolled struct{ at, rows, above, below int }

// positioned puts the bar on column x of rows, those of the conversation, of
// which above rows are over them and below under them. With all of it in view
// there is none.
func positioned(rows []row, x, above, below int, noColor bool) {
	track, thumb := canvas.Style{Fg: canvas.Border}, canvas.Style{Fg: canvas.Secondary}
	if noColor {
		track, thumb = canvas.Style{Dim: true}, canvas.Style{}
	}
	drawBar(rows, x, above, below, track, thumb)
}

// sidebar puts the bar of s on the right side of out, a frame of width cells and
// style st, whose body starts at row 1.
func sidebar(out []row, s scrolled, width int, st canvas.Style) {
	from := 1 + s.at
	if to := min(from+s.rows, len(out)-1); from < to {
		drawBar(out[from:to], width-1, s.above, s.below, st, st)
	}
}

func drawBar(rows []row, x, above, below int, track, thumb canvas.Style) {
	room, hidden := len(rows), above+below
	if room == 0 || hidden == 0 {
		return
	}
	size := max(room*room/(room+hidden), 1)
	top := (above*(room-size) + hidden/2) / hidden
	// an end is touched only when nothing is left past it
	if above > 0 {
		top = max(top, min(1, room-size))
	}
	if below > 0 {
		top = max(min(top, room-size-1), 0)
	}
	for y, r := range rows {
		mark := canvas.Cell{Text: "│", Width: 1, Style: track}
		if y >= top && y < top+size {
			mark = canvas.Cell{Text: "┃", Width: 1, Style: thumb}
		}
		rows[y] = barred(r, x, mark)
	}
}

// barred is a copy of r with mark on column x, which is of the margin.
func barred(r row, x int, mark canvas.Cell) row {
	out := append(row(nil), r...)
	at := 0
	for i := range out {
		if at == x && out[i].Width == 1 {
			out[i] = mark
			return out
		}
		at += out[i].Width
	}
	for ; at < x; at++ {
		out = append(out, canvas.Cell{Text: " ", Width: 1})
	}
	return append(out, mark)
}
