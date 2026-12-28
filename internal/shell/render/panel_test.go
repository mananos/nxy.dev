package render

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// talked is a conversation with all the panel tells of.
func talked(used int) chat.Chat {
	began := time.Date(2026, 12, 24, 10, 31, 0, 0, time.Local)
	c := chat.Chat{Model: "casa/grande", Effort: "medium",
		Context: &chat.ContextUse{Used: ptr(used), Window: ptr(200000)},
		Usage:   chat.Spend{Cost: ptr(0.5)}}
	c.ApplyAt(chat.Event{Type: chat.TurnStarted}, began)
	c.ApplyAt(chat.Event{Type: chat.User, Text: strings.Repeat("x", 400)}, began)
	c.ApplyAt(chat.Event{Type: chat.TurnEnded, Result: chat.Done}, began.Add(time.Minute))
	return c
}

// drawn is the screen that shows v, 150 by 44 if it says no size.
func drawn(t *testing.T, v View) (*screen, string) {
	t.Helper()
	if v.Words == nil {
		v.Words = es
	}
	if v.Width == 0 {
		v.Width, v.Height = 150, 44
	}
	s := newScreen(t, v.Width, v.Height)
	raw := (&Painter{Words: v.Words, NoColor: v.Words == nil}).Paint(v)
	s.write(raw)
	return s, raw
}

// cell is what is on a cell of a row whose characters take one cell each.
func cell(row string, col int) string {
	if r := []rune(row); col < len(r) {
		return string(r[col])
	}
	return " "
}

const warningColor = "38;2;255;159;67"

// TestPanelSince: the time comes from the first item that has one, also after
// notices without it.
func TestPanelSince(t *testing.T) {
	began := time.Date(2026, 12, 24, 10, 31, 0, 0, time.Local)
	notice := chat.Event{Type: chat.Notice, Text: "aviso"}
	later := chat.Event{Type: chat.User, Text: "hola"}
	for _, c := range []struct {
		name    string
		untimed int
		timed   bool
		now     time.Time
		said    string
	}{
		{"a notice first", 1, true, began, "desde las 10:31"},
		{"two notices", 2, true, began, "desde las 10:31"},
		{"none with a time", 2, false, began, ""},
		{"another day", 1, true, began.AddDate(0, 0, 2), "desde el 2026-12-24"},
	} {
		var talk chat.Chat
		for range c.untimed {
			talk.Apply(notice)
		}
		if c.timed {
			talk.ApplyAt(later, began)
			talk.ApplyAt(later, began.Add(time.Hour))
		}
		if got := sinceWords(View{Words: es, Now: c.now}, talk.Items); got != c.said {
			t.Errorf("%s: said %q, want %q", c.name, got, c.said)
		}
	}
}

