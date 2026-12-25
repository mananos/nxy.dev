package render

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

func TestFold(t *testing.T) {
	const width = 60
	began := time.Date(2026, 1, 2, 10, 42, 0, 0, time.Local)

	// call is a tool that ran and ended with end.
	call := func(c *chat.Chat, id string, action chat.Action, tool, input string, end chat.Event) {
		end.Type, end.ID = chat.ToolEnded, id
		apply(c, chat.Event{Type: chat.ToolStarted, ID: id, Tool: tool, Action: action, Input: json.RawMessage(input)}, end)
	}
	turn := func() chat.Chat {
		var c chat.Chat
		apply(&c, chat.Event{Type: chat.TurnStarted})
		return c
	}
	done := chat.Event{Type: chat.TurnEnded, Result: chat.Done}
	// numbered are n lines that are told apart.
	numbered := func(name string, n int) string {
		var out []string
		for i := range n {
			out = append(out, fmt.Sprintf("%s-%02d", name, i+1))
		}
		return strings.Join(out, "\n")
	}
	// shown paints c on s and returns the conversation that is seen.
	shown := func(s *screen, p *Painter, c chat.Chat) string {
		t.Helper()
		w, h := s.Size()
		s.write(p.Paint(View{Words: es, Chat: c, Width: w, Height: h}))
		out, _, _ := strings.Cut(s.text(), "╭─ nxy")
		return strings.Trim(out, "\n")
	}
	open := func() (*screen, *Painter) { return newScreen(t, width, 100), &Painter{Words: es} }
	lacks := func(got string, not ...string) {
		t.Helper()
		for _, n := range not {
			if strings.Contains(got, n) {
				t.Errorf("not to be seen %q in:\n%s", n, got)
			}
		}
	}

	t.Run("a command shows its end", func(t *testing.T) {
		c := turn()
		long := strings.Repeat("x", 80) + " fin"
		call(&c, "t", chat.ActionRun, "bash", `{"command":"go test"}`, chat.Event{Text: numbered("sal", 5) + "\n" + long})
		apply(&c, done)
		s, p := open()
		folded := shown(s, p, c)
		mustContain(t, folded, "… 3 líneas antes · Ctrl+O", "sal-04", "sal-05")
		lacks(folded, "sal-03", " fin")
		p.ToggleLong()
		whole := shown(s, p, c)
		mustContain(t, whole, "sal-01", "sal-05", " fin")
		lacks(whole, "antes")
		p.ToggleLong()
		if got := shown(s, p, c); got != folded {
			t.Errorf("not folded again:\n%s", got)
		}
	})

	t.Run("a search shows its start, and a read nothing", func(t *testing.T) {
		c := turn()
		call(&c, "1", chat.ActionSearch, "grep", `{"pattern":"x"}`, chat.Event{Count: ptr(5), Text: numbered("hay", 5)})
		call(&c, "2", chat.ActionRead, "read", `{"path":"a.go"}`, chat.Event{Text: "secreto"})
		apply(&c, done)
		s, p := open()
		got := shown(s, p, c)
		mustContain(t, got, "hay-01", "hay-03", "… 2 líneas más · Ctrl+O\n\n", "Miró")
		lacks(got, "hay-04", "secreto")
		p.ToggleLong()
		got = shown(s, p, c)
		mustContain(t, got, "hay-04", "hay-05")
		lacks(got, "líneas más", "secreto")
	})

	t.Run("a step that failed shows the end of its error", func(t *testing.T) {
		for _, action := range []chat.Action{chat.ActionRun, chat.ActionSearch, chat.ActionRead, chat.ActionEdit} {
			c := turn()
			call(&c, "t", action, "tool", `{"path":"a"}`, chat.Event{Failed: true, Text: numbered("err", 5)})
			apply(&c, done)
			s, p := open()
			got := shown(s, p, c)
			mustContain(t, got, "× falló", "… 2 líneas antes · Ctrl+O", "err-03", "err-05")
			lacks(got, "err-02")
			p.ToggleLong()
			mustContain(t, shown(s, p, c), "err-01", "err-05")
		}
	})

	edited := func() chat.Chat {
		c := turn()
		changes := []chat.Change{{Sign: chat.ChangeKept, Number: 1, Text: "contexto"}}
		for i := range 10 {
			changes = append(changes, chat.Change{Sign: chat.ChangeAdded, Number: i + 2, Text: fmt.Sprintf("linea-%02d", i+1)})
		}
		call(&c, "t", chat.ActionEdit, "edit", `{"path":"a.go"}`, chat.Event{Lines: &chat.Lines{Added: 10}, Changes: changes})
		return c
	}

	t.Run("an edit gets smaller when its turn ends", func(t *testing.T) {
		c := edited()
		s, p := open()
		mustContain(t, shown(s, p, c), "contexto", "linea-10")
		apply(&c, done)
		got := shown(s, p, c)
		mustContain(t, got, "Editó", "a.go", "+10 -0", "linea-01", "linea-03", "… 7 líneas cambiadas más · Ctrl+O")
		lacks(got, "contexto", "linea-04")
		p.ToggleLong()
		got = shown(s, p, c)
		mustContain(t, got, "contexto", "linea-10")
		lacks(got, "Ctrl+O")
		p.ToggleLong()
		lacks(shown(s, p, c), "linea-04")
	})

	t.Run("a single one left is shown in place of its notice", func(t *testing.T) {
		c := turn()
		call(&c, "1", chat.ActionRun, "bash", `{"command":"go test"}`, chat.Event{Text: numbered("sal", 4)})
		call(&c, "2", chat.ActionSearch, "grep", `{"pattern":"x"}`, chat.Event{Count: ptr(4), Text: numbered("hay", 4)})
		call(&c, "3", chat.ActionRun, "bash", `{"command":"go vet"}`, chat.Event{Failed: true, Text: numbered("err", 4)})
		var changes []chat.Change
		for i := range 4 {
			changes = append(changes, chat.Change{Sign: chat.ChangeAdded, Number: i + 1, Text: fmt.Sprintf("linea-%02d", i+1)})
		}
		call(&c, "4", chat.ActionEdit, "edit", `{"path":"a.go"}`, chat.Event{Lines: &chat.Lines{Added: 4}, Changes: changes})
		apply(&c, done)
		s, p := open()
		got := shown(s, p, c)
		mustContain(t, got, "sal-01", "sal-04", "hay-01", "hay-04", "err-01", "err-04", "linea-01", "linea-04")
		lacks(got, "Ctrl+O", "…")
	})

	// talk is a long conversation whose turn goes on, with the edit near its end.
	talk := func() chat.Chat {
		var c chat.Chat
		apply(&c, chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.Text, ID: "a", Text: numbered("antes", 40)})
		e := edited()
		c.Items = append(c.Items, e.Items...)
		apply(&c, chat.Event{Type: chat.Text, ID: "b", Text: "listo"})
		return c
	}

	t.Run("reading above, it waits for the end", func(t *testing.T) {
		c := talk()
		s, p := newScreen(t, width, 30), &Painter{Words: es}
		shown(s, p, c)
		p.Scroll(-3)
		above := shown(s, p, c)
		mustContain(t, above, "linea-07")
		first, _, _ := strings.Cut(above, "\n")
		apply(&c, done)
		got := shown(s, p, c)
		mustContain(t, got, "linea-07")
		if now, _, _ := strings.Cut(got, "\n"); now != first {
			t.Errorf("it moved: %q and %q", first, now)
		}
		p.Bottom()
		got = shown(s, p, c)
		mustContain(t, got, "linea-03", "listo")
		lacks(got, "linea-04")

		// going down to the end does it too
		c = talk()
		p = &Painter{Words: es}
		shown(s, p, c)
		p.Scroll(-3)
		apply(&c, done)
		shown(s, p, c)
		p.Scroll(3)
		lacks(shown(s, p, c), "linea-04")
		if p.Scrolled() {
			t.Error("it does not follow the end")
		}
	})

	t.Run("marking, it waits", func(t *testing.T) {
		c := talk()
		s, p := newScreen(t, width, 30), &Painter{Words: es}
		shown(s, p, c)
		row := -1
		for i := range 30 {
			if strings.Contains(s.Row(i), "linea-07") {
				row = i
			}
		}
		if row < 0 {
			t.Fatalf("no row to mark:\n%s", s.text())
		}
		p.Press(10, row)
		p.Drag(20, row)
		apply(&c, done)
		mustContain(t, shown(s, p, c), "linea-07")
		p.Release(20, row)
		got := shown(s, p, c)
		mustContain(t, got, "linea-03", "listo")
		lacks(got, "linea-04")
	})

	t.Run("what it thought", func(t *testing.T) {
		var c chat.Chat
		c.ApplyAt(chat.Event{Type: chat.TurnStarted}, began)
		c.ApplyAt(chat.Event{Type: chat.Thinking, ID: "p", Delta: "idea-01\n"}, began)
		c.ApplyAt(chat.Event{Type: chat.Thinking, ID: "p", Delta: "idea-02"}, began.Add(3200*time.Millisecond))
		s, p := open()
		mustContain(t, shown(s, p, c), "pensando: idea-02")
		p.ToggleThought()
		mustContain(t, shown(s, p, c), "idea-01", "idea-02")
		p.ToggleThought()
		c.ApplyAt(chat.Event{Type: chat.Text, ID: "x", Text: "respuesta"}, began.Add(5*time.Second))
		c.ApplyAt(done, began.Add(6*time.Second))

		// the same painter, and one that takes the chat up again
		for range 2 {
			folded := shown(s, p, c)
			mustContain(t, folded, "Pensó 3,2 s · Ctrl+T para leerlo", "respuesta")
			lacks(folded, "idea-")
			p.ToggleLong() // is of something else
			lacks(shown(s, p, c), "idea-")
			p.ToggleThought()
			mustContain(t, shown(s, p, c), "Pensó 3,2 s", "idea-01", "idea-02", "respuesta")
			p.ToggleThought()
			if got := shown(s, p, c); got != folded {
				t.Errorf("not folded again:\n%s", got)
			}
			s, p = open()
		}

		c = turn()
		apply(&c, chat.Event{Type: chat.Thinking, ID: "p", Text: "idea"}, done)
		s, p = open()
		mustContain(t, shown(s, p, c), "Lo que pensó · Ctrl+T para leerlo")

		c = turn()
		apply(&c, chat.Event{Type: chat.Thinking, ID: "p", Text: "\n \n"}, chat.Event{Type: chat.Text, ID: "x", Text: "respuesta"}, done)
		s, p = open()
		if got := unmargined(shown(s, p, c)); strings.Trim(got, "\n ") != "respuesta" {
			t.Errorf("an empty one is shown:\n%s", got)
		}
	})

	t.Run("one alone can be opened", func(t *testing.T) {
		c := turn()
		call(&c, "1", chat.ActionRun, "bash", `{"command":"a"}`, chat.Event{Text: numbered("uno", 5)})
		call(&c, "2", chat.ActionRun, "bash", `{"command":"b"}`, chat.Event{Text: numbered("dos", 5)})
		apply(&c, done)
		s, p := open()
		shown(s, p, c)
		p.Unfold(0)
		got := shown(s, p, c)
		mustContain(t, got, "uno-01", "dos-03")
		lacks(got, "dos-02")
		p.ToggleLong()
		p.ToggleLong()
		lacks(shown(s, p, c), "uno-01")
	})

	t.Run("the place is kept", func(t *testing.T) {
		c := turn()
		apply(&c, chat.Event{Type: chat.Text, ID: "a", Text: numbered("antes", 30)})
		call(&c, "t", chat.ActionRun, "bash", `{"command":"go test"}`, chat.Event{Text: numbered("sal", 30)})
		apply(&c, chat.Event{Type: chat.Text, ID: "b", Text: numbered("luego", 30)}, done)
		s, p := newScreen(t, width, 20), &Painter{Words: es}
		shown(s, p, c)
		p.Scroll(-24)
		before := shown(s, p, c)
		mustContain(t, before, "Corrió  go test")
		for range 2 {
			p.ToggleLong()
			after := shown(s, p, c)
			a, _, _ := strings.Cut(before, "\n")
			b, _, _ := strings.Cut(after, "\n")
			if a != b || !p.Scrolled() {
				t.Errorf("it moved: %q and %q\n%s", a, b, after)
			}
		}
	})

	t.Run("no step goes away", func(t *testing.T) {
		c := turn()
		call(&c, "1", chat.ActionRead, "read", `{"path":"leido.go"}`, chat.Event{})
		call(&c, "2", chat.ActionSearch, "grep", `{"pattern":"buscado"}`, chat.Event{Count: ptr(1), Text: "hallado"})
		call(&c, "3", chat.ActionRun, "bash", `{"command":"corrido"}`, chat.Event{Text: "salida"})
		call(&c, "4", chat.ActionEdit, "edit", `{"path":"editado.go"}`, chat.Event{Lines: &chat.Lines{Added: 1},
			Changes: []chat.Change{{Sign: chat.ChangeAdded, Number: 1, Text: "nuevo"}}})
		call(&c, "5", chat.ActionRun, "bash", `{"command":"roto"}`, chat.Event{Failed: true})
		check := func(s *screen, p *Painter) {
			t.Helper()
			mustContain(t, shown(s, p, c), "leido.go", "buscado", "hallado", "corrido", "salida", "editado.go", "nuevo", "roto")
		}
		s, p := open()
		check(s, p)
		apply(&c, done)
		check(s, p)
		p.ToggleLong()
		check(s, p)
	})
}
