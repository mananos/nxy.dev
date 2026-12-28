package render

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
)

// underway are the items of a conversation that is past its start.
var underway = []chat.Item{{Kind: chat.KindText, Text: "hola"}}

// columnOf is the column text starts at on row y, -1 if it is not there.
func columnOf(s *screen, y int, text string) int {
	before, _, found := strings.Cut(s.Row(y), text)
	if !found {
		return -1
	}
	return Width(before)
}

// rowWith is the first row that has text, -1 if none has.
func rowWith(s *screen, height int, text string) int {
	for y := range height {
		if strings.Contains(s.Row(y), text) {
			return y
		}
	}
	return -1
}

func TestLogo(t *testing.T) {
	s := painted(t, View{Width: 150, Height: 44})
	name := rowWith(s, 44, "█▄  █")
	for i, l := range []string{"▀▄   █▄  █ ▀▄ ▄▀ █   █", " ▄▀  █ ▀▄█  ▄▀▄   ▀█▀", "▀    ▀   ▀ ▀   ▀   ▀   ▀▀"} {
		if got := columnOf(s, name+i, l); got != 62 {
			t.Errorf("row %d of the logo at column %d:\n%s", i, got, s.text())
		}
	}

	// the mark before the name and the one after it are yellow
	logo := Logo(false)
	if len(logo) != 3 || row(logo[2]).width() != 25 {
		t.Fatalf("the logo is not of 25 cells by 3")
	}
	for y, r := range logo {
		for x, c := range r {
			mark := x < 5 || x >= 22
			if c.Text != " " && (c.Style.Fg == canvas.Yellow) != mark {
				t.Errorf("color of %q at %d,%d", c.Text, x, y)
			}
		}
	}

	// in one row
	one := markRow(es, false)
	var said strings.Builder
	for _, c := range one {
		said.WriteString(c.Text)
		if gold := c.Text == ">" || c.Text == "_"; c.Text != " " && (c.Style.Fg == canvas.Gold) != gold {
			t.Errorf("color of %q in one row", c.Text)
		}
	}
	if said.String() != "> NXY_" {
		t.Errorf("in one row: %q", said.String())
	}
}

func TestHomeShape(t *testing.T) {
	now := time.Date(2026, 5, 4, 12, 0, 0, 0, time.UTC)
	view := func() View {
		return View{Project: "tienda", Branch: "fix/envio", Now: now,
			Chat: chat.Chat{Model: "casa/grande", Effort: "medium"},
			Recents: Recents{List: []Recent{{"Total del carrito", now}, {"Login con Google", now.Add(-24 * time.Hour)},
				{"Subir a Go 1.27", now.Add(-time.Hour)}}},
			Width: 150, Height: 44}
	}

	s := painted(t, view())
	all := s.text()
	mustContain(t, all, "Seguir una charla", "Total del carrito", "recién", "↓ seguir una charla", "Ctrl+C salir")
	if strings.Contains(all, "├─") || strings.Contains(all, "1  Total") || strings.Contains(all, "›") {
		t.Errorf("a panel, numbers or a mark:\n%s", all)
	}
	// the project, the branch, the model and the effort are on the line of the box
	top := rowWith(s, 44, "╭")
	if got := s.Row(top); columnOf(s, top, "╭") != 38 || columnOf(s, top, "╮") != 111 ||
		!strings.Contains(got, "tienda  ·  fix/envio") || !strings.Contains(got, "grande  medium") {
		t.Errorf("line of the box: %q\n%s", got, all)
	}
	if n := strings.Count(all, "tienda"); n != 1 || strings.Count(all, "grande") != 1 {
		t.Errorf("said more than once:\n%s", all)
	}
	if row, col := s.Cursor(); row != top+1 || col != 41 {
		t.Errorf("cursor at %d,%d", row, col)
	}
	// the dog, the logo and the recent ones, one under the other
	logo, title := rowWith(s, 44, "█▄  █"), rowWith(s, 44, "Seguir una charla")
	if title != logo+4 || columnOf(s, title, "Seguir") != 40 || top != title+5 {
		t.Errorf("logo on %d, title on %d, box on %d:\n%s", logo, title, top, all)
	}
	if which, beside := dogAt(t, s, 44); which != "big" || beside {
		t.Errorf("not the big dog on top: %s:\n%s", which, all)
	}

	v := view()
	v.Recents.Marked = 2
	s = painted(t, v)
	mustContain(t, s.text(), "› Login con Google", "Enter seguir la charla")

	// what warns is still said, once
	v = view()
	v.Mode, v.Trial = chat.ModeYolo, "3.1.0-beta.1"
	got := painted(t, v).text()
	for _, said := range []string{"modo Yolo", "3.1.0-beta.1"} {
		if strings.Count(got, said) != 1 {
			t.Errorf("%q:\n%s", said, got)
		}
	}

	// in a low window the one marked is still seen
	v = view()
	v.Height, v.Recents.Marked = 10, 3
	mustContain(t, painted(t, v).text(), "› Subir a Go 1.27")
}