func TestPanel(t *testing.T) {
	at := func(width, height int) View {
		return View{Chat: talked(36000), Title: "Total del carrito", Width: width, Height: height}
	}

	// every section, beside the conversation, at each size it fits in
	for _, size := range [][2]int{{150, 44}, {130, 30}, {120, 30}} {
		s, raw := drawn(t, at(size[0], size[1]))
		got := s.text()
		mustContain(t, got, "├─ grande  ", "medium", "/model", "casa   gasto $0.50", "├─ Total del carrito  ", " 18%", "━━",
			"desde las 10:31", "quedan 164k de contexto")
		for _, not := range []string{"sin informar", "casa · grande", "contexto 36k"} {
			if strings.Contains(got, not) {
				t.Errorf("%v: %q is there:\n%s", size, not, got)
			}
		}
		if strings.Contains(raw, warningColor) {
			t.Errorf("%v: orange below 75%%", size)
		}
		main := columns(size[0], size[1]).left + columns(size[0], size[1]).main
		for y := range size[1] {
			if r := []rune(s.Row(y)); len(r) > main && strings.Contains(string(r[main:]), "xxx") {
				t.Errorf("%v: the conversation is over the panel: %q", size, s.Row(y))
			}
		}
	}

	// too narrow for it: the line under the box says it
	s, _ := drawn(t, at(119, 30))
	mustContain(t, s.text(), "casa · grande · esfuerzo medium · contexto 36k/200k (18%) · gasto $0.50")
	if strings.Contains(s.text(), "├") || strings.Contains(s.text(), "quedan") {
		t.Errorf("a panel at 119 cells:\n%s", s.text())
	}
	s, _ = drawn(t, at(20, 5))
	if got := s.text(); !strings.Contains(got, ">") || strings.Contains(got, "├") {
		t.Errorf("20x5:\n%s", got)
	}

	// a narrow screen has no panel
	for _, c := range []struct {
		width, height int
		panel         bool
	}{{150, 44, true}, {130, 30, true}, {120, 30, true}, {119, 44, false}, {20, 5, false}} {
		got := columns(c.width, c.height)
		if (got.panel > 0) != c.panel || got.left+got.main+got.panel > c.width {
			t.Errorf("%dx%d: %+v", c.width, c.height, got)
		}
	}

	// the same painter through every size leaves nothing behind
	p := &Painter{Words: es}
	for _, size := range [][2]int{{150, 44}, {20, 5}, {120, 30}, {150, 44}} {
		v := at(size[0], size[1])
		v.Words = es
		s := newScreen(t, size[0], size[1])
		s.write(p.Paint(v))
		fresh, _ := drawn(t, v)
		if s.text() != fresh.text() {
			t.Errorf("%v:\n%s\nwant:\n%s", size, s.text(), fresh.text())
		}
	}

	// almost full: orange
	s, raw := drawn(t, View{Chat: talked(151000), Title: "t"})
	mustContain(t, s.text(), " 75%", "quedan 49k de contexto")
	if !strings.Contains(raw, warningColor) {
		t.Errorf("not orange at 75%%: %q", raw)
	}
	s, _ = drawn(t, View{Chat: talked(230000), Title: strings.Repeat("largo ", 20)})
	mustContain(t, s.text(), "…  115%", "quedan 0 de contexto")

	// a section without data does not show, nor does the panel with none
	s, _ = drawn(t, View{})
	if got := s.text(); strings.ContainsAny(got, "├┬") || strings.Contains(got, "/model") {
		t.Errorf("an empty panel:\n%s", got)
	}
	s, _ = drawn(t, View{Chat: chat.Chat{Model: "casa/grande", Items: underway}})
	mustContain(t, s.text(), "├─ grande", "casa")
	for _, not := range []string{"desde", "%", "gasto", "contexto"} {
		if strings.Contains(s.text(), not) {
			t.Errorf("only the model, and %q:\n%s", not, s.text())
		}
	}
	s, _ = drawn(t, View{Chat: chat.Chat{Items: underway}, Title: "Sólo el título"})
	mustContain(t, s.text(), "├─ Sólo el título")
	if strings.Contains(s.text(), "%") || strings.Contains(s.text(), "/model") {
		t.Errorf("only the title:\n%s", s.text())
	}
	s, _ = drawn(t, View{Chat: chat.Chat{Items: underway, Context: &chat.ContextUse{Window: ptr(200000)}}})
	mustContain(t, s.text(), "contexto máx. 200k")

	// a part of the spend was not reported
	partial := talked(36000)
	partial.Usage.Partial = true
	s, _ = drawn(t, View{Chat: partial})
	mustContain(t, s.text(), "casa   gasto al menos $0.50")

	// another day, and another language
	s, _ = drawn(t, View{Words: words.New("en"), Chat: talked(36000), Title: "t", Now: time.Date(2026, 12, 26, 9, 0, 0, 0, time.Local)})
	mustContain(t, s.text(), "since 2026-12-24", "164k context left")

	// another view takes the place of the conversation, not of the panel
	v := at(150, 70) // its window, in the middle, is under the sections
	v.Pane = &Page{Words: es, Title: "Otra vista", Lines: []string{"algo"}}
	s, _ = drawn(t, v)
	mustContain(t, s.text(), "Otra vista", "├─ Total del carrito")

	// nothing of someone else gives the terminal an order
	s, _ = drawn(t, View{Chat: chat.Chat{Items: underway, Model: "a\x1b[2J/b\x1b]0;x\a", Effort: "\x1b[31m"}, Title: "\x1b[2Jt\nu"})
	mustContain(t, s.text(), "├─ t u")

	// with what the engine says, how much is left until it sums up
	limited := func(used int) chat.Chat {
		c := talked(used)
		c.Context.Limit = ptr(183616)
		return c
	}
	for said, v := range map[string]View{
		"faltan 148k para resumir": {Chat: limited(36000), Title: "t"},
		"148k left until summary":  {Words: words.New("en"), Chat: limited(36000), Title: "t"},
		"faltan 0 para resumir":    {Chat: limited(190000), Title: "t"},
		// under 100k with a decimal, as each language writes it
		"faltan 83,6k para resumir": {Chat: limited(100000), Title: "t"},
		"83.6k left until summary":  {Words: words.New("en"), Chat: limited(100000), Title: "t"},
	} {
		s, _ = drawn(t, v)
		mustContain(t, s.text(), said)
		if strings.Contains(s.text(), "de contexto") || strings.Contains(s.text(), "context left") {
			t.Errorf("both are said:\n%s", s.text())
		}
	}
}

