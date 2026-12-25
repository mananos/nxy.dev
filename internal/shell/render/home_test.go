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
}
