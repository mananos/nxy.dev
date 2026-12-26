// Package brand is the dog of the brand as it is drawn on a terminal. The
// drawings are not under Apache-2.0: see LICENSE.md.
package brand

import (
	_ "embed"
	"encoding/json"
	"strconv"
	"sync"
)

//go:embed panel.json
var panel []byte

//go:embed home.json
var home []byte

//go:embed small.json
var small []byte

// Cell is a cell of a drawing: a space or a half block with its two colors, as
// 0xRRGGBB. A space shows only Bg.
type Cell struct {
	Glyph  string
	Fg, Bg uint32
}

// Panel is the dog of the panel, Home the big one and Small the one beside the
// name. They are read only when first drawn, so that they weigh nothing on what
// does not draw them. None is to be written on.
var (
	Panel = sync.OnceValue(func() [][]Cell { return read(panel) })
	Home  = sync.OnceValue(func() [][]Cell { return read(home) })
	Small = sync.OnceValue(func() [][]Cell { return read(small) })
)

func read(file []byte) [][]Cell {
	var rows [][][3]string // glyph, color of the text, color behind it
	if err := json.Unmarshal(file, &rows); err != nil {
		panic(err)
	}
	color := func(s string) uint32 {
		v, err := strconv.ParseUint(s[1:], 16, 32)
		if err != nil {
			panic(err)
		}
		return uint32(v)
	}
	out := make([][]Cell, len(rows))
	for y, r := range rows {
		out[y] = make([]Cell, len(r))
		for x, c := range r {
			out[y][x] = Cell{c[0], color(c[1]), color(c[2])}
		}
	}
	return out
}

// Off is art turned off over ground: greyer, and halfway to it.
func Off(art [][]Cell, ground uint32) [][]Cell {
	// part of the way from a to z, in hundredths
	part := func(a, z, k uint32) uint32 { return (a*(100-k) + z*k + 50) / 100 }
	off := func(c uint32) uint32 {
		r, g, b := c>>16, c>>8&0xff, c&0xff
		grey := (r*3 + g*6 + b + 5) / 10
		to := func(v, under uint32) uint32 { return part(part(v, grey, 35), under, 50) }
		return to(r, ground>>16)<<16 | to(g, ground>>8&0xff)<<8 | to(b, ground&0xff)
	}
	out := make([][]Cell, len(art))
	for y, r := range art {
		out[y] = make([]Cell, len(r))
		for x, c := range r {
			out[y][x] = Cell{c.Glyph, off(c.Fg), off(c.Bg)}
		}
	}
	return out
}
