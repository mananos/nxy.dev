package brand_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/shell/brand"
)

func TestBrand(t *testing.T) {
	for name, c := range map[string]struct {
		art           [][]brand.Cell
		width, height int
	}{"panel": {brand.Panel(), 48, 17}, "home": {brand.Home(), 66, 28}, "small": {brand.Small(), 22, 9}} {
		if len(c.art) != c.height {
			t.Fatalf("%s: %d rows, want %d", name, len(c.art), c.height)
		}
		for y, row := range c.art {
			if len(row) != c.width {
				t.Fatalf("%s: row %d has %d cells, want %d", name, y, len(row), c.width)
			}
			for x, cell := range row {
				if cell.Glyph != " " && cell.Glyph != "▀" && cell.Glyph != "▌" {
					t.Errorf("%s %d,%d: glyph %q", name, x, y, cell.Glyph)
				}
			}
		}
	}

	// off: greyer and darker, halfway to the ground; the art is not changed
	art := [][]brand.Cell{{{Glyph: "▀", Fg: 0xfdbf01, Bg: 0x111112}}}
	want := [][]brand.Cell{{{Glyph: "▀", Fg: 0x7c682b, Bg: 0x111112}}}
	if got := brand.Off(art, 0x111112); !reflect.DeepEqual(got, want) {
		t.Errorf("off: %#v, want %#v", got, want)
	}
	if art[0][0].Fg != 0xfdbf01 {
		t.Error("off changed the art")
	}

	// whose the dog is, said wherever it is kept
	for file, says := range map[string]string{
		"../../../NOTICE":        "All rights reserved",
		"../../../TRADEMARKS.md": "Todos los derechos reservados",
		"LICENSE.md":             "Todos los derechos reservados",
	} {
		raw, err := os.ReadFile(filepath.FromSlash(file))
		if err != nil {
			t.Error(err)
			continue
		}
		for _, w := range []string{"internal/shell/brand", says} {
			if !strings.Contains(string(raw), w) {
				t.Errorf("%s does not say %q", file, w)
			}
		}
	}
	raw, err := os.ReadFile(filepath.FromSlash("../../../TRADEMARKS.md"))
	if err != nil {
		t.Fatal(err)
	}
	if _, forks, _ := strings.Cut(string(raw), "## Si hacés un fork"); !strings.Contains(forks, "internal/shell/brand") {
		t.Error("TRADEMARKS.md does not say what a fork changes in internal/shell/brand")
	}
}