func TestHeader(t *testing.T) {
	v := View{Project: "tienda", Branch: "fix/envio", Chat: talked(36000)}
	s, _ := drawn(t, v)
	if got := s.Row(1); !strings.HasPrefix(got, "   > NXY_    tienda  ·  fix/envio") {
		t.Errorf("header: %q", got)
	}
	if got := []rune(s.Row(2))[:columns(150, 44).left+columns(150, 44).main]; strings.TrimSpace(string(got)) != "" {
		t.Errorf("no room under the header: %q", got)
	}

	// it stays however long the conversation is
	long := talked(36000)
	for i := range 40 {
		apply(&long, chat.Event{Type: chat.Notice, Text: fmt.Sprintf("aviso %d", i)})
	}
	s, _ = drawn(t, View{Project: "tienda", Branch: "fix/envio", Chat: long, Width: 80, Height: 20})
	mustContain(t, s.Row(1), "tienda", "fix/envio")
	mustContain(t, s.text(), "aviso 39")

	// without git, only the project
	s, _ = drawn(t, View{Project: "tienda", Chat: chat.Chat{Items: underway}})
	if got := s.Row(1); strings.TrimSpace(got) != "> NXY_    tienda" {
		t.Errorf("without git: %q", got)
	}

	// it says that permissions are not asked for, once, also when it is narrow
	for _, width := range []int{150, 80, 30} {
		s, _ = drawn(t, View{Project: "un-proyecto-de-nombre-largo", Branch: "una/rama-larga", Mode: chat.ModeYolo, Width: width, Height: 30, Chat: chat.Chat{Items: underway}})
		if n := strings.Count(s.text(), "modo Yolo"); n != 1 || !strings.Contains(s.Row(1), "modo Yolo") {
			t.Errorf("%d: said %d times:\n%s", width, n, s.text())
		}
	}
	// with no room for the header, the line under the box says it
	s, _ = drawn(t, View{Project: "tienda", Mode: chat.ModeYolo, Width: 40, Height: 8})
	mustContain(t, s.text(), "modo Yolo")
	if strings.Contains(s.text(), "tienda") {
		t.Errorf("a header on 8 rows:\n%s", s.text())
	}

	s, _ = drawn(t, View{Words: words.New("en"), Project: "shop", Branch: "a\x1b[2Jb", Chat: chat.Chat{Items: underway}})
	mustContain(t, s.Row(1), "shop", "ab")

	// without the panel: the percentage, the spend and what is left, as far as
	// they fit and in that order; the spend takes no row of its own
	limited := talked(36000)
	limited.Context.Limit = ptr(183616)
	for _, c := range []struct {
		chat  chat.Chat
		width int
		said  []string
		not   []string
	}{
		{limited, 90, []string{"grande  medium   18%   gasto $0.50   faltan 148k para resumir"}, []string{"de contexto"}},
		{talked(36000), 90, []string{"18%   gasto $0.50   quedan 164k de contexto"}, []string{"resumir"}},
		{limited, 60, []string{"18%   gasto $0.50"}, []string{"resumir"}},
		{limited, 38, []string{"grande  medium   18%"}, []string{"gasto", "resumir"}},
	} {
		s, _ = drawn(t, View{Project: "tienda", Chat: c.chat, Width: c.width, Height: 24})
		mustContain(t, s.Row(1), append([]string{"tienda"}, c.said...)...)
		for _, not := range c.not {
			if strings.Contains(s.text(), not) {
				t.Errorf("%d: %q is there:\n%s", c.width, not, s.text())
			}
		}
		if n := strings.Count(s.text(), "gasto"); n > 1 {
			t.Errorf("%d: the spend %d times:\n%s", c.width, n, s.text())
		}
	}
	// a header with no place for who answers leaves the spend under the box
	s, _ = drawn(t, View{Project: "tienda", Mode: chat.ModeYolo, Trial: "3.1.0-beta.1", Chat: limited, Width: 23, Height: 24})
	if got := s.text(); strings.Contains(got, "grande") || strings.Count(got, "gasto $0.50") != 1 {
		t.Errorf("the spend is lost:\n%s", got)
	}
}

