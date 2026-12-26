package render

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// TestWindow: over a conversation a list is a window, with its keys inside and
// the rest faded; on a small screen it takes all of it.
func TestWindow(t *testing.T) {
	menu := func(n int) *Menu {
		m := &Menu{Kind: MenuModel, Title: "Elegí", Search: "su nombre"}
		for i := range n {
			m.Entries = append(m.Entries, MenuEntry{Text: fmt.Sprintf("modelo-%d", i)})
		}
		m.All = m.Entries
		return m
	}
	view := func(width, height, n int) View {
		return View{Words: es, Project: "tienda", Chat: talked(36000), Title: "t", Menu: menu(n), Width: width, Height: height}
	}
	// frame is where the window is on s: its corners
	frame := func(s *screen, height int) (top, bottom, left, right int) {
		t.Helper()
		top = rowWith(s, height, "╭─ Elegí ")
		if top < 0 {
			t.Fatalf("no window:\n%s", s.text())
		}
		left = columnOf(s, top, "╭─ Elegí ")
		_, after, _ := strings.Cut(s.Row(top), "╭─ Elegí ")
		before, _, _ := strings.Cut(after, "╮")
		right = left + Width("╭─ Elegí ") + Width(before)
		bottom = -1
		for y := top + 1; y < height; y++ {
			if s.Cell(y, left).Text == "╰" {
				bottom = y
				break
			}
		}
		if bottom < 0 || s.Cell(bottom, right).Text != "╯" {
			t.Fatalf("the window does not close:\n%s", s.text())
		}
		return top, bottom, left, right
	}

	// centered, with its keys inside and the conversation faded behind
	s := painted(t, view(150, 44, 3))
	top, bottom, left, right := frame(s, 44)
	if right-left+1 != windowWidth || left != (150-windowWidth)/2 || top < windowAir || 43-bottom < windowAir || max(top-(43-bottom), 43-bottom-top) > 1 {
		t.Errorf("at %d,%d to %d,%d:\n%s", top, left, bottom, right, s.text())
	}
	for _, inside := range []string{"Buscar", "› modelo-0", "Esc cerrar"} {
		if y := rowWith(s, 44, inside); y <= top || y >= bottom {
			t.Errorf("%q is not inside:\n%s", inside, s.text())
		}
	}
	mustContain(t, s.text(), "╭─ nxy ", "tienda", "xxxx")
	bare := view(150, 44, 3)
	bare.Menu = nil
	clear := painted(t, bare)
	was, is := clear.Cell(1, 3).Style, s.Cell(1, 3).Style
	if was.Fg != canvas.Gold || is.Fg == was.Fg || is.Fg == 0 || is.Bold {
		t.Errorf("behind is not faded: %+v, was %+v", is, was)
	}
	if got := s.Cell(top, left).Style.Fg; got != waitingColor {
		t.Errorf("the frame is %v", got)
	}

	// the cursor is in the search of the window
	v := view(150, 44, 3)
	v.Menu.Filter = "mo"
	s = painted(t, v)
	y := rowWith(s, 44, "Buscar  mo")
	if row, col := s.Cursor(); s.CursorHidden() || row != y || col != columnOf(s, y, "Buscar  mo")+Width("Buscar  mo") {
		t.Errorf("cursor at %d,%d:\n%s", row, col, s.text())
	}
	v.Menu.Search, v.Menu.Filter = "", ""
	if s = painted(t, v); !s.CursorHidden() {
		t.Errorf("a cursor without a search:\n%s", s.text())
	}

	// the hint is said in it, and not behind
	v = view(150, 44, 3)
	v.Hint = "una pista"
	s = painted(t, v)
	top, bottom, _, _ = frame(s, 44)
	if y := rowWith(s, 44, "una pista"); y <= top || y >= bottom || strings.Count(s.text(), "una pista") != 1 {
		t.Errorf("the hint:\n%s", s.text())
	}

	// the keys that do not fit go on in another row
	v = view(80, 30, 3)
	v.Menu.Help = "uno " + strings.Repeat("a", 30) + " · dos " + strings.Repeat("b", 30) + " · tres " + strings.Repeat("c", 30)
	mustContain(t, painted(t, v).text(), "uno aaa", "dos bbb", "tres ccc")

	// its height is kept while it is searched
	full := view(150, 44, 8)
	whole := painted(t, full)
	full.Menu.Entries = full.Menu.Entries[:1]
	a, b, _, _ := frame(whole, 44)
	c, d, _, _ := frame(painted(t, full), 44)
	if a != c || b != d {
		t.Errorf("it moves: %d-%d, then %d-%d", a, b, c, d)
	}

	// only a small screen is all taken
	for _, c := range []struct {
		width, height, entries int
		all                    bool
	}{{80, 24, 3, false}, {79, 30, 3, true}, {100, 23, 3, true}, {100, 24, 18, false}, {100, 40, 18, false}} {
		s := painted(t, view(c.width, c.height, c.entries))
		top, bottom, left, right := frame(s, c.height)
		all := top == 0 && left == 0 && right == c.width-1 && bottom == c.height-1
		if all != c.all {
			t.Errorf("%dx%d with %d: at %d,%d to %d,%d:\n%s", c.width, c.height, c.entries, top, left, bottom, right, s.text())
		}
		if !c.all && (left < windowSide || top < windowAir) {
			t.Errorf("%dx%d: no air:\n%s", c.width, c.height, s.text())
		}
		mustContain(t, s.text(), "› modelo-0", "Esc cerrar")
	}
	// also on a very low one
	for height := 4; height < compactBelow; height++ {
		mustContain(t, painted(t, view(60, height, 3)).text(), "› modelo-0")
	}

	// wide letters behind are not split
	var wide chat.Chat
	for i := range 60 {
		apply(&wide, chat.Event{Type: chat.Notice, Text: strings.Repeat(" ", i%2) + strings.Repeat("漢", 80)})
	}
	for _, width := range []int{100, 101} {
		v = view(width, 40, 3)
		v.Chat = wide
		s = painted(t, v)
		top, bottom, left, right = frame(s, 40)
		for y := top + 1; y < bottom; y++ {
			if s.Cell(y, left).Text != "│" || s.Cell(y, right).Text != "│" {
				t.Errorf("%d: the side of row %d:\n%s", width, y, s.text())
			}
		}
	}

	// without colors: what is behind is dim, with its frame and the mark
	p := &Painter{Words: es, NoColor: true}
	s = newScreen(t, 150, 44)
	s.write(p.Paint(view(150, 44, 3)))
	frame(s, 44)
	if got := s.Cell(1, 3); got.Text != ">" || !got.Style.Dim || got.Style.Bold {
		t.Errorf("behind without colors: %q %+v", got.Text, got.Style)
	}
	mustContain(t, s.text(), "› modelo-0")

	// the mouse does not mark what is behind
	p = &Painter{Words: es}
	s = newScreen(t, 150, 44)
	s.write(p.Paint(view(150, 44, 3)))
	y = rowWith(s, 44, "xxxx")
	p.Press(columnOf(s, y, "xxxx"), y)
	p.Drag(columnOf(s, y, "xxxx")+10, y)
	if got := p.Release(columnOf(s, y, "xxxx")+10, y); got != "" {
		t.Errorf("marked %q", got)
	}

	// a permission goes below, with no window
	v = view(150, 44, 3)
	apply(&v.Chat, chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.Question, ID: "q",
		Question: &chat.Ask{Kind: chat.AskPermission, Title: "bash", Message: "rm x", Covers: chat.CoversCommand}})
	v.Ask = &AskView{ID: "q"}
	s = painted(t, v)
	mustContain(t, s.text(), "╭─ Te pide permiso ")
	if strings.Contains(s.text(), "Elegí") {
		t.Errorf("a window with a question:\n%s", s.text())
	}
}

