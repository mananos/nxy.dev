package render

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

func TestBoxPlate(t *testing.T) {
	began := time.Date(2026, 12, 24, 10, 42, 0, 0, time.Local)
	draw := func(v View) string {
		if v.Words == nil {
			v.Words = es
		}
		if v.Width == 0 {
			v.Width, v.Height = 60, 30
		}
		s := newScreen(t, v.Width, v.Height)
		s.write((&Painter{Words: v.Words}).Paint(v))
		return s.text()
	}
	rule := func(got, start string) {
		t.Helper()
		for _, r := range strings.Split(got, "\n") {
			if strings.HasPrefix(r, "╭─"+start+" ─") && strings.HasSuffix(r, "─╮") && Width(r) == 56 {
				return
			}
		}
		t.Errorf("no plate %q with its rule in:\n%s", start, got)
	}

	// writing: who the box is of, and the keys under it
	got := draw(View{Chat: chat.Chat{Items: underway}, Text: "hola", Cursor: 4})
	rule(got, " nxy  Listo")
	mustContain(t, got, "─╮\n  hola\n╰─", "─╯\n  Enter envía    /help comandos")

	// what it does now, and for how long
	var c chat.Chat
	c.ApplyAt(chat.Event{Type: chat.TurnStarted}, began)
	got = draw(View{Chat: c, Now: began.Add(14 * time.Second)})
	rule(got, " nxy  Trabajando…")
	mustContain(t, got, " 14 s ─╮")
	mustContain(t, got, "Enter decirle ahora  Ctrl+Q cuando termine  Esc frenar")
	c.ApplyAt(chat.Event{Type: chat.ToolStarted, ID: "t", Tool: "bash", Action: chat.ActionRun,
		Input: json.RawMessage(`{"command":"go test"}`)}, began.Add(10*time.Second))
	got = draw(View{Chat: c, Now: began.Add(16 * time.Second)})
	rule(got, " nxy  Corre go test")
	mustContain(t, got, " 6 s ─╮")

	// what goes on apart is above the box
	apply(&c, chat.Event{Type: chat.Retry, Retry: &chat.Attempt{Number: 2, Trouble: chat.TroubleServer}},
		chat.Event{Type: chat.Queue, Queue: &chat.Pending{FollowUp: []string{"después"}}})
	got = draw(View{Chat: c, Hint: "una pista"})
	rule(got, " nxy")
	mustContain(t, got, "Reintento 2: falló el proveedor\n  Esperan a que termine\n  │ después\n  una pista\n╭─ nxy ─")

	// what waits for the person
	var q chat.Chat
	apply(&q, chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.Question, ID: "q",
		Question: &chat.Ask{Kind: chat.AskPermission, Title: "bash", Message: "rm x", Covers: chat.CoversCommand}})
	got = draw(View{Chat: q, Ask: &AskView{ID: "q"}})
	rule(got, " Te pide permiso")
	mustContain(t, got, "Correr un comando\n  $ rm x\n\n    Sí, esta vez")
	if strings.Contains(got, "Trabajando") || strings.Contains(got, " nxy ") {
		t.Errorf("it also says it works:\n%s", got)
	}
	mustContain(t, draw(View{Words: words.New("en"), Chat: q, Ask: &AskView{ID: "q"}}), " Asking permission ─", "Run a command")

	// the lists have their title on the line; only those searched, a row for it
	for _, kind := range []MenuKind{MenuPlain, MenuModel, MenuSessions, MenuLogin} {
		got = draw(View{Menu: &Menu{Kind: kind, Title: "Elegí", Entries: []MenuEntry{{Text: "media"}}}})
		rule(got, " Elegí")
		listed := "─╮\n › media\n╰─"
		if kind == MenuModel { // further from the side, and with air around
			listed = "─╮\n\n  › media\n\n╰─"
		}
		mustContain(t, got, listed, "─╯\n  ↑↓ elegir    Enter confirmar    Esc cerrar")
		if strings.Contains(got, "Buscar") {
			t.Errorf("a search where there is none:\n%s", got)
		}
		got = draw(View{Menu: &Menu{Kind: kind, Title: "Elegí", Search: "su nombre", Filter: "me",
			Entries: []MenuEntry{{Text: "media"}}}})
		rule(got, " Elegí")
		mustContain(t, got, "Buscar  me\n")
	}

	// the cursor of a search goes after what was written, or before its hint
	for _, c := range []struct{ filter, said string }{{"me", "Buscar  me"}, {"", "Buscar  nombre"}} {
		s := newScreen(t, 60, 20)
		s.write((&Painter{Words: es}).Paint(View{Words: es, Width: 60, Height: 20,
			Menu: &Menu{Kind: MenuModel, Title: "Elegí el modelo", Search: "nombre", Filter: c.filter}}))
		row, col := s.Cursor()
		before, _, _ := strings.Cut(s.Row(row), "Buscar")
		if col != Width(before+"Buscar  "+c.filter) || !strings.Contains(s.Row(row), c.said) {
			t.Errorf("cursor at %q col %d", s.Row(row), col)
		}
	}
}

func TestRenderMenuLevels(t *testing.T) {
	menu := Menu{Kind: MenuModel, Title: "Elegí", Note: "en uso", Help: "las teclas", Entries: []MenuEntry{
		{Text: "uno", Current: true, Levels: []string{"off", "low", "high"}, Level: 1},
		{Text: "dos", Levels: []string{"off", "max"}, Level: -1},
	}}
	draw := func(width int) string {
		s := newScreen(t, width, 30)
		s.write((&Painter{Words: es, NoColor: true}).Paint(View{Words: es, Menu: &menu, Width: width, Height: 30}))
		return s.text()
	}
	// in columns: the name, the one in use and the level, that of the chosen one
	// between the marks of the keys that change it
	got := draw(60)
	mustContain(t, got, "› uno", "✓ en uso", "‹ low ›", "las teclas")
	if strings.Contains(got, "high") || strings.Contains(got, "max") {
		t.Errorf("levels not marked:\n%s", got)
	}
	menu.Entries[1].Level = 1
	levels := func(got string) (chosen, other int) {
		for _, r := range strings.Split(got, "\n") {
			if i := strings.Index(r, "‹ low ›"); i >= 0 {
				chosen = Width(r[:i])
			}
			if i := strings.Index(r, "max"); i >= 0 {
				other = Width(r[:i])
			}
		}
		return chosen, other
	}
	if chosen, other := levels(draw(60)); chosen == 0 || chosen != other {
		t.Errorf("the levels are not in a column, at %d and %d:\n%s", chosen, other, draw(60))
	}
	// in a narrow window the levels of the others give way, and that of the
	// chosen one goes below if need be
	got = draw(22)
	mustContain(t, got, "› uno  ✓ en uso\n", "‹ low ›")
	if strings.Contains(got, "max") {
		t.Errorf("the level of another does not give way:\n%s", got)
	}
}
