package render

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
)

// cellOf is the style of the first cell of text on the first row that has it.
func cellOf(t *testing.T, s *screen, height int, text string) canvas.Style {
	t.Helper()
	y := rowWith(s, height, text)
	if y < 0 {
		t.Fatalf("no %q:\n%s", text, s.text())
	}
	return s.Cell(y, columnOf(s, y, text)).Style
}

func TestCardWords(t *testing.T) {
	var c chat.Chat
	apply(&c, chat.Event{Type: chat.TurnStarted},
		chat.Event{Type: chat.ToolStarted, ID: "t", Tool: "edit", Action: chat.ActionEdit, Input: json.RawMessage(`{"path":"a.go"}`)},
		chat.Event{Type: chat.ToolEnded, ID: "t", Lines: &chat.Lines{Added: 1, Removed: 1}, Changes: []chat.Change{
			{Sign: chat.ChangeRemoved, Number: 3, Text: "return sub()"},
			{Sign: chat.ChangeAdded, Number: 3, Text: "return subtotal()"},
		}})
	s := painted(t, View{Chat: c, Width: 60, Height: 30})
	for text, want := range map[string]canvas.Color{"subtotal()": addedMarked, "sub()": removedMarked} {
		y := rowWith(s, 30, text)
		x := columnOf(s, y, text)
		// the whole word, and neither what is before nor what follows it
		for i := range len(text) - 2 {
			if got := s.Cell(y, x+i).Style.Bg; got != want {
				t.Errorf("%q: cell %d is %v, want %v", text, i, got, want)
			}
		}
		for _, i := range []int{-1, len(text) - 2} {
			if got := s.Cell(y, x+i).Style.Bg; got == want {
				t.Errorf("%q: cell %d is marked", text, i)
			}
		}
	}
}

func TestWaitingSmall(t *testing.T) {
	var c chat.Chat
	apply(&c, chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.Question, ID: "q",
		Question: &chat.Ask{Kind: chat.AskInput, Title: "Nombre"}})
	s := painted(t, View{Chat: c, Ask: &AskView{ID: "q"}, Width: 60, Height: compactBelow - 2})
	if got := cellOf(t, s, compactBelow-2, "te espera").Fg; got != canvas.Yellow {
		t.Errorf("waiting is %v", got)
	}
}

func TestModelMenuAir(t *testing.T) {
	menu := &Menu{Kind: MenuModel, Title: "¿Con cuál seguimos?",
		Entries: []MenuEntry{{Group: "Claude", Text: "Opus"}, {Group: "Claude", Text: "Sonnet"}}}
	s := painted(t, View{Menu: menu, Width: 84, Height: 30})
	head, last := rowWith(s, 30, "Claude"), rowWith(s, 30, "Sonnet")
	for _, y := range []int{head - 1, last + 1} {
		if got := strings.Trim(s.Row(y), " "); strings.Trim(got, "│ ") != "" || !strings.HasPrefix(got, "│") {
			t.Errorf("no air on row %d: %q\n%s", y, got, s.text())
		}
	}
	side := columnOf(s, head, "│")
	if got := columnOf(s, head, "Claude") - side; got != 3 {
		t.Errorf("group at %d from the side", got)
	}
	if got := columnOf(s, last, "Sonnet") - side; got != 5 {
		t.Errorf("entry at %d from the side", got)
	}
}

func TestSelectedRow(t *testing.T) {
	const width, height = 84, 30
	views := map[string]View{
		"list": {Text: "/", Cursor: 1, List: &List{Title: "Comandos", Total: 2,
			Entries: []ListEntry{{Name: "model", About: "cambiar"}, {Name: "copy", About: "copiar"}}}},
		"menu": {Menu: &Menu{Kind: MenuSessions, Title: "Elegí",
			Entries: []MenuEntry{{Text: "model"}, {Text: "copy"}}}},
	}
	for name, v := range views {
		v.Width, v.Height, v.Words = width, height, es
		for _, p := range []*Painter{{Words: es}, {Words: es, Color256: true}} {
			s := newScreen(t, width, height)
			s.write(p.Paint(v))
			on, off := rowWith(s, height, "model"), rowWith(s, height, "copy")
			from, to := columnOf(s, on, "│")+1, Width(strings.TrimRight(s.Row(on), " "))-1
			bg := s.Cell(on, from).Style.Bg
			if bg == 0 || bg == canvas.Index(232) {
				t.Fatalf("%s: nothing behind the chosen one: %v\n%s", name, bg, s.text())
			}
			for x := from; x < to; x++ {
				if s.Cell(on, x).Style.Bg != bg {
					t.Errorf("%s: cell %d is not behind", name, x)
					break
				}
				if s.Cell(off, x).Style.Bg != 0 {
					t.Errorf("%s: cell %d of another one is behind", name, x)
					break
				}
			}
			if !s.Cell(on, columnOf(s, on, "model")).Style.Bold {
				t.Errorf("%s: the name is not bold", name)
			}
		}
		s := newScreen(t, width, height)
		s.write((&Painter{Words: es, NoColor: true}).Paint(v))
		mustContain(t, s.text(), "›")
		if st := cellOf(t, s, height, "model"); st.Bg != 0 {
			t.Errorf("%s: a color without colors: %v", name, st.Bg)
		}
	}
}