// TestTrialAligned: at the start, the line of the version of trial begins where
// the frame of the box does, also with a list open.
func TestTrialAligned(t *testing.T) {
	const trial = "3.1.0-beta.1"
	menu := &Menu{Kind: MenuModel, Title: "¿Con cuál seguimos?", Entries: []MenuEntry{{Text: "modelo"}}}
	list := &List{Title: "Comandos", Entries: []ListEntry{{Name: "model", About: "el modelo"}}, Total: 9}
	indent := func(line string) int { return Width(line) - Width(strings.TrimLeft(line, " ")) }
	for _, width := range []int{80, 120, 160} {
		for name, open := range map[string]func(*View){
			"no list":            func(*View) {},
			"a list":             func(v *View) { v.List = list },
			"a menu":             func(v *View) { v.Menu = menu },
			"both warnings":      func(v *View) { v.Mode = chat.ModeYolo },
			"a menu, both warns": func(v *View) { v.Menu, v.Mode = menu, chat.ModeYolo },
		} {
			v := homeView(width, 34)
			v.Trial = trial
			open(&v)
			s := painted(t, v)
			top, said := rowWith(s, 34, "╭"), rowWith(s, 34, trial)
			if v.Mode == chat.ModeYolo {
				said = rowWith(s, 34, "modo Yolo")
			}
			if top < 0 || said < 0 || indent(s.Row(said)) != indent(s.Row(top)) {
				t.Errorf("%d columns, %s:\n%s", width, name, s.text())
			}
		}
	}
}

// logoRows is how many of the rows of the logo are seen.
func logoRows(s *screen) (n int) {
	for _, l := range []string{"█▄  █ ▀▄ ▄▀ █   █", "█ ▀▄█  ▄▀▄", "▀   ▀ ▀   ▀   ▀"} {
		if strings.Contains(s.text(), l) {
			n++
		}
	}
	return n
}

func homeView(width, height int) View {
	now := time.Date(2026, 5, 4, 12, 0, 0, 0, time.UTC)
	return View{Project: "tienda", Branch: "fix/envio", Now: now,
		Chat:    chat.Chat{Model: "casa/grande", Effort: "medium"},
		Recents: Recents{List: []Recent{{"Total del carrito", now}, {"Login con Google", now}, {"Subir a Go", now}}},
		Width:   width, Height: height}
}

func textOf(cells []canvas.Cell) string {
	var out strings.Builder
	for _, c := range cells {
		out.WriteString(c.Text)
	}
	return out.String()
}

func braille(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return r >= 0x2800 && r <= 0x28ff })
}

// dogAt says which dog is whole on screen, "big", "medium", "small" or "none",
// and whether it is beside the name. It fails on a part of one.
func dogAt(t *testing.T, s *screen, height int) (which string, beside bool) {
	t.Helper()
	var on []string
	for y := range height {
		if braille(s.Row(y)) {
			on = append(on, s.Row(y))
		}
	}
	if len(on) == 0 {
		return "none", false
	}
	for i, dog := range Dogs(false) {
		var rows []string
		for _, r := range dog {
			if said := strings.TrimSpace(textOf(r)); braille(said) {
				rows = append(rows, said)
			}
		}
		if len(rows) != len(on) {
			continue
		}
		whole := true
		for j := range rows {
			whole = whole && strings.Contains(on[j], rows[j])
		}
		if whole {
			name := rowWith(s, height, "█▄  █")
			return []string{"big", "medium", "small"}[i], name >= 0 && braille(s.Row(name))
		}
	}
	t.Errorf("part of a dog:\n%s", s.text())
	return "part", false
}

// wideFor is the width of the screen with a column of main cells.
func wideFor(main, height int) int {
	width := main
	for alone(width, height, 0).main < main {
		width++
	}
	return width
}

