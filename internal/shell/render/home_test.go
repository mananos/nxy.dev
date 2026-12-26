package render

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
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
	for i, l := range []string{"█▄  █ ▀▄ ▄▀ █   █", "█ ▀▄█  ▄▀▄   ▀█▀", "▀   ▀ ▀   ▀   ▀   ▀▀"} {
		y := rowWith(s, 44, "█▄  █") + i
		if got := columnOf(s, y, l); got != 65 {
			t.Errorf("row %d of the logo at column %d:\n%s", i, got, s.text())
		}
	}
}

func TestHomeShape(t *testing.T) {
	now := time.Date(2026, 5, 4, 12, 0, 0, 0, time.UTC)
	view := func() View {
		return View{Project: "tienda", Branch: "fix/envio", Now: now,
			Chat: chat.Chat{Model: "casa/grande", Effort: "medium"},
			Recent: []Recent{{"Total del carrito", now}, {"Login con Google", now.Add(-24 * time.Hour)},
				{"Subir a Go 1.27", now.Add(-time.Hour)}},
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
	if logo < 28 || title != logo+4 || columnOf(s, title, "Seguir") != 40 || top != title+5 {
		t.Errorf("logo on %d, title on %d, box on %d:\n%s", logo, title, top, all)
	}
	if strings.TrimSpace(s.Row(1)) == "" {
		t.Errorf("no dog on top:\n%s", all)
	}

	v := view()
	v.Marked = 2
	s = painted(t, v)
	mustContain(t, s.text(), "› Login con Google", "Enter seguir la charla")

	// what warns is still said, once
	v = view()
	v.NoAsk, v.Trial = true, "3.1.0-beta.1"
	got := painted(t, v).text()
	for _, said := range []string{"no pide permisos", "3.1.0-beta.1"} {
		if strings.Count(got, said) != 1 {
			t.Errorf("%q:\n%s", said, got)
		}
	}

	// in a low window the one marked is still seen
	v = view()
	v.Height, v.Marked = 10, 3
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
			"both warnings":      func(v *View) { v.NoAsk = true },
			"a menu, both warns": func(v *View) { v.Menu, v.NoAsk = menu, true },
		} {
			v := homeView(width, 34)
			v.Trial = trial
			open(&v)
			s := painted(t, v)
			top, said := rowWith(s, 34, "╭"), rowWith(s, 34, trial)
			if v.NoAsk {
				said = rowWith(s, 34, "no pide permisos")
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
		Chat:   chat.Chat{Model: "casa/grande", Effort: "medium"},
		Recent: []Recent{{"Total del carrito", now}, {"Login con Google", now}, {"Subir a Go", now}},
		Width:  width, Height: height}
}

// dogAt says which dog the start has on screen: "above" the name with how many
// rows it takes down to it, "beside" it, or "none".
func dogAt(t *testing.T, s *screen, height int) (where string, rows int) {
	t.Helper()
	const blocks = "▀▄▌▐"
	y := rowWith(s, height, "█▄  █")
	if y < 0 {
		return "none", 0
	}
	x := columnOf(s, y, "█▄  █")
	left := func(y int) string {
		var out []rune
		for _, r := range s.Row(y) {
			if Width(string(out))+Width(string(r)) > x {
				break
			}
			out = append(out, r)
		}
		return string(out)
	}
	if strings.ContainsAny(left(y)+left(y+1)+left(y+2), blocks) {
		return "beside", 0
	}
	for i := range y {
		if strings.ContainsAny(s.Row(i), blocks) {
			return "above", y - i
		}
	}
	return "none", 0
}

func TestHomeSmallDog(t *testing.T) {
	view := func(width, height int, recent bool) View {
		v := homeView(width, height)
		if !recent {
			v.Recent = nil
		}
		return v
	}
	// taller and taller: the name, the small one beside it, and one on top
	for _, recent := range []bool{false, true} {
		var seen []string
		for height := compactBelow; height <= 48; height++ {
			s := painted(t, view(150, height, recent))
			where, rows := dogAt(t, s, height)
			if where == "above" {
				where = map[bool]string{false: "medium", true: "big"}[rows > 20]
			}
			if logoRows(s) != 3 {
				where = "no logo"
			}
			if len(seen) == 0 || seen[len(seen)-1] != where {
				seen = append(seen, where)
			}
		}
		// in a very low window the recent ones leave no room for the logo
		if got := strings.TrimPrefix(strings.Join(seen, " "), "no logo "); got != "none beside medium big" {
			t.Errorf("recent %v: from low to tall: %s", recent, got)
		}
	}

	// beside: nine rows with the name centered in them, all of it centered
	s := painted(t, view(150, 19, false))
	if where, _ := dogAt(t, s, 19); where != "beside" {
		t.Fatalf("19 rows: the dog is %s:\n%s", where, s.text())
	}
	y, x := rowWith(s, 19, "█▄  █"), columnOf(s, rowWith(s, 19, "█▄  █"), "█▄  █")
	const dogWide, gap, nameWide = 22, 4, 20
	if want := (150-dogWide-gap-nameWide)/2 + dogWide + gap; x != want {
		t.Errorf("the name at column %d, want %d:\n%s", x, want, s.text())
	}
	above, under := 0, 0
	for i := range 9 {
		row := []rune(s.Row(y - 3 + i))
		dog := strings.TrimSpace(string(row[:min(len(row), x-gap)]))
		if len(row) > x-gap && strings.TrimSpace(string(row[x-gap:min(len(row), x)])) != "" {
			t.Errorf("row %d of the dog reaches the name:\n%s", i, s.text())
		}
		if dog != "" && i < 3 {
			above++
		}
		if dog != "" && i > 5 {
			under++
		}
	}
	if above == 0 || under == 0 {
		t.Errorf("the dog is not above and under the name:\n%s", s.text())
	}
	if y-4 >= 0 && strings.TrimSpace(s.Row(y-4)) != "" {
		t.Errorf("more than nine rows:\n%s", s.text())
	}

	// as wide as both, or only the name; also where a medium one is too wide
	wideFor := func(main, height int) int { // the screen with a column of main cells
		width := main
		for alone(width, height, 0).main < main {
			width++
		}
		return width
	}
	for _, c := range []struct {
		width, height int
		want          string
	}{{wideFor(46, 19), 19, "beside"}, {wideFor(46, 19) - 1, 19, "none"}, {wideFor(47, 40), 40, "beside"}} {
		s := painted(t, view(c.width, c.height, false))
		if where, _ := dogAt(t, s, c.height); where != c.want || logoRows(s) != 3 {
			t.Errorf("%dx%d: %s, want %s:\n%s", c.width, c.height, where, c.want, s.text())
		}
	}

	// under a list it goes whole
	v := view(150, 19, false)
	v.List = &List{Title: "Comandos", Entries: []ListEntry{{Name: "model", About: "el modelo"}}, Total: 9}
	s = painted(t, v)
	list := rowWith(s, 19, "Comandos")
	if list < 0 || logoRows(s) != 0 {
		t.Fatalf("under a list:\n%s", s.text())
	}
	for i := range list {
		if strings.ContainsAny(s.Row(i), "▀▄▌▐") {
			t.Errorf("part of the dog is seen under a list:\n%s", s.text())
			break
		}
	}

	// without colors there is none
	s = newScreen(t, 150, 19)
	v = view(150, 19, false)
	v.Words = es
	s.write((&Painter{Words: es, NoColor: true}).Paint(v))
	if where, _ := dogAt(t, s, 19); where != "none" || logoRows(s) != 3 {
		t.Errorf("without colors: %s:\n%s", where, s.text())
	}
}

func TestHomeWholeBlocks(t *testing.T) {
	list := &List{Title: "Comandos", Entries: []ListEntry{{Name: "model", About: "el modelo"}}, Total: 9}
	plain := painted(t, homeView(120, 34))
	v := homeView(120, 34)
	v.List = list
	s := painted(t, v)
	if logoRows(s) != 3 || rowWith(s, 34, "█▄  █") != rowWith(plain, 34, "█▄  █") {
		t.Errorf("the logo is not covered, and is not as it was:\n%s", s.text())
	}
	for _, gone := range []string{"Seguir una charla", "Total del carrito", "Login con Google", "Subir a Go"} {
		if strings.Contains(s.text(), gone) {
			t.Errorf("part of the recent ones is seen:\n%s", s.text())
			break
		}
	}
	v = homeView(120, 34)
	v.List, v.Recent = list, nil
	if s := painted(t, v); logoRows(s) != 0 || !strings.Contains(s.text(), "Comandos") {
		t.Errorf("part of the logo is seen:\n%s", s.text())
	}
}

func TestHomeUnderMenu(t *testing.T) {
	plain := painted(t, homeView(150, 44))
	menu := func(entries int) *screen {
		v := homeView(150, 44)
		m := &Menu{Kind: MenuModel, Title: "¿Con cuál seguimos?"}
		for i := range entries {
			m.Entries = append(m.Entries, MenuEntry{Text: fmt.Sprintf("modelo-%d", i)})
		}
		v.Menu = m
		return painted(t, v)
	}
	same := func(s *screen, rows int) {
		t.Helper()
		for y := range rows {
			if s.Row(y) != plain.Row(y) {
				t.Errorf("row %d moved: %q, was %q\n%s", y, s.Row(y), plain.Row(y), s.text())
				return
			}
		}
		if strings.Contains(s.text(), "├─") || strings.Contains(s.text(), "fix/envio") && !strings.Contains(plain.Row(0), "fix/envio") && strings.Contains(s.Row(1), "fix/envio") {
			t.Errorf("a header or a panel:\n%s", s.text())
		}
	}

	short := menu(1)
	same(short, rowWith(plain, 44, "Seguir una charla"))
	if strings.Contains(short.text(), "Seguir una") {
		t.Errorf("the recent ones with a list open:\n%s", short.text())
	}
	top := rowWith(short, 44, "╭")
	if columnOf(short, top, "╭") != 38 || columnOf(short, top, "╮") != 111 {
		t.Errorf("not in the column of the box:\n%s", short.text())
	}
	if logoRows(short) != 3 || !strings.Contains(short.text(), "modelo-0") {
		t.Errorf("short menu:\n%s", short.text())
	}

	long := menu(12)
	same(long, rowWith(long, 44, "╭"))
	if logoRows(long) != 0 || strings.Contains(long.text(), "Seguir una") || !strings.Contains(long.text(), "modelo-11") {
		t.Errorf("long menu:\n%s", long.text())
	}

	// nothing is written in a list without a search: there is no cursor
	for _, entries := range []int{1, 12} {
		if s := menu(entries); !s.CursorHidden() {
			row, col := s.Cursor()
			t.Errorf("%d entries: a cursor at %d,%d:\n%s", entries, row, col, s.text())
		}
	}
}
