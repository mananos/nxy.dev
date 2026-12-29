package render

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// TestLocatedStep: a search of places says what was searched, how many it found
// and the first ones in two columns; opened, all of them.
func TestLocatedStep(t *testing.T) {
	const width = 80
	began := time.Date(2026, 1, 2, 10, 42, 0, 0, time.Local)
	places := []chat.Place{
		{Path: "carrito/total.go", Line: 41, What: "func (c *Carrito) Total"},
		{Path: "carrito/envio.go", Line: 12, What: "func Envio"},
		{Path: "carrito/total_test.go", Line: 8, What: "TestTotal"},
		{Path: "carrito/a.go", Line: 1, What: "cuarto"},
		{Path: "carrito/b.go", Line: 2, What: "quinto"},
	}
	start := chat.Event{Type: chat.ToolStarted, ID: "t", Tool: "nxy_locate", Action: chat.ActionLocate,
		Input: json.RawMessage(`{"query":"dónde se calcula el total"}`)}
	ran := func(end chat.Event) chat.Chat {
		var c chat.Chat
		c.Apply(chat.Event{Type: chat.TurnStarted})
		c.ApplyAt(start, began)
		end.Type, end.ID = chat.ToolEnded, "t"
		c.ApplyAt(end, began.Add(100*time.Millisecond))
		c.Apply(chat.Event{Type: chat.TurnEnded, Result: chat.Done})
		return c
	}
	shown := func(w *words.Words, p *Painter, s *screen, c chat.Chat) string {
		t.Helper()
		s.write(p.Paint(View{Words: w, Chat: c, Width: width, Height: 500}))
		out, _, _ := strings.Cut(s.text(), "╭─ nxy")
		return out
	}

	for _, c := range []struct{ lang, head, going, counts, more, one, none string }{
		{"es", "Ubicó   dónde se calcula el total", "Ubicando  dónde se calcula el total", "5 lugares   0,1 s", "… 2 líneas más · Ctrl+O", "1 lugar ", "0 lugares"},
		{"en", "Located    dónde se calcula el total", "Locating   dónde se calcula el total", "5 places   0.1 s", "… 2 more lines · Ctrl+O", "1 place ", "0 places"},
	} {
		w := words.New(c.lang)
		p, s := &Painter{Words: w}, newScreen(t, width, 500)
		said := ran(chat.Event{Count: ptr(5), Places: places})
		folded := shown(w, p, s, said)
		mustContain(t, folded, c.head, c.counts, "carrito/total.go:41       func (c *Carrito) Total",
			"carrito/envio.go:12       func Envio", "carrito/total_test.go:8   TestTotal", c.more)
		if strings.Contains(folded, "cuarto") {
			t.Errorf("not folded:\n%s", folded)
		}
		if drawn := len(stepLines(scene{words: w, chat: said, live: len(said.Items)}, 0)); drawn != 5 || reckoned(said.Items[0], width, false, false) != drawn {
			t.Errorf("rows: %d drawn, %d reckoned", drawn, reckoned(said.Items[0], width, false, false))
		}
		p.ToggleLong()
		whole := shown(w, p, s, said)
		mustContain(t, whole, "cuarto", "carrito/b.go:2 ", "quinto")

		var going chat.Chat
		going.Apply(chat.Event{Type: chat.TurnStarted})
		going.ApplyAt(start, began)
		mustContain(t, shown(w, &Painter{Words: w}, newScreen(t, width, 500), going), c.going)

		mustContain(t, shown(w, &Painter{Words: w}, newScreen(t, width, 500), ran(chat.Event{Count: ptr(1), Places: places[:1]})), c.one)
		mustContain(t, shown(w, &Painter{Words: w}, newScreen(t, width, 500), ran(chat.Event{Count: ptr(0), Text: "nada que mostrar"})), c.none)
	}

	// one that could not says why
	mustContain(t, shown(es, &Painter{Words: es}, newScreen(t, width, 500), ran(chat.Event{Failed: true, Text: "No se pudo buscar"})),
		"falló", "No se pudo buscar")
}
