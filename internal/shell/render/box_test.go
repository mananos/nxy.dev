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
	mustContain(t, got, "Reintento 2: falló el proveedor\n  cuando termine: después\n  una pista\n╭─ nxy ─")

	// what waits for the person
	var q chat.Chat
	apply(&q, chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.Question, ID: "q",
		Question: &chat.Ask{Kind: chat.AskPermission, Title: "bash", Message: "rm x", Covers: chat.CoversCommand}})
	got = draw(View{Chat: q, Ask: &AskView{ID: "q"}})
	rule(got, " Te pide permiso")
	mustContain(t, got, "Correr un comando\n  $ rm x\n\n    1  Sí, esta vez")
	if strings.Contains(got, "Trabajando") || strings.Contains(got, " nxy ") {
		t.Errorf("it also says it works:\n%s", got)
	}
	mustContain(t, draw(View{Words: words.New("en"), Chat: q, Ask: &AskView{ID: "q"}}), " Asking permission ─", "Run a command")

	// the lists, each with its plate and its filter
	for kind, want := range map[MenuKind]string{MenuPlain: " nxy", MenuModel: " modelo", MenuSessions: " charlas", MenuLogin: " entrar"} {
		got = draw(View{Menu: &Menu{Kind: kind, Title: "Elegí", Filter: "me", Entries: []MenuEntry{{Text: "media"}}}})
		rule(got, want+"  Elegí: me")
		listed := "─╮\n › media\n╰─"
		if kind == MenuModel { // further from the side, and with air around
			listed = "─╮\n\n  › media\n\n╰─"
		}
		mustContain(t, got, listed, "─╯\n  Escribí para filtrar")
	}

	// the cursor of a list goes after the filter
	s := newScreen(t, 60, 20)
	s.write((&Painter{Words: es}).Paint(View{Words: es, Width: 60, Height: 20,
		Menu: &Menu{Kind: MenuModel, Title: "Elegí el modelo", Filter: "me"}}))
	if row, col := s.Cursor(); col != Width(" modelo  Elegí el modelo: me")+4 || !strings.Contains(s.Row(row), "╭─ modelo ") {
		t.Errorf("cursor at %q col %d", s.Row(row), col)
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
	got := draw(60)
	mustContain(t, got, "› uno  en uso", "off  [low]  high", "las teclas")
	if strings.Contains(got, "max") {
		t.Errorf("levels of a model not marked:\n%s", got)
	}
	// what does not fit beside goes below, and then only the one marked
	mustContain(t, draw(34), "› uno  en uso\n", "[low]")
	mustContain(t, draw(18), "[low]")
}
