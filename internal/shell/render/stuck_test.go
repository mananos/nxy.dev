package render

import (
	"slices"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// A step that repeats is asked about in a box of its own, with what it repeated
// in orange, the step in bold and three ways on.
func TestStuck(t *testing.T) {
	ask := chat.Ask{Kind: chat.AskStuck, Title: "bash", Message: "go test ./src/carrito/", Times: 3, Failed: true}
	var c chat.Chat
	apply(&c, chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.Question, ID: "q", Question: &ask})
	draw := func(w *words.Words, c chat.Chat, view *AskView) *screen {
		s := newScreen(t, 90, 30)
		s.write((&Painter{Words: w}).Paint(View{Words: w, Chat: c, Width: 90, Height: 30, Ask: view}))
		return s
	}
	for lang, want := range map[string][]string{
		"es": {"Se trabó", "Corrió 3 veces lo mismo y falló igual", "Decirle qué probar", "Que siga intentando", "Dejarlo acá"},
		"en": {"Stuck", "It ran the same thing 3 times and failed the same way", "Tell it what to try", "Let it keep trying", "Leave it here"},
	} {
		w := words.New(lang)
		var roles []Role
		for _, choice := range Choices(w, ask) {
			roles = append(roles, choice.Role)
		}
		if !slices.Equal(roles, []Role{RoleTry, RoleGo, RoleLeave}) || Marked(w, ask) != 1 {
			t.Errorf("%s: roles %v, marked %d", lang, roles, Marked(w, ask))
		}
		s := draw(w, c, &AskView{ID: "q", Selected: 1})
		got := s.text()
		mustContain(t, got, want[0], want[1], "go test ./src/carrito/", "› "+want[2], "  "+want[3], "  "+want[4])
		if strings.Contains(got, w.Say("shell.ask.keys.stop")) {
			t.Errorf("%s: the keys say Esc:\n%s", lang, got)
		}
		for y := range 30 {
			row := s.Row(y)
			if col := strings.Index(row, want[1]); col >= 0 {
				if st := s.Cell(y, len([]rune(row[:col]))).Style; st.Fg != canvas.Warning {
					t.Errorf("%s: what repeated is not orange: %+v", lang, st)
				}
				if strings.Contains(row, want[0]) {
					t.Errorf("%s: it went to the line of the box", lang)
				}
			}
			if col := strings.Index(row, "go test"); col >= 0 && !s.Cell(y, len([]rune(row[:col]))).Style.Bold {
				t.Errorf("%s: the step is not bold", lang)
			}
		}
	}

	t.Run("what to try is written on its row, with the others under it", func(t *testing.T) {
		got := draw(es, c, &AskView{ID: "q", Selected: 1, Writing: true}).text()
		mustContain(t, got, "› Escribí qué querés que pruebe", "  Que siga intentando", "  Dejarlo acá", "↑ volver a las opciones")
		if strings.Contains(got, "Decirle qué probar") {
			t.Errorf("the option stays beside what is written:\n%s", got)
		}
		got = draw(es, c, &AskView{ID: "q", Selected: 1, Writing: true, Text: "con -v", Cursor: 6}).text()
		mustContain(t, got, "› con -v", "  Que siga intentando")
	})

	t.Run("answered it stays in the chat", func(t *testing.T) {
		yes := true
		for want, a := range map[string]chat.Answer{
			"→ que siga intentando": {Confirmed: &yes},
			"→ con -v":              {Value: "con -v"},
			"→ cancelada":           {Cancelled: true},
		} {
			var closed chat.Chat
			apply(&closed, chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.Question, ID: "q", Question: &ask},
				chat.Event{Type: chat.Answered, ID: "q", Answer: &a})
			mustContain(t, draw(es, closed, nil).text(), "Corrió 3 veces lo mismo y falló igual", "go test ./src/carrito/", want)
		}
	})

	t.Run("the step that was held says it did not run", func(t *testing.T) {
		const told = "No se corrió: repetías el mismo paso"
		yes := true
		held := func(a *chat.Answer, after ...chat.Event) chat.Chat {
			q := ask
			q.Tool = "t"
			var c chat.Chat
			apply(&c, chat.Event{Type: chat.TurnStarted},
				chat.Event{Type: chat.ToolStarted, ID: "t", Tool: "bash", Action: chat.ActionRun, Input: []byte(`{"command":"go test ./src/carrito/"}`)},
				chat.Event{Type: chat.Question, ID: "q", Question: &q})
			if a != nil {
				apply(&c, chat.Event{Type: chat.Answered, ID: "q", Answer: a})
			}
			apply(&c, after...)
			return c
		}
		refused := chat.Event{Type: chat.ToolEnded, ID: "t", Text: told, Failed: true}
		done := chat.Event{Type: chat.TurnEnded, Result: chat.Done}
		for name, c := range map[string]chat.Chat{
			"with what to try": held(&chat.Answer{Value: "con -v"}, refused, done),
			"cancelled":        held(&chat.Answer{Cancelled: true}, refused, done),
			"left there":       held(&chat.Answer{Cancelled: true}, chat.Event{Type: chat.TurnEnded, Result: chat.Stopped}),
			"still going on":   held(&chat.Answer{Value: "con -v"}, refused),
		} {
			got := draw(es, c, nil).text()
			mustContain(t, got, "× no se corrió")
			// the answer under the step may say it was cancelled, the step not
			for _, no := range []string{"× falló", "./src/carrito/ cancelada", told} {
				if strings.Contains(got, no) {
					t.Errorf("%s: %q is in:\n%s", name, no, got)
				}
			}
			mustContain(t, draw(words.New("en"), c, nil).text(), "× not run")
		}
		got := draw(es, held(&chat.Answer{Confirmed: &yes}, chat.Event{Type: chat.ToolEnded, ID: "t", Text: "FAIL carrito", Failed: true}, done), nil).text()
		mustContain(t, got, "× falló", "FAIL carrito")
		if strings.Contains(got, "no se corrió") {
			t.Errorf("one let run says it did not:\n%s", got)
		}
		if got := draw(es, held(nil), &AskView{ID: "q", Selected: 1}).text(); strings.Contains(got, "no se corrió") {
			t.Errorf("it says so before the answer:\n%s", got)
		}
	})

	t.Run("what it says of a step that is no command", func(t *testing.T) {
		q := chat.Ask{Kind: chat.AskStuck, Title: "read", Message: `{"path":"a.go"}`, Times: 3}
		var c chat.Chat
		apply(&c, chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.Question, ID: "q", Question: &q})
		mustContain(t, draw(es, c, &AskView{ID: "q", Selected: 1}).text(), "Repitió 3 veces el mismo paso y dio lo mismo", "read", "path: a.go")
	})
}