// TestWindowViews: the help, the notes with their question, the memory and what
// is asked before deleting are in the window over a conversation, and under the
// name at the start.
func TestWindowViews(t *testing.T) {
	lines := func(n int) (out []string) {
		for i := range n {
			out = append(out, fmt.Sprintf("renglón-%02d", i))
		}
		return out
	}
	help := func(n int) *Page { return &Page{Words: es, Title: "Ayuda", Lines: lines(n)} }
	asking := &Menu{Kind: MenuUpdate, Title: "¿Instalar la 3.1.0?", Selected: 1,
		Entries: []MenuEntry{{Text: "Sí, instalar"}, {Text: "No"}}}
	confirming := func() *Memory {
		m := remembering(false)
		m.Confirm = true
		return m
	}
	talk := talked(36000)
	over := func(width, height int, pane Pane, menu *Menu) View {
		return View{Words: es, Project: "tienda", Chat: talk, Title: "t", Pane: pane, Menu: menu, Width: width, Height: height}
	}
	// corner is where the frame that says title opens
	corner := func(t *testing.T, s *screen, height int, title string) (top, left int) {
		t.Helper()
		if top = rowWith(s, height, "╭─ "+title); top < 0 {
			t.Fatalf("no frame %q:\n%s", title, s.text())
		}
		return top, columnOf(s, top, "╭─ "+title)
	}
	// oneFrame checks that the frame at left closes under all of inside
	oneFrame := func(t *testing.T, s *screen, height, top, left int, inside ...string) {
		t.Helper()
		bottom := -1
		for y := top + 1; y < height; y++ {
			if s.Cell(y, left).Text == "╰" {
				bottom = y
				break
			}
		}
		if bottom < 0 {
			t.Fatalf("the frame does not close:\n%s", s.text())
		}
		for _, said := range inside {
			if y := rowWith(s, height, said); y <= top || y >= bottom {
				t.Errorf("%q is not inside:\n%s", said, s.text())
			}
		}
	}

	for name, c := range map[string]struct {
		title  string
		pane   func() Pane
		menu   *Menu
		inside []string
	}{
		"help": {"Ayuda", func() Pane { return help(3) }, nil, []string{"renglón-00", "renglón-02", "Esc, Enter"}},
		"notes": {"¿Instalar la 3.1.0?", func() Pane { return help(3) }, asking,
			[]string{"renglón-02", "Sí, instalar", "› No", "Enter confirmar"}},
		"memory": {"memoria · tienda", func() Pane { return remembering(false) }, nil,
			[]string{"Reglas 3", "› K3", "buscar, por ejemplo", "Esc volver"}},
		"delete": {"memoria · tienda", func() Pane { return confirming() }, nil,
			[]string{"› K3", "¿Borrar K3?", "› No", "Sí, borrarla", "Enter confirmar"}},
	} {
		t.Run(name, func(t *testing.T) {
			// over a conversation, centered, with it behind
			s := painted(t, over(120, 30, c.pane(), c.menu))
			top, left := corner(t, s, 30, c.title)
			if top < windowAir || left != (120-windowWidth)/2 {
				t.Errorf("at %d,%d:\n%s", top, left, s.text())
			}
			oneFrame(t, s, 30, top, left, c.inside...)
			mustContain(t, s.text(), "╭─ nxy ", "tienda", "xxxx")

			// at the start, under the name and with no conversation behind
			v := over(120, 30, c.pane(), c.menu)
			v.Chat = chat.Chat{}
			if AtHome(v) {
				t.Error("the keys are still those of the start")
			}
			s = painted(t, v)
			top, left = corner(t, s, 30, c.title)
			if y := rowWith(s, 30, "▀▄ ▄▀"); y < 0 || y >= top {
				t.Errorf("not under the name:\n%s", s.text())
			}
			oneFrame(t, s, 30, top, left, c.inside...)

			// on a small screen it takes all of it
			s = painted(t, over(70, 22, c.pane(), c.menu))
			top, left = corner(t, s, 22, c.title)
			if top != 0 || left != 0 || s.Cell(21, 0).Text != "╰" {
				t.Errorf("not all of it, at %d,%d:\n%s", top, left, s.text())
			}
			oneFrame(t, s, 22, top, left, c.inside...)
		})
	}

	// the last row is reached, and the options stay
	for _, menu := range []*Menu{nil, asking} {
		for _, size := range [][2]int{{120, 30}, {70, 22}, {60, 8}} {
			page, p := help(60), &Painter{Words: es}
			v := over(size[0], size[1], page, menu)
			s := newScreen(t, size[0], size[1])
			s.write(p.Paint(v))
			if strings.Contains(s.text(), "renglón-59") || p.Room() < 1 || p.Room() >= size[1] {
				t.Fatalf("%v: %d rows:\n%s", size, p.Room(), s.text())
			}
			mustContain(t, s.text(), "renglón-00")
			page.Scroll(1000)
			s.write(p.Paint(v))
			mustContain(t, s.text(), "renglón-59")
			if menu != nil {
				mustContain(t, s.text(), "› No")
			}
			page.Scroll(-p.Room())
			s.write(p.Paint(v))
			if strings.Contains(s.text(), "renglón-59") {
				t.Errorf("%v: it does not go back:\n%s", size, s.text())
			}
		}
	}

	// the cursor is in the search of the memory
	m := remembering(false)
	m.Searching, m.Query, m.Cursor = true, "iva", 3
	s := painted(t, over(120, 30, m, nil))
	y := rowWith(s, 30, "/ iva")
	if row, col := s.Cursor(); s.CursorHidden() || row != y || col != columnOf(s, y, "/ iva")+Width("/ iva") {
		t.Errorf("cursor at %d,%d:\n%s", row, col, s.text())
	}
}