// TestHeaderMark: the header starts with the mark and, as it narrows, gives up
// what matters least first; the project is cut at the end and the warnings stay.
func TestHeaderMark(t *testing.T) {
	limited := talked(36000)
	limited.Context.Limit = ptr(183616)
	said := func(r row) string {
		var out strings.Builder
		for _, c := range r {
			out.WriteString(c.Text)
		}
		return strings.TrimRight(out.String(), " ")
	}
	// between is left and right at the two ends of width cells
	between := func(left, right string, width int) string {
		if right == "" {
			return left
		}
		return left + strings.Repeat(" ", width-Width(left)-Width(right)) + right
	}
	const (
		full   = "> NXY_    tienda  ·  fix/envio"
		bare   = "tienda  ·  fix/envio"
		all    = "grande  medium   18%   gasto $0.50   faltan 148k para resumir"
		spent  = "grande  medium   18%   gasto $0.50"
		effort = "grande  medium   18%"
		share  = "grande   18%"
	)
	view := func(width int) View {
		return View{Words: es, Project: "tienda", Branch: "fix/envio", Chat: limited, Width: width, Height: 24}
	}
	for _, c := range []struct {
		width       int
		left, right string
	}{
		{93, full, all},
		{92, full, spent},
		{66, full, spent},
		{65, full, effort},
		{52, full, effort},
		{51, full, share},
		{44, full, share},
		{43, full, "grande"},
		{38, full, "grande"},
		{37, bare, "grande"},
		{28, bare, "grande"},
		{27, "tienda", "grande"},
		{14, "tienda", "grande"},
		{13, "tienda", ""},
		{6, "tienda", ""},
		{4, "tie…", ""},
	} {
		rows, answers := header(view(c.width), false)
		if got, want := said(rows[0]), between(c.left, c.right, c.width); got != want {
			t.Errorf("%d: %q, want %q", c.width, got, want)
		}
		if answers != (c.right != "") {
			t.Errorf("%d: answers %v", c.width, answers)
		}
	}

	// with the panel, which says who answers, only where the person is
	for width, want := range map[int]string{100: full, 30: full, 29: bare, 20: bare, 19: "tienda", 4: "tie…"} {
		v := view(width)
		v.paneled = true
		if got := said(headerRows(v, false)[0]); got != want {
			t.Errorf("paneled %d: %q, want %q", width, got, want)
		}
	}

	// the warnings are not taken out
	yolo := es.Say("shell.footer.mode", "mode", "Yolo")
	trial := es.Say("shell.trial", "version", "3.1.0-beta.1")
	v := view(Width(yolo) + 8)
	v.Mode = chat.ModeYolo
	if got, want := said(headerRows(v, false)[0]), between("tienda", yolo, v.Width); got != want {
		t.Errorf("no ask: %q, want %q", got, want)
	}
	for _, paneled := range []bool{false, true} {
		v = view(Width(trial) + Width(yolo) + 3 + 8)
		v.Mode, v.Trial, v.paneled = chat.ModeYolo, "3.1.0-beta.1", paneled
		notices := trial + "   " + yolo
		if got, want := said(headerRows(v, false)[0]), between("tienda", notices, v.Width); got != want {
			t.Errorf("both warnings, paneled %v: %q, want %q", paneled, got, want)
		}
	}
	v = view(20)
	v.Mode, v.Trial = chat.ModeYolo, "3.1.0-beta.1"
	rows := headerRows(v, false)
	if !strings.Contains(said(rows[0]), yolo) || !strings.HasPrefix(trial, strings.TrimSuffix(said(rows[1]), "…")) {
		t.Errorf("narrow: %q and %q", said(rows[0]), said(rows[1]))
	}

	// the > and the _ are gold, and without colors the mark is read all the same
	s, _ := drawn(t, View{Project: "tienda", Branch: "fix/envio", Chat: limited})
	for col, glyph := range map[int]string{3: ">", 8: "_"} {
		if got := s.Cell(1, col); got.Text != glyph || got.Style.Fg != canvas.Gold {
			t.Errorf("column %d: %q in %v", col, got.Text, got.Style.Fg)
		}
	}
	if got := said(headerRows(view(93), true)[0]); !strings.HasPrefix(got, full) {
		t.Errorf("without colors: %q", got)
	}
}

