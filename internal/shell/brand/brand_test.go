package brand_test

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/shell/brand"
)

func TestBrand(t *testing.T) {
	// off: greyer and darker, halfway to the ground; the art is not changed
	art := [][][]brand.Dot{{{{Glyph: "⣿", Color: 0xfdbf01}, {Glyph: " "}}}}
	want := [][][]brand.Dot{{{{Glyph: "⣿", Color: 0x7c682b}, {Glyph: " "}}}}
	if got := brand.Off(art, 0x111112); !reflect.DeepEqual(got, want) {
		t.Errorf("off: %#v, want %#v", got, want)
	}
	if art[0][0][0].Color != 0xfdbf01 {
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

// TestDog: the dog is the three drawings in braille as they were approved, from
// the biggest to the smallest.
func TestDog(t *testing.T) {
	raw, err := os.ReadFile("dog.json")
	if err != nil {
		t.Fatal(err)
	}
	const want = "bea217eb81c89c17c1002604d043b53b879e2c9a0b84d46abf8afbffbb982e3e"
	if sum := sha256.Sum256(raw); hex.EncodeToString(sum[:]) != want {
		t.Errorf("dog.json is not the approved drawing: %x", sum)
	}
	dogs := brand.Dogs()
	sizes := [][2]int{{41, 23}, {31, 17}, {20, 11}}
	if len(dogs) != len(sizes) {
		t.Fatalf("%d dogs, want %d", len(dogs), len(sizes))
	}
	for i, dog := range dogs {
		if len(dog) != sizes[i][1] {
			t.Fatalf("dog %d: %d rows, want %d", i, len(dog), sizes[i][1])
		}
		colored := false
		for y, row := range dog {
			if len(row) != sizes[i][0] {
				t.Fatalf("dog %d: row %d has %d cells, want %d", i, y, len(row), sizes[i][0])
			}
			for x, cell := range row {
				r := []rune(cell.Glyph)
				if len(r) != 1 || r[0] != ' ' && (r[0] < 0x2800 || r[0] > 0x28ff) {
					t.Errorf("dog %d at %d,%d: glyph %q", i, x, y, cell.Glyph)
				}
				colored = colored || cell.Color != 0
			}
		}
		if !colored {
			t.Errorf("dog %d has no color", i)
		}
	}
}
