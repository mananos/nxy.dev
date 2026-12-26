package render

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/brand"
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
	mustContain(t, s.text(), "casa · grande · effort medium · contexto 36k/200k (18%) · gasto $0.50")
	if strings.Contains(s.text(), "├") || strings.Contains(s.text(), "quedan") {
		t.Errorf("a panel at 119 cells:\n%s", s.text())
	}
	s, _ = drawn(t, at(20, 5))
	if got := s.text(); !strings.Contains(got, ">") || strings.Contains(got, "├") {
		t.Errorf("20x5:\n%s", got)
	}

	// the dog goes first, and then the panel
	for _, c := range []struct {
		width, height int
		panel, dog    bool
	}{{150, 44, true, true}, {130, 30, true, false}, {120, 30, true, false}, {119, 44, false, false}, {20, 5, false, false}} {
		got := columns(c.width, c.height)
		if (got.panel > 0) != c.panel || got.dog != c.dog || got.left+got.main+got.panel > c.width {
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
	v := at(150, 44)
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
	if got := s.Row(1); !strings.HasPrefix(got, "   tienda  ·  fix/envio") {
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
	if got := s.Row(1); strings.TrimSpace(got) != "tienda" {
		t.Errorf("without git: %q", got)
	}

	// it says that permissions are not asked for, once, also when it is narrow
	for _, width := range []int{150, 80, 30} {
		s, _ = drawn(t, View{Project: "un-proyecto-de-nombre-largo", Branch: "una/rama-larga", NoAsk: true, Width: width, Height: 30, Chat: chat.Chat{Items: underway}})
		if n := strings.Count(s.text(), "no pide permisos"); n != 1 || !strings.Contains(s.Row(1), "no pide permisos") {
			t.Errorf("%d: said %d times:\n%s", width, n, s.text())
		}
	}
	// with no room for the header, the line under the box says it
	s, _ = drawn(t, View{Project: "tienda", NoAsk: true, Width: 40, Height: 8})
	mustContain(t, s.text(), "no pide permisos")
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
		{limited, 80, []string{"grande  medium   18%   gasto $0.50   faltan 148k para resumir"}, []string{"de contexto"}},
		{talked(36000), 80, []string{"18%   gasto $0.50   quedan 164k de contexto"}, []string{"resumir"}},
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
	s, _ = drawn(t, View{Project: "tienda", NoAsk: true, Trial: "3.1.0-beta.1", Chat: limited, Width: 36, Height: 24})
	if got := s.text(); strings.Contains(got, "grande") || strings.Count(got, "gasto $0.50") != 1 {
		t.Errorf("the spend is lost:\n%s", got)
	}
}

func TestLeash(t *testing.T) {
	const width, height = 150, 44
	col := columns(width, height).left + columns(width, height).main + panelGap
	// check follows the leash down to the plate of the box
	check := func(v View) {
		t.Helper()
		const down, section, turn, rule = "│", "├", "╯", "─"
		v.Title, v.Width, v.Height = "Total del carrito", width, height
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
		for y := len(brand.Panel()) + 1; y < plate; y++ { // it starts under the dog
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
	mustContain(t, s.text(), " modelo  Elegí:", "┬────╯")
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
			for _, noAsk := range []bool{false, true} {
				for _, noColor := range []bool{false, true} {
					v := View{Words: es, Trial: trial, Project: project, Branch: "una/rama-larga", NoAsk: noAsk,
						Chat: talked(36000), Width: size[0], Height: size[1]}
					s := newScreen(t, v.Width, v.Height)
					s.write((&Painter{Words: es, NoColor: noColor}).Paint(v))
					if got := s.text(); strings.Count(got, said) != 1 || noAsk && !strings.Contains(got, "no pide permisos") {
						t.Errorf("%v project=%q noAsk=%v noColor=%v:\n%s", size, project, noAsk, noColor, got)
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
