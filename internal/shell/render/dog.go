package render

import (
	"sync"

	"github.com/mananos/nxy.dev/v2/internal/shell/brand"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
)

// panelGround is the color the dog of the panel is turned off over.
const panelGround = 0x111112

// The dog in braille as it is shown, with its colors and in that of the
// terminal, each made only once.
var (
	colorDogs = sync.OnceValue(func() [][][]canvas.Cell { return dotted(brand.Dogs(), false) })
	plainDogs = sync.OnceValue(func() [][][]canvas.Cell { return dotted(brand.Dogs(), true) })
	offDogs   = sync.OnceValue(func() [][][]canvas.Cell { return dotted(brand.Off(brand.Dogs(), panelGround), false) })
)

// Dogs are the rows of the drawings of the dog, from the biggest to the
// smallest, each of them as wide as its first row. They are not to be written
// on.
func Dogs(noColor bool) [][][]canvas.Cell {
	if noColor {
		return plainDogs()
	}
	return colorDogs()
}

func dotted(dogs [][][]brand.Dot, noColor bool) [][][]canvas.Cell {
	var out [][][]canvas.Cell
	for _, art := range dogs {
		rows := make([][]canvas.Cell, len(art))
		for y, dots := range art {
			for _, d := range dots {
				c := canvas.Cell{Text: d.Glyph, Width: 1}
				if !noColor && d.Glyph != " " {
					c.Style.Fg = canvas.RGB(d.Color)
				}
				rows[y] = append(rows[y], c)
			}
		}
		out = append(out, rows)
	}
	return out
}