func TestHomeDog(t *testing.T) {
	view := func(width, height int, recent bool) View {
		v := homeView(width, height)
		if !recent {
			v.Recents.List = nil
		}
		return v
	}
	// taller and taller: the name, the small one beside it, and one on top
	for _, recent := range []bool{false, true} {
		var seen []string
		air := map[string][]int{} // rows from the top of a dog on top to the name
		for height := compactBelow; height <= 60; height++ {
			s := painted(t, view(150, height, recent))
			which, beside := dogAt(t, s, height)
			if which != "none" && beside != (which == "small") {
				t.Errorf("%d rows: %s, beside %v:\n%s", height, which, beside, s.text())
			}
			if which == "big" || which == "medium" {
				for y := range height {
					if braille(s.Row(y)) {
						air[which] = append(air[which], rowWith(s, height, "█▄  █")-y)
						break
					}
				}
			}
			if logoRows(s) != 3 {
				which = "no logo"
			}
			if len(seen) == 0 || seen[len(seen)-1] != which {
				seen = append(seen, which)
			}
		}
		// in a very low window the recent ones leave no room for the logo
		if got := strings.TrimPrefix(strings.Join(seen, " "), "no logo "); got != "none small medium big" {
			t.Errorf("recent %v: from low to tall: %s", recent, got)
		}
		// the row of air gives way before the dog gets smaller
		for which, rows := range air {
			if len(rows) < 2 || rows[1] != rows[0]+1 || rows[len(rows)-1] != rows[1] {
				t.Errorf("recent %v: %s: rows down to the name: %v", recent, which, rows)
			}
		}
	}

	// beside: the name is centered in its rows, and all of it in the column
	s := painted(t, view(150, 19, false))
	if which, beside := dogAt(t, s, 19); which != "small" || !beside {
		t.Fatalf("19 rows: the dog is %s:\n%s", which, s.text())
	}
	const dogWide, gap, nameWide, markWide = 20, 4, 25, 5
	y, x := rowWith(s, 19, "█▄  █"), columnOf(s, rowWith(s, 19, "█▄  █"), "█▄  █")
	if want := (150-dogWide-gap-nameWide)/2 + dogWide + gap + markWide; x != want {
		t.Errorf("the name at column %d, want %d:\n%s", x, want, s.text())
	}
	above, under := 0, 0
	for i := range 11 {
		if braille(s.Row(y - 4 + i)) {
			if i < 4 {
				above++
			}
			if i > 6 {
				under++
			}
		}
	}
	if above != 4 || under != 4 {
		t.Errorf("the name is not in the middle of the dog:\n%s", s.text())
	}

	// wider and wider: only a dog that is whole
	for _, c := range []struct {
		main, height int
		want         string
	}{{30, 50, "none"}, {31, 50, "medium"}, {40, 50, "medium"}, {41, 50, "big"}, {48, 19, "none"}, {49, 19, "small"}} {
		s := painted(t, view(wideFor(c.main, c.height), c.height, false))
		if which, _ := dogAt(t, s, c.height); which != c.want || logoRows(s) != 3 {
			t.Errorf("column of %d on %d rows: %s, want %s:\n%s", c.main, c.height, which, c.want, s.text())
		}
	}
	for width := 20; width <= 150; width++ {
		for _, height := range []int{12, 19, 26, 50} {
			dogAt(t, painted(t, view(width, height, true)), height)
		}
	}
	// no room for the name in blocks: the mark in one row
	s = painted(t, view(24, 50, false))
	if which, _ := dogAt(t, s, 50); which != "none" || logoRows(s) != 0 || !strings.Contains(s.text(), "> NXY_") {
		t.Errorf("24 columns:\n%s", s.text())
	}

	// under a list it goes whole
	list := &List{Title: "Comandos", Entries: []ListEntry{{Name: "model", About: "el modelo"}}, Total: 9}
	for height := 12; height <= 50; height++ {
		v := view(150, height, false)
		v.List = list
		dogAt(t, painted(t, v), height)
	}

	// without colors it is there, in that of the terminal
	s = newScreen(t, 150, 44)
	v := view(150, 44, false)
	v.Words = es
	s.write((&Painter{Words: es, NoColor: true}).Paint(v))
	if which, _ := dogAt(t, s, 44); which != "big" {
		t.Errorf("without colors: %s:\n%s", which, s.text())
	}
	for _, dog := range Dogs(true) {
		for _, r := range dog {
			for _, c := range r {
				if c.Style != (canvas.Style{}) {
					t.Fatalf("color without colors: %q", c.Text)
				}
			}
		}
	}
}

func TestQuestionDog(t *testing.T) {
	for _, noColor := range []bool{false, true} {
		for _, c := range []struct {
			width, height int
			want          string
		}{
			{150, 60, "big"}, {88, 60, "big"}, {87, 60, "medium"}, {78, 60, "medium"},
			{77, 60, "small"}, {67, 60, "small"}, {66, 60, "none"},
			{150, 24, "big"}, {150, 23, "medium"}, {150, 17, "small"}, {150, 11, "none"},
		} {
			q := &Question{Words: es, NoColor: noColor, Text: [][]canvas.Cell{canvas.Cells("¿Confiás?", canvas.Style{})},
				Options: []string{"uno", "dos"}, EscKeys: "Esc salir"}
			s := newScreen(t, c.width, c.height)
			var out []string
			for _, r := range q.Rows(c.width, c.height) {
				out = append(out, textOf(r))
			}
			s.write(strings.Join(out, "\r\n"))
			which, _ := dogAt(t, s, c.height)
			if which != c.want {
				t.Errorf("%dx%d, no color %v: %s, want %s:\n%s", c.width, c.height, noColor, which, c.want, s.text())
			}
			if rowWith(s, c.height, "█▄  █") < 0 || rowWith(s, c.height, "uno") < 0 {
				t.Errorf("%dx%d: no name or no options:\n%s", c.width, c.height, s.text())
			}
		}
	}
}