// helpPage is the help as the shell opens it.
func helpPage() *Page {
	return &Page{Words: es, Title: "Ayuda", Lines: strings.Split(es.Say("shell.help"), "\n"), Columns: true}
}

// said is what a row says.
func said(r []canvas.Cell) string {
	var b strings.Builder
	for _, c := range r {
		b.WriteString(c.Text)
	}
	return strings.TrimRight(b.String(), " ")
}

// TestHelpWindow: only a small screen is all taken; the help is in two columns,
// says how to go through it only if there is something to, and has the frame of
// the lists.
func TestHelpWindow(t *testing.T) {
	over := func(pane Pane, menu *Menu) View {
		return View{Words: es, Project: "tienda", Chat: talked(36000), Title: "t", Pane: pane, Menu: menu, Width: 140, Height: 40}
	}
	page, p := helpPage(), &Painter{Words: es}
	s := newScreen(t, 140, 40)
	s.write(p.Paint(over(page, nil)))
	top := rowWith(s, 40, "╭─ Ayuda ")
	if top < windowAir || columnOf(s, top, "╭─ Ayuda ") != (140-windowWidth)/2 {
		t.Fatalf("not a window:\n%s", s.text())
	}
	mustContain(t, s.text(), "╭─ nxy ", "xxxx", "Comandos", "↑↓ recorrer")
	if strings.Contains(s.text(), "↑↓ ·") {
		t.Errorf("loose keys:\n%s", s.text())
	}
	page.Scroll(1000)
	s.write(p.Paint(over(page, nil)))
	mustContain(t, s.text(), "--resume", "╭─ Ayuda ")

	short := painted(t, over(&Page{Words: es, Title: "Ayuda", Lines: []string{"algo"}}, nil)).text()
	if strings.Contains(short, "recorrer") {
		t.Errorf("nothing to go through:\n%s", short)
	}
	mustContain(t, short, "Esc, Enter o escribir cierran")

	// a list too wide or too long for it stays a window
	m := &Menu{Title: "Elegí"}
	for i := range 40 {
		m.Entries = append(m.Entries, MenuEntry{Text: fmt.Sprintf("%02d %s", i, strings.Repeat("largo ", 20))})
	}
	s = painted(t, over(nil, m))
	if top := rowWith(s, 40, "╭─ Elegí "); top < windowAir || columnOf(s, top, "╭─ Elegí ") != (140-windowWidth)/2 {
		t.Errorf("not a window:\n%s", s.text())
	}

	// the frame and the title of every window are those of the lists
	frame := func(v View, title string) (canvas.Style, canvas.Style) {
		s := painted(t, v)
		y := rowWith(s, 40, "╭─ "+title)
		x := columnOf(s, y, "╭─ "+title)
		return s.Cell(y, x).Style, s.Cell(y, x+3).Style
	}
	list, listTitle := frame(over(nil, &Menu{Title: "Elegí", Entries: []MenuEntry{{Text: "a"}}}), "Elegí")
	for title, pane := range map[string]Pane{"Ayuda": helpPage(), "memoria · tienda": remembering(false)} {
		if st, name := frame(over(pane, nil), title); st.Fg != list.Fg || name.Fg != listTitle.Fg || name.Bold != listTitle.Bold {
			t.Errorf("%s: %+v %+v, the lists %+v %+v", title, st, name, list, listTitle)
		}
	}
}