func TestLeash(t *testing.T) {
	const width, height = 150, 44
	col := columns(width, height).left + columns(width, height).main + panelGap
	// check follows the leash down to the plate of the box
	check := func(v View) {
		t.Helper()
		const down, section, turn, rule = "│", "├", "╯", "─"
		v.Words, v.Title, v.Width, v.Height = es, "Total del carrito", width, height
		s, _ := drawn(t, v)
		plate := -1
		for y := range height {
			if cell(s.Row(y), col) == turn {
				plate = y
				break
			}
		}
		if plate < 0 {
			t.Fatalf("the leash does not turn into the box:\n%s", s.text())
		}
		sections := 0
		// it starts under the dog that fits, which is inside the margin
		_, edge := margins(width, height)
		which := panelDog(v, plate-edge)
		if which < 0 {
			t.Fatalf("no dog fits:\n%s", s.text())
		}
		under := edge + len(Dogs(false)[which])
		for y := range under {
			if got := cell(s.Row(y), col); got == down || got == section {
				t.Errorf("the leash crosses the dog on row %d:\n%s", y, s.text())
			}
		}
		for y := under; y < plate; y++ {
			switch got := cell(s.Row(y), col); got {
			case section:
				sections++
			case down:
			default:
				t.Errorf("row %d of the leash is %q:\n%s", y, got, s.text())
			}
		}
		if sections != 2 {
			t.Errorf("%d sections hang from it:\n%s", sections, s.text())
		}
		row := s.Row(plate)
		if !strings.Contains(row, "╭─ nxy ") && !strings.Contains(row, "╭─ Te pide permiso ") {
			t.Errorf("it ends out of the plate of the box: %q", row)
		}
		if got := []rune(row); string(got[col-4:col+1]) != strings.Repeat(rule, 4)+turn {
			t.Errorf("the leash does not reach the box: %q", row)
		}
		for y := plate + 1; y < height; y++ {
			if got := cell(s.Row(y), col); got != " " {
				t.Errorf("row %d, under the box: %q", y, got)
			}
		}
	}

	check(View{Chat: talked(36000)})

	working := talked(36000)
	apply(&working, chat.Event{Type: chat.TurnStarted})
	check(View{Chat: working})

	asking := talked(36000)
	apply(&asking, chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.Question, ID: "q",
		Question: &chat.Ask{Kind: chat.AskPermission, Title: "bash", Message: "rm x", Covers: chat.CoversCommand,
			Placeholder: "", Options: nil}})
	check(View{Chat: asking, Ask: &AskView{ID: "q"}})

	// a tool running, and a list in place of the box
	apply(&working, chat.Event{Type: chat.ToolStarted, ID: "t", Tool: "bash", Action: chat.ActionRun,
		Input: json.RawMessage(`{"command":"go test"}`)})
	check(View{Chat: working})

	v := View{Words: es, Chat: talked(36000), Title: "t", Width: width, Height: height,
		Menu: &Menu{Kind: MenuModel, Title: "Elegí", Entries: []MenuEntry{{Text: "uno"}}}}
	s, _ := drawn(t, v)
	mustContain(t, s.text(), "╭─ Elegí ", "╭─ nxy ", "┬────╯") // behind the window
}

// TestTrial: a version of trial is on the screen at every size, with or without
// header and color.
func TestTrial(t *testing.T) {
	const trial = "3.1.0-beta.1"
	said := es.Say("shell.trial", "version", trial)
	if !strings.Contains(said, trial) {
		t.Fatalf("said %q", said)
	}
	for _, size := range [][2]int{{150, 44}, {80, 30}, {30, 30}, {40, 8}, {24, 5}} {
		for _, project := range []string{"", "un-proyecto-de-nombre-largo"} {
			for _, mode := range []chat.Mode{"", chat.ModeYolo} {
				for _, noColor := range []bool{false, true} {
					v := View{Words: es, Trial: trial, Project: project, Branch: "una/rama-larga", Mode: mode,
						Chat: talked(36000), Width: size[0], Height: size[1]}
					s := newScreen(t, v.Width, v.Height)
					s.write((&Painter{Words: es, NoColor: noColor}).Paint(v))
					if got := s.text(); strings.Count(got, said) != 1 || mode != "" && !strings.Contains(got, "modo Yolo") {
						t.Errorf("%v project=%q mode=%v noColor=%v:\n%s", size, project, mode, noColor, got)
					}
				}
			}
		}
	}
	s, _ := drawn(t, View{Project: "tienda", Chat: talked(36000)})
	if got := s.text(); strings.Contains(got, strings.TrimSuffix(es.Say("shell.trial", "version", ""), " ")) {
		t.Errorf("a stable one:\n%s", got)
	}
}