func TestListStill(t *testing.T) {
	options := []ListEntry{{Name: "uno"}, {Name: "dos"}, {Name: "tres"}, {Name: "cuatro"}, {Name: "cinco"}}
	for _, size := range [][2]int{{120, 34}, {150, 44}} {
		width, height := size[0], size[1]
		for name, c := range map[string]chat.Chat{"start": {Model: "casa/grande"}, "talk": talked(36000)} {
			var rows [][]string
			for _, n := range []int{0, 1, 5} {
				s := painted(t, View{Project: "tienda", Title: "t", Chat: c, Text: "/", Cursor: 1,
					List: &List{Title: "Comandos", Total: 5, Entries: options[:n]}, Width: width, Height: height})
				var all []string
				for y := range height {
					all = append(all, s.Row(y))
				}
				rows = append(rows, all)
			}
			if all := strings.Join(rows[0], "\n"); name == "start" && (!braille(all) || !strings.Contains(all, "█▄  █")) {
				t.Errorf("%dx%d: no dog or no name over the list:\n%s", width, height, all)
			}
			box := -1
			for y, r := range rows[0] {
				if strings.Contains(r, "╭") {
					box = y
				}
			}
			for i, n := range []int{1, 5} {
				got := rows[i+1]
				covered := box - n - 2 // with its frame
				if rowsHave(got[covered:box], "╭", "╰") != true {
					t.Errorf("%s %dx%d: no list of %d over the box:\n%s", name, width, height, n, strings.Join(got, "\n"))
				}
				for y := range height {
					// of a conversation, the text goes up to make room; at the
					// start the place of the list is kept, so nothing moves
					same := y >= box || name == "start" && y < covered
					if same && got[y] != rows[0][y] {
						t.Errorf("%s %dx%d: row %d moves with %d: %q, was %q", name, width, height, y, n, got[y], rows[0][y])
					}
				}
			}
		}
	}
}

// rowsHave reports whether the first of rows has first and the last one has last.
func rowsHave(rows []string, first, last string) bool {
	return len(rows) > 1 && strings.Contains(rows[0], first) && strings.Contains(rows[len(rows)-1], last)
}

func TestPanelShape(t *testing.T) {
	s := painted(t, View{Project: "tienda", Title: "Total del carrito", Chat: talked(36000), Width: 150, Height: 44})
	model := rowWith(s, 44, "├─ grande")
	title := rowWith(s, 44, "├─ Total del carrito")
	if model < 0 || title < 0 {
		t.Fatalf("no panel:\n%s", s.text())
	}
	// a free row under the dog
	if _, after, ok := strings.Cut(s.Row(model-1), "│"); !ok || strings.TrimSpace(after) != "" {
		t.Errorf("no air under the dog: %q", s.Row(model-1))
	}
	end := func(y int) int { return Width(strings.TrimRight(s.Row(y), " ")) }
	for y, want := range map[int]string{model: "medium", model + 1: "/model", title: "18%", title + 1: "─"} {
		if !strings.HasSuffix(strings.TrimRight(s.Row(y), " "), want) || end(y) != end(model) {
			t.Errorf("row %d does not end with %q at %d: %q", y, want, end(model), s.Row(y))
		}
	}
	bar := s.Row(title + 1)
	if n := strings.Count(bar, "━") + strings.Count(bar, "─"); n != end(model)-columnOf(s, model, "grande") {
		t.Errorf("the bar takes %d cells: %q", n, bar)
	}
}

func TestMineBold(t *testing.T) {
	s := painted(t, View{Chat: talked(36000), Width: 84, Height: 30})
	if !cellOf(t, s, 30, "xxxx").Bold {
		t.Error("what was said is not bold")
	}
}