// TestHelpColumns: a row for each key or command, what it does starting at the
// same column, and nothing lost or cut in a narrow one.
func TestHelpColumns(t *testing.T) {
	for _, lang := range []string{"es", "en"} {
		lines := strings.Split(words.New(lang).Say("shell.help"), "\n")
		page := &Page{Words: words.New(lang), Lines: lines, Columns: true}
		var rows []string
		for _, r := range page.Rows(68, math.MaxInt) {
			rows = append(rows, said(r))
		}
		all := strings.Join(rows, "\n")
		for _, key := range []string{"Enter", "Ctrl+Q", "Ctrl+R", "Shift+Enter", "Ctrl+J", "Alt+Enter", `\`, "/", "@", "↑↓", "Tab",
			"Esc", "Ctrl+C", "Ctrl+Z", "End", "Ctrl+V", "Ctrl+O", "Ctrl+T", "Ctrl+F", "Ctrl+S",
			"/model", "/effort", "/login", "/sessions", "/memory", "/rename", "/compact", "/copy", "/update", "/exit", "/help",
			"--model", "--effort", "--lang", "--no-ask", "--continue", "--resume"} {
			if !strings.Contains(all, key) {
				t.Errorf("%s: %q is not said:\n%s", lang, key, all)
			}
		}
		column, pairs := 0, 0
		for _, l := range lines {
			key, does, found := strings.Cut(l, "\t")
			if !found {
				continue
			}
			pairs++
			first := strings.Fields(does)[0]
			for i, r := range rows {
				if !strings.HasPrefix(strings.TrimLeft(r, " "), key+"  ") || !strings.Contains(r, "  "+first) {
					continue
				}
				at := Width(r[:strings.Index(r, "  "+first)+2])
				if column == 0 {
					column = at
				}
				if at != column {
					t.Errorf("%s: %q starts at %d, not %d: %q", lang, first, at, column, rows[i])
				}
				break
			}
		}
		if pairs < 35 || column == 0 {
			t.Errorf("%s: %d rows of two columns, at %d", lang, pairs, column)
		}
		for i, r := range rows {
			if i > 0 && r != "" && !strings.HasPrefix(r, " ") && rows[i-1] != "" {
				t.Errorf("%s: no empty row before %q", lang, r)
			}
		}
		for _, width := range []int{50, 34, 24} {
			var narrow []string
			for _, r := range page.Rows(width, math.MaxInt) {
				if Width(said(r)) > width {
					t.Errorf("%s at %d: too wide: %q", lang, width, said(r))
				}
				narrow = append(narrow, strings.Fields(said(r))...)
			}
			have := map[string]bool{}
			for _, w := range narrow {
				have[w] = true
			}
			for _, w := range strings.Fields(strings.Join(lines, " ")) {
				if !have[w] && Width(w) < width-helpIndent {
					t.Errorf("%s at %d: %q is cut", lang, width, w)
				}
			}
		}
	}
}

// TestHelpGroups: the commands come first, each key is said once in its group and
// the keys take what the longest one needs, up to a top.
func TestHelpGroups(t *testing.T) {
	for lang, titles := range map[string][]string{
		"es": {"Comandos", "Escribir", "Mientras trabaja", "Recorrer la charla", "Copiar y pegar", "Al abrir"},
		"en": {"Commands", "Typing", "While it works", "Scrolling the chat", "Copy and paste", "To open"},
	} {
		lines := strings.Split(words.New(lang).Say("shell.help"), "\n")
		var groups []string
		seen := map[string]bool{}
		for _, l := range lines {
			key, _, found := strings.Cut(l, "\t")
			switch {
			case !found && !strings.HasPrefix(l, " "):
				groups = append(groups, l)
				clear(seen)
			case found && seen[key]:
				t.Errorf("%s: %q is said twice in %q", lang, key, groups[len(groups)-1])
			}
			seen[key] = true
		}
		if strings.Join(groups, ",") != strings.Join(titles, ",") {
			t.Errorf("%s: groups %q", lang, groups)
		}
		for _, key := range []string{"Enter", "Esc", "↑↓"} {
			if n := strings.Count("\n"+strings.Join(lines, "\n"), "\n"+key+"\t"); n != 1 {
				t.Errorf("%s: %q has %d rows", lang, key, n)
			}
		}
	}

	// the column of the keys: the longest and 3 cells, up to its top
	at := func(lines []string, width int) int {
		page := &Page{Words: es, Lines: lines, Columns: true}
		for _, r := range page.Rows(width, math.MaxInt) {
			if s := said(r); strings.Contains(s, "hace") {
				return Width(s[:strings.Index(s, "hace")])
			}
		}
		return -1
	}
	if got := at([]string{"G", "Ctrl+Q\thace", "Ctrl+J, Ctrl+K\tx"}, 76); got != helpIndent+14+3 {
		t.Errorf("short keys: what they do starts at %d", got)
	}
	if got := at([]string{"G", "a\thace", strings.Repeat("larga ", 8) + "\tx"}, 76); got != helpIndent+helpKeyMost {
		t.Errorf("long keys: it starts at %d", got)
	}

	// the titles are in the gold of the sections, apart from the keys
	s := painted(t, View{Words: es, Project: "tienda", Chat: talked(36000), Pane: helpPage(), Width: 140, Height: 40})
	y := rowWith(s, 40, "│ Comandos")
	x := columnOf(s, y, "Comandos")
	if st := s.Cell(y, x).Style; st.Fg != canvas.Gold || !st.Bold {
		t.Errorf("the title is %+v", st)
	}
	if st := s.Cell(y+1, columnOf(s, y+1, "/model")).Style; st.Fg == canvas.Gold {
		t.Errorf("the key is %+v", st)
	}
}

// TestWindowBar: what is gone through has the bar of the conversation on the
// right side of its window, also without colors.
func TestWindowBar(t *testing.T) {
	// bar is what the right side of the frame that says title has
	bar := func(s *screen, height int, title string) (out string) {
		t.Helper()
		top := rowWith(s, height, "╭─ "+title)
		if top < 0 {
			t.Fatalf("no frame %q:\n%s", title, s.text())
		}
		_, after, _ := strings.Cut(s.Row(top), "╭─ "+title)
		before, _, _ := strings.Cut(after, "╮")
		x := columnOf(s, top, "╭─ "+title) + Width("╭─ "+title) + Width(before)
		for y := top + 1; y < height && s.Cell(y, x).Text != "╯"; y++ {
			out += s.Cell(y, x).Text
		}
		return out
	}
	many := func() *Menu {
		m := &Menu{Title: "Elegí"}
		for i := range 60 {
			m.Entries = append(m.Entries, MenuEntry{Text: fmt.Sprintf("modelo-%d", i)})
		}
		return m
	}
	full := remembering(false)
	for range 60 {
		full.Sections[MemoryRules] = append(full.Sections[MemoryRules], MemoryItem{Alias: "K9", Text: "otra"})
	}
	for _, noColor := range []bool{false, true} {
		paint := func(pane Pane, menu *Menu, talk chat.Chat) *screen {
			p := &Painter{Words: es, NoColor: noColor}
			s := newScreen(t, 140, 40)
			s.write(p.Paint(View{Words: es, Project: "tienda", Chat: talk, Pane: pane, Menu: menu, Width: 140, Height: 40}))
			return s
		}
		for _, talk := range []chat.Chat{talked(36000), {}} {
			page := helpPage()
			top := bar(paint(page, nil, talk), 40, "Ayuda")
			if !strings.HasPrefix(top, "┃") || !strings.HasSuffix(strings.TrimRight(top, " "), "│") {
				t.Errorf("help at the top: %q", top)
			}
			page.Scroll(1000)
			if end := bar(paint(page, nil, talk), 40, "Ayuda"); strings.HasPrefix(end, "┃") || !strings.Contains(end, "┃") {
				t.Errorf("help at the end: %q", end)
			}
			for title, got := range map[string]string{
				"memoria · tienda": bar(paint(full, nil, talk), 40, "memoria · tienda"),
				"Elegí":            bar(paint(nil, many(), talk), 40, "Elegí"),
			} {
				if !strings.Contains(got, "┃") {
					t.Errorf("%s: %q", title, got)
				}
			}
			short := &Page{Words: es, Title: "Ayuda", Lines: []string{"algo"}}
			if got := bar(paint(short, nil, talk), 40, "Ayuda"); strings.Contains(got, "┃") {
				t.Errorf("nothing to go through: %q", got)
			}
		}
	}
}
