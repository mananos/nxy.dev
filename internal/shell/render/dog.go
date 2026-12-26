package render

import (
	"sync"

	"github.com/mananos/nxy.dev/v2/internal/shell/brand"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
)

// The color each drawing of the brand is made on.
const (
	panelGround = 0x111112
	homeGround  = 0x0a0a0b
)

// groundNear is how far from the color of its ground, in each channel, a color
// of a drawing may be and still be its ground.
const groundNear = 12

// The drawings of the brand as they are shown, each made only once. None is to
// be written on.
var (
	homeDog  = sync.OnceValue(func() []row { return shown(brand.Home(), brand.Home(), homeGround) })
	tinyDog  = sync.OnceValue(func() []row { return shown(brand.Small(), brand.Small(), homeGround) })
	smallDog = sync.OnceValue(func() []row { return shown(brand.Panel(), brand.Panel(), panelGround) })
	offDog   = sync.OnceValue(func() []row { return shown(brand.Off(brand.Panel(), panelGround), brand.Panel(), panelGround) })
)

// SmallDog are the rows of the small drawing of the brand, as the panel shows
// it, for what is written outside the shell. They are not to be written on.
func SmallDog() [][]canvas.Cell {
	art := smallDog()
	out := make([][]canvas.Cell, len(art))
	for i, r := range art {
		out[i] = r
	}
	return out
}

// quarters are the colors of the four quarters of a cell of a drawing, two by
// row: a half block has one color in two of them and another in the rest.
func quarters(c brand.Cell) [4]uint32 {
	switch c.Glyph {
	case "▀":
		return [4]uint32{c.Fg, c.Fg, c.Bg, c.Bg}
	case "▌":
		return [4]uint32{c.Fg, c.Bg, c.Fg, c.Bg}
	}
	return [4]uint32{c.Bg, c.Bg, c.Bg, c.Bg}
}

// nearGround reports whether a color is next to that of a ground.
func nearGround(c, ground uint32) bool {
	near := func(shift int) bool {
		d := int(c>>shift&0xff) - int(ground>>shift&0xff)
		return d >= -groundNear && d <= groundNear
	}
	return near(16) && near(8) && near(0)
}

// grounded are the quarters of a drawing that are its ground, two by row and by
// column of each cell: those reached from its border through colors next to that
// of the ground. What is dark inside the dog is not reached.
func grounded(art [][]brand.Cell, ground uint32) [][]bool {
	high, wide := 2*len(art), 2*len(art[0])
	out := make([][]bool, high)
	for y := range out {
		out[y] = make([]bool, wide)
	}
	var next [][2]int
	reach := func(x, y int) {
		if x < 0 || y < 0 || x >= wide || y >= high || out[y][x] ||
			!nearGround(quarters(art[y/2][x/2])[y%2*2+x%2], ground) {
			return
		}
		out[y][x] = true
		next = append(next, [2]int{x, y})
	}
	for x := range wide {
		reach(x, 0)
		reach(x, high-1)
	}
	for y := range high {
		reach(0, y)
		reach(wide-1, y)
	}
	for len(next) > 0 {
		x, y := next[len(next)-1][0], next[len(next)-1][1]
		next = next[:len(next)-1]
		reach(x-1, y)
		reach(x+1, y)
		reach(x, y-1)
		reach(x, y+1)
	}
	return out
}

// shown are the rows of a drawing in the colors of art, leaving as that of the
// terminal what is ground in the colors it was made with. A half block with one
// half of ground paints only the other, as text.
func shown(art, made [][]brand.Cell, ground uint32) []row {
	is := grounded(made, ground)
	out := make([]row, len(art))
	for y, cells := range art {
		for x, a := range cells {
			c := canvas.Cell{Text: a.Glyph, Width: 1}
			// the half of the text, and the one behind it
			first := is[2*y][2*x]
			second := is[2*y+1][2*x+1]
			fg, bg := canvas.RGB(a.Fg), canvas.RGB(a.Bg)
			switch {
			case a.Glyph == " ":
				if !second {
					c.Style.Bg = bg
				}
			case first && second:
				c.Text = " "
			case first: // only the half behind, as text
				c.Text, c.Style.Fg = otherHalf[a.Glyph], bg
			case second:
				c.Style.Fg = fg
			default:
				c.Style.Fg, c.Style.Bg = fg, bg
			}
			out[y] = append(out[y], c)
		}
	}
	return out
}

// otherHalf is the block of the other half of a cell.
var otherHalf = map[string]string{"▀": "▄", "▌": "▐"}
