package render

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// TestTrimmedStep: a command the model did not read whole says how much it read,
// shows the lines that tell the most and, opened, all of them.
func TestTrimmedStep(t *testing.T) {
	const width = 80
	began := time.Date(2026, 1, 2, 10, 42, 0, 0, time.Local)
	var all []string
	for i := range 412 {
		all = append(all, fmt.Sprintf("sal-%03d", i+1))
	}
	ran := func(failed bool, o *chat.Output) chat.Chat {
		var c chat.Chat
		c.Apply(chat.Event{Type: chat.TurnStarted})
		c.ApplyAt(chat.Event{Type: chat.ToolStarted, ID: "t", Tool: "bash", Action: chat.ActionRun,
			Input: json.RawMessage(`{"command":"go test ./..."}`)}, began)
		c.ApplyAt(chat.Event{Type: chat.ToolEnded, ID: "t", Failed: failed, Text: strings.Join(all, "\n"), Output: o},
			began.Add(6*time.Second))
		c.Apply(chat.Event{Type: chat.TurnEnded, Result: chat.Done})
		return c
	}
	trimmed := &chat.Output{Total: 412, Read: 9, Shown: []string{"ok   tienda/carrito   0,9 s"}}
	shown := func(w *words.Words, p *Painter, s *screen, c chat.Chat) string {
		t.Helper()
		s.write(p.Paint(View{Words: w, Chat: c, Width: width, Height: 500}))
		out, _, _ := strings.Cut(s.text(), "╭─ nxy")
		return out
	}
	lacks := func(got string, not ...string) {
		t.Helper()
		for _, n := range not {
			if strings.Contains(got, n) {
				t.Errorf("not to be seen %q in:\n%s", n, got)
			}
		}
	}

	for _, c := range []struct {
		lang, counts, more string
	}{
		{"es", "412 líneas, leyó 9   6,0 s", "… 403 líneas más · Ctrl+O"},
		{"en", "412 lines, read 9   6.0 s", "… 403 more lines · Ctrl+O"},
	} {
		for _, failed := range []bool{false, true} {
			w := words.New(c.lang)
			p, s := &Painter{Words: w}, newScreen(t, width, 500)
			said := ran(failed, trimmed)
			folded := shown(w, p, s, said)
			mustContain(t, folded, c.counts, "ok   tienda/carrito   0,9 s", c.more)
			lacks(folded, "sal-001", "sal-412")
			p.ToggleLong()
			whole := shown(w, p, s, said)
			mustContain(t, whole, c.counts, "sal-001", "sal-200", "sal-412")
			lacks(whole, "tienda/carrito", "Ctrl+O")
		}
	}

	// one that was not trimmed is told as ever
	got := shown(es, &Painter{Words: es}, newScreen(t, width, 500), ran(false, nil))
	mustContain(t, got, "sal-412", "… 409 líneas antes · Ctrl+O")
	lacks(got, "leyó")

	// its height, before it is cut in rows, is that of the rows that are shown
	said := ran(false, &chat.Output{Total: 412, Read: 9, Shown: []string{"a", "b", "c"}})
	it := said.Items[0]
	if drawn := len(stepLines(scene{words: es, chat: said, live: len(said.Items)}, 0)); drawn != 5 || reckoned(it, width, false, false) != drawn {
		t.Errorf("rows: %d drawn, %d reckoned", drawn, reckoned(it, width, false, false))
	}
}
