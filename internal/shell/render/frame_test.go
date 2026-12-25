package render

import (
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
)

// painted is the screen that shows v, with its margins.
func painted(t *testing.T, v View) *screen {
	t.Helper()
	v.Words = es
	s := newScreen(t, v.Width, v.Height)
	s.write((&Painter{Words: es}).Paint(v))
	return s
}

// startsAt is the column the leftmost thing on the screen starts at.
func startsAt(s *screen, height int) int {
	least := -1
	for y := range height {
		r := s.Row(y)
		if strings.TrimSpace(r) == "" {
			continue
		}
		if n := len(r) - len(strings.TrimLeft(r, " ")); least < 0 || n < least {
			least = n
		}
	}
	return least
}

func TestMargins(t *testing.T) {
	for _, c := range []struct{ width, height, margin int }{{150, 44, 3}, {84, 26, 2}, {80, 8, 0}} {
		s := painted(t, View{Project: "tienda", Branch: "main", Chat: talked(36000), Title: "t", Width: c.width, Height: c.height})
		if got := startsAt(s, c.height); got != c.margin {
			t.Errorf("%dx%d: starts at %d, want %d:\n%s", c.width, c.height, got, c.margin, s.text())
		}
		if c.margin == 0 {
			continue
		}
		for _, y := range []int{0, c.height - 1} {
			if strings.TrimSpace(s.Row(y)) != "" {
				t.Errorf("%dx%d: no margin on row %d: %q", c.width, c.height, y, s.Row(y))
			}
		}
		for y := range c.height {
			if w := Width(strings.TrimRight(s.Row(y), " ")); w > c.width-c.margin {
				t.Errorf("%dx%d: row %d reaches %d: %q", c.width, c.height, y, w, s.Row(y))
			}
		}
		// the cursor and the mouse go by the screen
		if row, col := s.Cursor(); col != c.margin+3 || !strings.HasPrefix(strings.TrimLeft(s.Row(row), " "), "│") {
			t.Errorf("%dx%d: cursor at %d of %q", c.width, c.height, col, s.Row(row))
		}
	}
}

func TestOneFrame(t *testing.T) {
	const width, height = 84, 26
	var asked chat.Chat
	apply(&asked, chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.Question, ID: "q",
		Question: &chat.Ask{Kind: chat.AskPermission, Title: "bash", Message: "rm x", Covers: chat.CoversCommand}})
	for name, c := range map[string]struct {
		view  View
		title string
	}{
		"box":      {View{Chat: chat.Chat{Items: underway}, Text: "hola", Cursor: 4}, "╭─ nxy  Listo "},
		"list":     {View{Menu: &Menu{Kind: MenuModel, Title: "Elegí", Entries: []MenuEntry{{Text: "uno"}}}}, "╭─ modelo  Elegí: "},
		"question": {View{Chat: asked, Ask: &AskView{ID: "q"}}, "╭─ Te pide permiso "},
	} {
		c.view.Width, c.view.Height = width, height
		got := painted(t, c.view).text()
		mustContain(t, got, c.title)
		for _, corner := range []string{"╭", "╮", "╰", "╯"} {
			if n := strings.Count(got, corner); n != 1 {
				t.Errorf("%s: %d of %s:\n%s", name, n, corner, got)
			}
		}
		for _, r := range strings.Split(got, "\n") {
			if i := strings.IndexRune(r, '╭'); i >= 0 && !strings.HasSuffix(r, "─╮") {
				t.Errorf("%s: the top is not whole: %q", name, r)
			}
		}
	}

	// the leash joins the frame of the box
	got := painted(t, View{Chat: talked(36000), Title: "t", Width: 150, Height: 44}).text()
	mustContain(t, got, "┬────╯", "╰")
}

func TestReadingWidth(t *testing.T) {
	long := talked(36000)
	apply(&long, chat.Event{Type: chat.Notice, Text: strings.Repeat("palabra ", 100)})
	for _, width := range []int{100, 119, 120, 150, 260} {
		s := painted(t, View{Chat: long, Title: "t", Width: width, Height: 44})
		widest := 0
		for y := range 44 {
			r := s.Row(y)
			if i := strings.LastIndex(r, "palabra"); i >= 0 {
				widest = max(widest, Width(r[strings.Index(r, "palabra"):i+len("palabra")]))
			}
		}
		if widest == 0 || widest > 100 {
			t.Errorf("%d: the text takes %d cells:\n%s", width, widest, s.text())
		}
		if got := strings.Contains(s.text(), "├"); got != (width >= 120) {
			t.Errorf("%d: a panel %v:\n%s", width, got, s.text())
		}
	}
}

func TestYellowOnlyNow(t *testing.T) {
	const width, height = 150, 44
	yellow := func(v View) (out []string) {
		v.Width, v.Height, v.Project, v.Branch, v.Title = width, height, "tienda", "main", "t"
		s := painted(t, v)
		for y := range height {
			for x := range width {
				// the dog is a drawing of the brand
				if st := s.Cell(y, x).Style; (x < columns(width, height).left+columns(width, height).main || y > 18) &&
					(st.Fg == canvas.Yellow || st.Bg == canvas.Yellow || st.Fg == canvas.Index(3)) {
					out = append(out, s.Row(y))
					break
				}
			}
		}
		return out
	}
	rest := talked(36000)
	if got := yellow(View{Chat: rest, Text: "hola"}); len(got) > 0 {
		t.Errorf("at rest:\n%s", strings.Join(got, "\n"))
	}
	working := talked(36000)
	apply(&working, chat.Event{Type: chat.TurnStarted},
		chat.Event{Type: chat.ToolStarted, ID: "t", Tool: "bash", Action: chat.ActionRun})
	if got := yellow(View{Chat: working}); len(got) == 0 {
		t.Error("nothing says it works")
	}
}
