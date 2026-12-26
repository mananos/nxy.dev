package render

import (
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/brand"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
)

// panelDog is which of the dogs is to be on top of the panel of v, with the box
// on row plate of what is inside the margin, or -1 if none fits whole: the
// biggest one that leaves the sections their rows, and never the big one.
func panelDog(v View, plate int) int {
	cols := columns(v.Width, v.Height)
	held := 1 // the row of air over the sections
	for _, s := range panelSections(v, cols.panel-panelAround, false) {
		held += len(s) + 1
	}
	for i, dog := range Dogs(false) {
		if i > 0 && len(dog) <= plate+1-held && row(dog[0]).width() <= cols.panel-2 {
			return i
		}
	}
	return -1
}

// plateRow is the row where the leash of the screen turns into the box.
func plateRow(t *testing.T, s *screen, v View) int {
	t.Helper()
	col := columns(v.Width, v.Height).left + columns(v.Width, v.Height).main + panelGap
	for y := range v.Height {
		if cell(s.Row(y), col) == "╯" {
			return y
		}
	}
	t.Fatalf("%dx%d: the leash does not turn into the box:\n%s", v.Width, v.Height, s.text())
	return 0
}

// TestBrandInPanel: the biggest dog that fits whole, up to the medium one, is
// on top of the panel, centered, lit while there is work and off at rest.
func TestBrandInPanel(t *testing.T) {
	const ground = 0x111112
	lit := brand.Dogs()
	off := brand.Off(lit, ground)
	working := talked(36000)
	apply(&working, chat.Event{Type: chat.TurnStarted})

	seen := map[int]bool{}
	check := func(v View, noColor bool) {
		t.Helper()
		v.Words, v.Title = es, "Total del carrito"
		s := newScreen(t, v.Width, v.Height)
		s.write((&Painter{Words: es, NoColor: noColor}).Paint(v))
		_, edge := margins(v.Width, v.Height)
		cols := columns(v.Width, v.Height)
		main := cols.left + cols.main
		which := panelDog(v, plateRow(t, s, v)-edge)
		seen[which] = true
		var dog [][]canvas.Cell
		from := 0
		if which >= 0 {
			dog = Dogs(false)[which]
			from = main + 2 + (cols.panel-2-row(dog[0]).width())/2
		}
		art := off
		if v.Chat.Turn.Running {
			art = lit
		}
		// the conversation has no braille: all of it on the screen is the dog
		for y := range v.Height {
			for x := range v.Width {
				got := cell(s.Row(y), x)
				dy, dx := y-edge, x-from
				inside := which >= 0 && dy >= 0 && dy < len(dog) && dx >= 0 && dx < len(dog[0])
				if !inside {
					if braille(got) || which >= 0 && dy >= 0 && dy < len(dog) && x >= main+2 && got != " " {
						t.Fatalf("%dx%d, dog %d: %q at %d,%d:\n%s", v.Width, v.Height, which, got, x, y, s.text())
					}
					continue
				}
				if want := dog[dy][dx].Text; got != want {
					t.Fatalf("%dx%d, dog %d: %q at %d,%d, want %q:\n%s", v.Width, v.Height, which, got, x, y, want, s.text())
				}
				if got == " " {
					continue
				}
				var want canvas.Color
				if !noColor {
					want = canvas.RGB(art[which][dy][dx].Color)
				}
				if fg := s.Cell(y, x).Style.Fg; fg != want {
					t.Fatalf("%dx%d working %v: color %v at %d,%d, want %v", v.Width, v.Height, v.Chat.Turn.Running, fg, x, y, want)
				}
			}
		}
	}

	for _, width := range []int{150, 130, 120} {
		for height := compactBelow; height <= 50; height++ {
			check(View{Chat: talked(36000), Width: width, Height: height}, false)
			check(View{Chat: working, Width: width, Height: height}, false)
		}
	}
	for _, which := range []int{1, 2, -1} {
		if !seen[which] {
			t.Errorf("dog %d was never to be seen: %v", which, seen)
		}
	}
	// a window where the big one would fit has the medium one
	for _, chat := range []chat.Chat{talked(36000), working} {
		clear(seen)
		check(View{Chat: chat, Width: 160, Height: 60}, false)
		if !seen[1] {
			t.Errorf("in a big window: %v", seen)
		}
	}
	check(View{Chat: talked(36000), Width: 150, Height: 44}, true)
}
