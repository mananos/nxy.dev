// Package brand is the dog of the brand as it is drawn on a terminal. The
// drawings are not under Apache-2.0: see LICENSE.md.
package brand

import (
	_ "embed"
	"encoding/json"
	"slices"
	"strconv"
	"sync"
)

//go:embed dog.json
var dog []byte

// Dot is a cell of the dog: a space or a braille pattern, with its color as
// 0xRRGGBB, 0 on a space. It has no color behind it.
type Dot struct {
	Glyph string
	Color uint32
}

// Dogs are the three drawings of the dog, from the biggest to the smallest,
// read only once. They are not to be written on.
var Dogs = sync.OnceValue(func() [][][]Dot {
	// by size, and each cell its glyph and, unless a space, its color
	var file struct{ G, M, C [][][]string }
	if err := json.Unmarshal(dog, &file); err != nil {
		panic(err)
	}
	var out [][][]Dot
	for _, art := range [][][][]string{file.G, file.M, file.C} {
		rows := make([][]Dot, len(art))
		for y, r := range art {
			for _, c := range r {
				d := Dot{Glyph: c[0]}
				if len(c) > 1 {
					d.Color = rgb(c[1])
				}
				rows[y] = append(rows[y], d)
			}
		}
		out = append(out, rows)
	}
	return out
})

// rgb is a color written as "#rrggbb".
func rgb(s string) uint32 {
	v, err := strconv.ParseUint(s[1:], 16, 32)
	if err != nil {
		panic(err)
	}
	return uint32(v)
}

// Off is dogs turned off over ground: the color of each dot greyer, and halfway
// to it.
func Off(dogs [][][]Dot, ground uint32) [][][]Dot {
	// part of the way from a to z, in hundredths
	part := func(a, z, k uint32) uint32 { return (a*(100-k) + z*k + 50) / 100 }
	off := func(c uint32) uint32 {
		r, g, b := c>>16, c>>8&0xff, c&0xff
		grey := (r*3 + g*6 + b + 5) / 10
		to := func(v, under uint32) uint32 { return part(part(v, grey, 35), under, 50) }
		return to(r, ground>>16)<<16 | to(g, ground>>8&0xff)<<8 | to(b, ground&0xff)
	}
	out := make([][][]Dot, len(dogs))
	for i, art := range dogs {
		out[i] = make([][]Dot, len(art))
		for y, r := range art {
			out[i][y] = slices.Clone(r)
			for x, d := range r {
				if d.Glyph != " " {
					out[i][y][x].Color = off(d.Color)
				}
			}
		}
	}
	return out
}