func TestHomeWholeBlocks(t *testing.T) {
	list := &List{Title: "Comandos", Entries: []ListEntry{{Name: "model", About: "el modelo"}}, Total: 9}
	v := homeView(120, 34)
	v.List = list
	s := painted(t, v)
	if logoRows(s) != 3 || rowWith(s, 34, "█▄  █") > rowWith(s, 34, "Comandos") {
		t.Errorf("the logo is not whole over the list:\n%s", s.text())
	}
	for _, gone := range []string{"Seguir una charla", "Total del carrito", "Login con Google", "Subir a Go"} {
		if strings.Contains(s.text(), gone) {
			t.Errorf("part of the recent ones is seen:\n%s", s.text())
			break
		}
	}
	// with a list open it is the same with recent ones and without
	v.Recents.List = nil
	if bare := painted(t, v); bare.text() != s.text() {
		t.Errorf("without recent ones:\n%s\nwith them:\n%s", bare.text(), s.text())
	}
}

func TestHomeUnderMenu(t *testing.T) {
	entries := func(n int) (out []MenuEntry) {
		for i := range n {
			out = append(out, MenuEntry{Text: fmt.Sprintf("modelo-%d", i)})
		}
		return out
	}
	view := func(height, n int) View {
		v := homeView(150, height)
		v.Menu = &Menu{Kind: MenuModel, Title: "¿Con cuál seguimos?", Entries: entries(n)}
		return v
	}

	// at any height the name is whole over the list, and the dog whole or not there
	for height := compactBelow; height <= 60; height++ {
		for _, n := range []int{1, 12, 40} {
			s := painted(t, view(height, n))
			dogAt(t, s, height)
			name, top := rowWith(s, height, "█▄  █"), rowWith(s, height, "╭")
			if logoRows(s) != 3 || name < 0 || top < name+3 || !strings.Contains(s.text(), "modelo-0") {
				t.Errorf("%d rows, %d entries:\n%s", height, n, s.text())
				return
			}
		}
	}

	short := painted(t, view(44, 1))
	if strings.Contains(short.text(), "Seguir una") || strings.Contains(short.text(), "├─") {
		t.Errorf("the recent ones or a panel with a list open:\n%s", short.text())
	}
	top := rowWith(short, 44, "╭")
	if columnOf(short, top, "╭") != 38 || columnOf(short, top, "╮") != 111 {
		t.Errorf("not in the column of the box:\n%s", short.text())
	}
	if which, _ := dogAt(t, short, 44); which != "big" {
		t.Errorf("short menu: %s:\n%s", which, short.text())
	}

	// a long list takes up to its most rows, and leaves the rest to the dog
	long := painted(t, view(60, 40))
	if which, _ := dogAt(t, long, 60); which == "none" {
		t.Errorf("long menu without a dog:\n%s", long.text())
	}
	if n := strings.Count(long.text(), "modelo-"); n < 15 || n > menuMost {
		t.Errorf("long menu shows %d entries:\n%s", n, long.text())
	}

	// nothing moves while the list is searched
	for _, height := range []int{20, 34, 60} {
		for _, kind := range []MenuKind{MenuModel, MenuSessions} {
			for _, total := range []int{5, 30} {
				var first string
				for _, n := range []int{total, 3, 0} {
					v := homeView(150, height)
					v.Menu = &Menu{Kind: kind, Title: "Elegí", Search: "escribí", Entries: entries(n), All: entries(total)}
					s := painted(t, v)
					var still []string // the screen, but for what is in the frame
					top, bottom := rowWith(s, height, "╭"), rowWith(s, height, "╰")
					for y := range height {
						if y <= top || y >= bottom {
							still = append(still, fmt.Sprint(y, s.Row(y)))
						}
					}
					got := strings.Join(still, "\n")
					if first == "" {
						first = got
					}
					if got != first {
						t.Errorf("%d rows, %d of %d: it moves:\n%s\nwas\n%s", height, n, total, got, first)
					}
				}
			}
		}
	}

	// nothing is written in a list without a search: there is no cursor
	for _, n := range []int{1, 12} {
		if s := painted(t, view(44, n)); !s.CursorHidden() {
			row, col := s.Cursor()
			t.Errorf("%d entries: a cursor at %d,%d:\n%s", n, row, col, s.text())
		}
	}
}
