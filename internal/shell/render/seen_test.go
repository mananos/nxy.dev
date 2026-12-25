package render

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// editedChat is a turn that ended with an edit of carrito/total.go, whose added
// line is text.
func editedChat(text string) chat.Chat {
	var c chat.Chat
	apply(&c,
		chat.Event{Type: chat.TurnStarted},
		chat.Event{Type: chat.User, Text: "sumá el envío"},
		chat.Event{Type: chat.Thinking, ID: "p", Text: "a ver"},
		chat.Event{Type: chat.ToolStarted, ID: "t", Tool: "edit", Action: chat.ActionEdit, Input: json.RawMessage(`{"path":"carrito/total.go"}`)},
		chat.Event{Type: chat.ToolEnded, ID: "t", Lines: &chat.Lines{Added: 1}, Changes: []chat.Change{{Sign: chat.ChangeAdded, Number: 3, Text: text}}},
		chat.Event{Type: chat.TurnEnded, Result: chat.Done},
	)
	return c
}

func TestFindInACutLineOfACard(t *testing.T) {
	// long enough to be cut, with what is searched at the end and across rows
	c := editedChat(strings.Repeat("x", 250) + " aguja " + strings.Repeat("y", 120) + "pajar")
	p := &Painter{Words: es}
	s := newScreen(t, 80, 30)
	view := View{Words: es, Chat: c, Width: 80, Height: 30}
	s.write(p.Paint(view))
	if strings.Contains(s.text(), "aguja") {
		t.Fatalf("the line is not cut:\n%s", s.text())
	}
	for _, sought := range []string{"aguja", "pajar", strings.Repeat("x", 100)} {
		p.FindOpen()
		p.Find(sought)
		view.Find = &FindView{Text: sought}
		s.write(p.Paint(view))
		if strings.Contains(s.text(), "sin resultados") || !strings.Contains(s.text(), " de ") {
			t.Fatalf("%q is not found:\n%s", sought, s.text())
		}
	}
	p.FindOpen()
	p.Find("aguja")
	view.Find = &FindView{Text: "aguja"}
	s.write(p.Paint(view))
	mustContain(t, s.text(), "1 de 1", "aguja", "pajar")
}

func TestFindKeepsUpWithTheChat(t *testing.T) {
	// the texts of a search are kept for the next letters: only of what is done
	var c chat.Chat
	p := &Painter{Words: es}
	found := func(sought string, want string) {
		t.Helper()
		s := newScreen(t, 80, 30)
		p.Invalidate()
		view := View{Words: es, Chat: c, Width: 80, Height: 30}
		s.write(p.Paint(view))
		p.FindOpen()
		p.Find(sought[:2])
		p.Find(sought)
		view.Find = &FindView{Text: sought}
		s.write(p.Paint(view))
		mustContain(t, s.text(), want)
	}
	apply(&c,
		chat.Event{Type: chat.TurnStarted},
		chat.Event{Type: chat.User, Text: "la aguja"},
		chat.Event{Type: chat.Text, ID: "r", Delta: "una aguja"},
	)
	found("aguja", "2 de 2")
	apply(&c, chat.Event{Type: chat.Text, ID: "r", Delta: " y otra aguja"})
	found("aguja", "3 de 3")
	apply(&c, chat.Event{Type: chat.Text, ID: "r", Text: "una aguja y otra aguja"}, chat.Event{Type: chat.TurnEnded, Result: chat.Done})
	found("aguja", "3 de 3")
	c = editedChat("otra charla")
	p.Reset()
	found("charla", "1 de 1")
	found("aguja", "sin resultados")
}

func TestJumpToTheEnd(t *testing.T) {
	var c chat.Chat
	for _, turn := range [][2]string{{"primera", strings.Repeat("larga\n\n", 60)}, {"segunda", "corta"}} {
		apply(&c, chat.Event{Type: chat.TurnStarted},
			chat.Event{Type: chat.User, Text: turn[0]},
			chat.Event{Type: chat.Text, ID: turn[0], Text: turn[1]},
			chat.Event{Type: chat.TurnEnded, Result: chat.Done})
	}
	p := &Painter{Words: es}
	s := newScreen(t, 80, 24)
	view := View{Words: es, Chat: c, Width: 80, Height: 24}
	s.write(p.Paint(view))
	p.Jump(-1)
	p.Jump(-1)
	s.write(p.Paint(view))
	if !p.Scrolled() {
		t.Fatalf("it did not go up:\n%s", s.text())
	}
	for range 4 {
		p.Jump(1)
		s.write(p.Paint(view))
	}
	if p.Scrolled() {
		t.Fatalf("the end is not followed:\n%s", s.text())
	}
	apply(&c, chat.Event{Type: chat.Notice, Text: "un aviso"})
	view.Chat = c
	s.write(p.Paint(view))
	mustContain(t, s.text(), "un aviso")
}

func TestLeftWithAnEdit(t *testing.T) {
	c := editedChat("return subtotal()")
	apply(&c, chat.Event{Type: chat.Compacted, Text: "uno\ndos"})
	got := left(t, &Painter{Words: es}, c, 80)
	mustContain(t, got, "Editó", "carrito/total.go", "+1 -0", "return subtotal()", "Lo que pensó", "Se resumió la charla · 2 líneas")
	if strings.ContainsAny(got, "│╭╮╰╯") || strings.Contains(got, "Ctrl+") {
		t.Errorf("borders or keys are left:\n%s", got)
	}
}

func TestRetryAdviceOnlyWhileTheKeyDoes(t *testing.T) {
	const advice = "Reintentá con Ctrl+R"
	var c chat.Chat
	apply(&c, chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.User, Text: "hola"},
		chat.Event{Type: chat.TurnEnded, Result: chat.Failed, Trouble: chat.TroubleServer, Text: "se rompió"})
	c.Turn.Ended = time.Now()
	p := &Painter{Words: es}
	s := newScreen(t, 80, 30)
	paint := func(noRetry bool) string {
		s.write(p.Paint(View{Words: es, Chat: c, Width: 80, Height: 30, NoRetry: noRetry}))
		return s.text()
	}
	got := paint(false)
	mustContain(t, got, advice, "Falló el proveedor", "nxy  Falló")
	if strings.Contains(got, "Listo") {
		t.Errorf("a failed turn is not ready:\n%s", got)
	}
	if got = paint(true); strings.Contains(got, advice) {
		t.Errorf("offered while the key does nothing:\n%s", got)
	}
	mustContain(t, paint(false), advice)
	apply(&c, chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.User, Text: "hola"})
	if got = paint(false); strings.Contains(got, advice) {
		t.Errorf("the old failure still offers it:\n%s", got)
	}
	mustContain(t, got, "Falló el proveedor")
	apply(&c, chat.Event{Type: chat.TurnEnded, Result: chat.Done})
	if got = paint(false); strings.Contains(got, advice) {
		t.Errorf("the old failure still offers it:\n%s", got)
	}
	if got = left(t, p, c, 80); strings.Contains(got, advice) {
		t.Errorf("offered after leaving:\n%s", got)
	}
}
