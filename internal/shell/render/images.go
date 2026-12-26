package render

import (
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
	"github.com/mananos/nxy.dev/v2/internal/shell/input"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// The images of a message: in the box, a row for each over the text, and in the
// conversation, under it.

// Sending is a message on its way, given at At.
type Sending struct {
	Text   string // empty if there is none
	Images []chat.Picture
	At     time.Time
}

// imagesApart are the cells between two images of a sent message on a row.
const imagesApart = 5

// mark is a stretch of the clean text of the box that has a style of its own.
type mark struct {
	from, to int
	style    canvas.Style
}

// tagMarks paints the true tags of the images of the box, and nothing that only
// looks like one.
func tagMarks(v View, noColor bool) (out []mark) {
	for _, p := range v.Images {
		out = append(out, mark{len(Clean(v.Text[:p.At])), len(Clean(v.Text[:p.End])), theme(noColor)[mine]})
	}
	return out
}

func size(w *words.Words, width, height int) string {
	return w.Say("shell.image.size", "width", width, "height", height)
}

// boxedImage is the tag and the size of an image of the box.
func boxedImage(v View, p input.Placed) []span {
	return []span{{oneLine(v.Text[p.At:p.End]), mine}, {"  " + size(v.Words, p.Width, p.Height), plain}}
}

// hinted puts after cells the keys for p, the image Ctrl+G opens, as far as they
// fit in width.
func hinted(v View, p input.Placed, cells row, width int, noColor bool) row {
	open := v.Words.Say("shell.image.open")
	said := []string{open}
	if p.End == v.Cursor {
		said = []string{open + " · " + v.Words.Say("shell.image.drop"), open}
	}
	for _, s := range said {
		hint := canvas.Cells("   "+s, theme(noColor)[dim])
		if cells.width()+row(hint).width() <= width {
			return append(cells, hint...)
		}
	}
	return cells
}

// boxImages are the rows over the text of the box, of width cells, where most
// rows are for both: one for each image and one of air, or all in one if they
// leave no room for the text.
func boxImages(v View, width, most int, noColor bool) []row {
	if len(v.Images) == 0 {
		return nil
	}
	if len(v.Images)+2 > most {
		return []row{imagesRow(v, width, noColor)}
	}
	var out []row
	for _, p := range v.Images {
		said := append([]span{{"  ", plain}}, boxedImage(v, p)...)
		if name := oneLine(p.Name); name != "" {
			said = append(said, span{"  " + name, dim})
		}
		if p.WasWidth > 0 {
			was := v.Words.Say("shell.image.was", "width", p.WasWidth, "height", p.WasHeight)
			said = append(said, span{"  " + was, dim})
		}
		cells := row(cellsOf(said, theme(noColor)))
		if p.Opens {
			cells = hinted(v, p, cells, width, noColor)
		}
		out = append(out, canvas.Truncate(cells, width))
	}
	return append(out, row{})
}

// imagesRow are all the images of the box on one row.
func imagesRow(v View, width int, noColor bool) row {
	var said []span
	for i, p := range v.Images {
		lead := "  "
		if i > 0 {
			lead = "   "
		}
		said = append(append(said, span{lead, plain}), boxedImage(v, p)...)
	}
	cells := row(cellsOf(said, theme(noColor)))
	if i := slices.IndexFunc(v.Images, func(p input.Placed) bool { return p.Opens }); i >= 0 {
		cells = hinted(v, v.Images[i], cells, width, noColor)
	}
	return canvas.Truncate(cells, width)
}

// sentImage is what is said of an image of a message, the nth of it.
func sentImage(w *words.Words, n int, p chat.Picture) []span {
	said := []span{{w.Say("shell.box.image", "n", n), mine}, {"  " + size(w, p.Width, p.Height), dim}}
	if name := oneLine(p.Name); name != "" {
		said = append(said, span{"  " + name, dim})
	}
	return said
}

// sentImages are the images of a message of the person, under its text: together
// on the rows they fit in.
func sentImages(w *words.Words, images []chat.Picture) line {
	var all [][]span
	var said strings.Builder
	for i, p := range images {
		all = append(all, sentImage(w, i+1, p))
		for _, s := range all[i] {
			said.WriteString(s.text)
		}
		said.WriteString(" ")
	}
	draw := func(width int, noColor bool) (out []row) {
		styles := theme(noColor)
		bar := row(cellsOf([]span{{"▌  ", mine}}, styles))
		cur := slices.Clip(bar)
		for _, s := range all {
			image := row(cellsOf(s, styles))
			if len(cur) > len(bar) {
				if cur.width()+imagesApart+image.width() > width {
					out = append(out, canvas.Truncate(cur, width))
					cur = slices.Clip(bar)
				} else {
					cur = append(cur, canvas.Cells(strings.Repeat(" ", imagesApart), canvas.Style{})...)
				}
			}
			cur = append(cur, image...)
		}
		return append(out, canvas.Truncate(cur, width))
	}
	return line{card: draw, said: said.String(), lead: 3, stripe: canvas.Me, apart: true}
}

// sentRows are about the rows the images of a sent message take on width cells.
func sentRows(images []chat.Picture, width int) int {
	need := 0
	for _, p := range images {
		need += utf8.RuneCountInString(p.Name) + 24 + imagesApart
	}
	if need <= width {
		return min(len(images), 1)
	}
	return len(images)
}
