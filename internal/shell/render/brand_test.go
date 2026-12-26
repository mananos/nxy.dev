package render

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/brand"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
)

// brightest is the order to the terminal of the lightest color of the dog.
func brightest(art [][]brand.Cell) string {
	var best, most uint32
	for _, r := range art {
		for _, c := range r {
			if c.Glyph == " " {
				continue
			}
			if l := (c.Fg>>16)*3 + (c.Fg>>8&0xff)*6 + c.Fg&0xff; l > most {
				best, most = c.Fg, l
			}
		}
	}
	return fmt.Sprintf("38;2;%d;%d;%d", best>>16, best>>8&0xff, best&0xff)
}

func TestBrandGround(t *testing.T) {
	var none canvas.Color
	for name, c := range map[string]struct {
		art    [][]brand.Cell
		rows   []row
		ground uint32
	}{
		"home":  {brand.Home(), homeDog(), homeGround},
		"panel": {brand.Panel(), smallDog(), panelGround},
		"off":   {brand.Panel(), offDog(), panelGround},
		"small": {brand.Small(), tinyDog(), homeGround},
	} {
		// whether a quarter is painted, outside the drawing none is
		painted := func(x, y int) bool {
			if x < 0 || y < 0 || y >= 2*len(c.rows) || x >= 2*len(c.rows[0]) {
				return false
			}
			cell := c.rows[y/2][x/2]
			inText := map[string]bool{
				"▀": y%2 == 0, "▄": y%2 == 1, "▌": x%2 == 0, "▐": x%2 == 1,
			}[cell.Text]
			if inText {
				return cell.Style.Fg != none
			}
			return cell.Style.Bg != none
		}
		inside := 0
		for y := range 2 * len(c.rows) {
			for x := range 2 * len(c.rows[0]) {
				if !painted(x, y) || !nearGround(quarters(c.art[y/2][x/2])[y%2*2+x%2], c.ground) {
					continue
				}
				inside++
				if !painted(x-1, y) || !painted(x+1, y) || !painted(x, y-1) || !painted(x, y+1) {
					t.Errorf("%s: ground is painted at quarter %d,%d", name, x, y)
				}
			}
		}
		if inside == 0 {
			t.Errorf("%s: what is dark inside the dog has a hole", name)
		}
		if painted(0, 0) || painted(2*len(c.rows[0])-1, 0) {
			t.Errorf("%s: a corner is painted", name)
		}
	}
}

func TestBrandInPanel(t *testing.T) {
	lit, off := brightest(brand.Panel()), brightest(brand.Off(brand.Panel(), 0x111112))
	// the conversation has half blocks of its own: only the panel is looked at
	dog := func(s *screen, width, height int) bool {
		main := columns(width, height).left + columns(width, height).main
		for y := range height {
			if r := []rune(s.Row(y)); len(r) > main && strings.ContainsAny(string(r[main:]), "▀▌") {
				return true
			}
		}
		return false
	}

	// off at rest, on top of the panel and over the sections
	for _, size := range [][2]int{{150, 44}, {130, 36}} {
		s, raw := drawn(t, View{Chat: talked(36000), Title: "Total del carrito", Width: size[0], Height: size[1]})
		if !dog(s, size[0], size[1]) || !strings.Contains(raw, off) || strings.Contains(raw, lit) {
			t.Errorf("%v at rest: not the dog off:\n%s", size, s.text())
		}
		mustContain(t, s.text(), "/model", "Total del carrito", "quedan 164k de contexto")
		main := columns(size[0], size[1]).left + columns(size[0], size[1]).main
		for y := range size[1] {
			r := []rune(s.Row(y))
			if len(r) <= main {
				continue
			}
			beside := string(r[main:])
			if y < 18 && strings.ContainsAny(beside, "│├") {
				t.Errorf("%v: the leash crosses the dog on row %d: %q", size, y, beside)
			}
			if y >= 18 && strings.ContainsAny(beside, "▀▌") {
				t.Errorf("%v: the dog under its rows: %q", size, beside)
			}
		}
		if got := cell(s.Row(18), main+panelGap) + cell(s.Row(19), main+panelGap); got != "│├" { // a row of air
			t.Errorf("%v: the leash does not come out from under the dog: %q", size, got)
		}
	}

	// lit while it works
	working := talked(36000)
	apply(&working, chat.Event{Type: chat.TurnStarted})
	s, raw := drawn(t, View{Chat: working})
	if !dog(s, 150, 44) || !strings.Contains(raw, lit) {
		t.Errorf("working: not the dog lit:\n%s", s.text())
	}

	// no room, no dog; and none without colors
	s, _ = drawn(t, View{Chat: talked(36000), Width: 120, Height: 30})
	if dog(s, 120, 30) {
		t.Errorf("a dog at 120x30:\n%s", s.text())
	}
	many := make([]MenuEntry, 40)
	for i := range many {
		many[i].Text = fmt.Sprint("uno ", i)
	}
	s, _ = drawn(t, View{Chat: talked(36000), Width: 150, Height: 36,
		Menu: &Menu{Kind: MenuModel, Title: "Elegí", Entries: many}})
	if dog(s, 150, 36) {
		t.Errorf("a dog cut by a long list:\n%s", s.text())
	}
	mustContain(t, s.text(), "grande")
	s = newScreen(t, 150, 44)
	s.write((&Painter{Words: es, NoColor: true}).Paint(View{Words: es, Chat: talked(36000), Width: 150, Height: 44}))
	if dog(s, 150, 44) {
		t.Errorf("a dog without colors:\n%s", s.text())
	}
	mustContain(t, s.text(), "grande")
}
