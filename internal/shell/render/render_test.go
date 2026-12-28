package render

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/screentest"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

var es = words.New("es")

// screen is a terminal that keeps what is seen, and fails on any order it does
// not know.
type screen struct {
	t *testing.T
	*screentest.Screen
}

func newScreen(t *testing.T, width, height int) *screen {
	return &screen{t, screentest.New(width, height)}
}

func (s *screen) write(out string) {
	s.t.Helper()
	_, _ = s.WriteString(out)
	if err := s.Err(); err != nil {
		s.t.Fatal(err)
	}
}

// text is what scrolled off and what is seen, without the margin of the screen
// nor the sides of the frames.
func (s *screen) text() string {
	all := s.Text()
	if h := s.History(); h != "" {
		all = h + "\n" + all
	}
	side, _ := margins(s.Size())
	rows := strings.Split(all, "\n")
	for i, r := range rows {
		r = strings.TrimPrefix(r, strings.Repeat(" ", side))
		if inner, ok := strings.CutPrefix(strings.TrimRight(r, " "), "│"); ok {
			if inner, ok = strings.CutSuffix(inner, "│"); ok {
				r = strings.TrimRight(inner, " ")
			}
		}
		rows[i] = r
	}
	return strings.Trim(strings.Join(rows, "\n"), "\n")
}

// unmargined is a text of the screen without the margin of the conversation.
func unmargined(s string) string {
	rows := strings.Split(s, "\n")
	for i, r := range rows {
		rows[i] = strings.TrimPrefix(r, "  ")
	}
	return strings.Join(rows, "\n")
}

// left is what the shell leaves in the terminal for c.
func left(t *testing.T, p *Painter, c chat.Chat, width int) string {
	t.Helper()
	s := newScreen(t, width, 10)
	s.write(p.Close(c, width))
	return s.text()
}

func apply(c *chat.Chat, events ...chat.Event) {
	for _, e := range events {
		c.Apply(e)
	}
}

func ptr[T any](v T) *T { return &v }

func mustContain(t *testing.T, got string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q in:\n%s", w, got)
		}
	}
}

func TestRender(t *testing.T) {
	var c chat.Chat
	apply(&c,
		chat.Event{Type: chat.TurnStarted},
		chat.Event{Type: chat.User, Text: "hola"},
		chat.Event{Type: chat.Text, ID: "1.0", Text: "# Título\n\n- uno **fuerte** y `x := 1`\n* dos\n\n```go\nfunc main() {}\n```\nfin **a medio"},
		chat.Event{Type: chat.ToolStarted, ID: "t", Tool: "bash", Input: json.RawMessage(`{"command":"ls\n-la"}`)},
		chat.Event{Type: chat.ToolEnded, ID: "t", Text: "1\n2\n3\n4\n5\n6\n7\n8\n9\n"},
		chat.Event{Type: chat.TurnEnded, Result: chat.Done},
	)

	t.Run("screen", func(t *testing.T) {
		s := newScreen(t, 60, 28)
		p := &Painter{Words: es}
		s.write(p.Paint(View{Words: es, Chat: c, Width: 60, Height: 28}))
		want := `
▌
▌  hola
▌

Título ` + strings.Repeat("─", 47) + `

· uno fuerte y x := 1
· dos

` + strings.Repeat(" ", 50) + `go
  func main() {}

fin **a medio

bash  ls -la
  … 6 líneas antes · Ctrl+O
  7
  8
  9



╭─ nxy  Listo ` + strings.Repeat("─", 41) + `╮
  Escribí un mensaje
╰` + strings.Repeat("─", 54) + `╯
Enter envía    /help comandos`
		if got := unmargined(s.text()); got != strings.TrimPrefix(want, "\n") {
			t.Errorf("got:\n%s", got)
		}
	})

	t.Run("narrow", func(t *testing.T) {
		var c chat.Chat
		apply(&c, chat.Event{Type: chat.TurnStarted},
			chat.Event{Type: chat.Text, ID: "1.0", Text: "- alfa beta gamma delta\n漢字漢字漢字漢字\nabcdefghijklmnopqrstuvwxyz"},
			chat.Event{Type: chat.TurnEnded, Result: chat.Done})
		s := newScreen(t, 12, 100)
		p := &Painter{Words: es}
		s.write(p.Paint(View{Words: es, Chat: c, Width: 12, Height: 100}))
		mustContain(t, unmargined(s.text()), "· alfa\n  beta\n  gamma\n  delta\n漢字漢字漢\n字漢字\nabcdefghij\nklmnopqrst\nuvwxyz\n")
	})

	t.Run("footer", func(t *testing.T) {
		f := chat.Chat{Model: "casa/otro/chico", Effort: "low", Items: underway,
			Context: &chat.ContextUse{Used: ptr(12000), Window: ptr(200000)},
			Usage:   chat.Spend{Cost: ptr(0.5)}}
		draw := func(c chat.Chat) string {
			s := newScreen(t, 90, 100)
			s.write((&Painter{Words: es}).Paint(View{Words: es, Chat: c, Width: 90, Height: 100}))
			return s.text()
		}
		mustContain(t, draw(f), "casa · otro/chico · esfuerzo low · contexto 12k/200k (6%) · gasto $0.50")
		f.Usage.Partial = true
		f.Context = &chat.ContextUse{Window: ptr(200000)}
		mustContain(t, draw(f), "contexto máx. 200k · gasto al menos $0.50")
		f.Items = []chat.Item{{Kind: chat.KindText, Text: "hola"}}
		mustContain(t, draw(f), "contexto máx. 200k", "gasto al menos $0.50")
		f.Usage = chat.Spend{Cost: ptr(0.0)}
		mustContain(t, draw(f), "gasto $0.00")
	})

	t.Run("the footer says only what is known", func(t *testing.T) {
		draw := func(mode chat.Mode, model string, events ...chat.Event) string {
			c := chat.Chat{Model: model, Items: slices.Clone(underway)}
			apply(&c, events...)
			s := newScreen(t, 90, 100)
			s.write((&Painter{Words: es}).Paint(View{Words: es, Chat: c, Width: 90, Height: 100, Mode: mode}))
			// what is under the box, without its plate and its keys
			_, under, found := strings.Cut(s.text(), "/help comandos")
			if !found { // the keys of a turn going on
				_, under, _ = strings.Cut(s.text(), "Esc frenar")
			}
			return ">" + unmargined(under)
		}
		started := chat.Event{Type: chat.TurnStarted}
		done := chat.Event{Type: chat.TurnEnded, Result: chat.Done}
		said := chat.Event{Type: chat.Text, ID: "1.0", Text: "hola"}

		if got := draw("", ""); got != ">" {
			t.Errorf("on opening: %q", got)
		}
		if got := draw(chat.ModeYolo, ""); got != ">\nmodo Yolo" {
			t.Errorf("on opening without asking: %q", got)
		}
		if got := draw("", "casa/chico"); got != ">\ncasa · chico" {
			t.Errorf("only the model: %q", got)
		}
		// what did not come is left out, also once the answer is whole
		for name, got := range map[string]string{
			"while the first answer goes on": draw("", "casa/chico", started, said),
			"with a tool, in the first turn": draw("", "casa/chico", started,
				chat.Event{Type: chat.ToolStarted, ID: "t", Tool: "bash", Input: json.RawMessage(`{"command":"ls"}`)}),
			"after the answer": draw("", "casa/chico", started, said, done),
			"after a turn that failed": draw("", "casa/chico", started, chat.Event{Type: chat.User, Text: "x"},
				chat.Event{Type: chat.TurnEnded, Result: chat.Failed, Text: "mal"}),
		} {
			if got != ">\ncasa · chico" {
				t.Errorf("%s: %q", name, got)
			}
		}
		if got := draw("", "", started,
			chat.Event{Type: chat.ToolStarted, ID: "t", Tool: "bash", Input: json.RawMessage(`{"command":"ls"}`)}, done); got != ">" {
			t.Errorf("nothing known: %q", got)
		}
	})

	t.Run("notices", func(t *testing.T) {
		var c chat.Chat
		apply(&c, chat.Event{Type: chat.Notice, Level: "note", Text: "uso propio"},
			chat.Event{Type: chat.Notice, Level: "warning", Text: "ojo"},
			chat.Event{Type: chat.Notice, Level: "error", Text: "mal"})
		got := (&Painter{Words: es}).Paint(View{Words: es, Chat: c, Width: 80, Height: 100})
		mustContain(t, got, "\x1b[2muso propio\x1b[0m", "\x1b[33mojo\x1b[0m", "\x1b[33mmal\x1b[0m")
	})

	// failed is a turn that ended with a failure, and the notice of one.
	failed := func(trouble chat.Trouble, why string) map[string]chat.Chat {
		var end, notice chat.Chat
		apply(&end, chat.Event{Type: chat.TurnStarted},
			chat.Event{Type: chat.TurnEnded, Result: chat.Failed, Trouble: trouble, Text: why})
		apply(&notice, chat.Event{Type: chat.Notice, Level: "error", Trouble: trouble, Text: why})
		return map[string]chat.Chat{"end of turn": end, "notice": notice}
	}

	t.Run("every kind of failure says what to do", func(t *testing.T) {
		for trouble, todo := range map[chat.Trouble]string{
			chat.TroubleLimit:   "Esperá un rato o cambiá de modelo con /model.",
			chat.TroubleServer:  "Mandá el mensaje de nuevo",
			chat.TroubleCut:     "Mandá el mensaje de nuevo",
			chat.TroubleTooLong: "empezá otra charla: salí con /exit",
			chat.TroubleLogin:   "Entrá con /login y mandá el mensaje de nuevo",
			chat.TroubleOther:   "/model",
		} {
			for where, c := range failed(trouble, "se rompió") {
				got := (&Painter{Words: es}).Paint(View{Words: es, Chat: c, Width: 200, Height: 100})
				for _, old := range []string{"/modelo", "/ayuda", "/sesiones", "/titulo", "/salir"} {
					if strings.Contains(got, old) {
						t.Errorf("%s, %s: %s is named in %q", trouble, where, old, got)
					}
				}
				for _, want := range []string{TroubleWords(es, trouble), "se rompió", todo} {
					if n := strings.Count(got, want); n != 1 {
						t.Errorf("%s, %s: %q is %d times in %q", trouble, where, want, n, got)
					}
				}
			}
		}
	})

	t.Run("one that brings its own instructions gets no other", func(t *testing.T) {
		for where, c := range failed(chat.TroubleOther, "falta el modelo.\nElegí otro con /model.") {
			got := (&Painter{Words: es}).Paint(View{Words: es, Chat: c, Width: 200, Height: 100})
			if strings.Count(got, "/model") != 1 || strings.Contains(got, "Mandá") {
				t.Errorf("%s: %q", where, got)
			}
		}
	})

	t.Run("a command to run is one row, however long", func(t *testing.T) {
		command := "VARIABLE='/una carpeta/" + strings.Repeat("larga ", 20) + "' entrar"
		for where, c := range failed(chat.TroubleLogin, "sin cuenta\n\t"+command) {
			got := (&Painter{Words: es}).Close(c, 30)
			if !strings.Contains(got, "\r\n"+command+"\r\n") {
				t.Errorf("%s: %q", where, got)
			}
		}
	})

	t.Run("a command of a warning is one row, however long", func(t *testing.T) {
		command := "instalar " + strings.Repeat("paquete ", 20) + "fin"
		var c chat.Chat
		apply(&c, chat.Event{Type: chat.Notice, Level: "warning", Text: "falta algo:\n" + chat.Command + command + "\ndespués"})
		got := (&Painter{Words: es}).Close(c, 30)
		if !strings.Contains(got, "\r\n"+command+"\r\n") {
			t.Errorf("%q", got)
		}
		mustContain(t, got, "\x1b[33mfalta algo:\x1b[0m", "\x1b[33mdespués\x1b[0m")
	})

	t.Run("a hint of many lines", func(t *testing.T) {
		s := newScreen(t, 80, 100)
		s.write((&Painter{Words: es}).Paint(View{Words: es, Width: 80, Height: 100, Chat: chat.Chat{Items: underway}, Hint: "no anduvo\n\tentrar ya\nprobá de nuevo"}))
		mustContain(t, unmargined(s.text()), "no anduvo\nentrar ya\nprobá de nuevo")
	})

	t.Run("states", func(t *testing.T) {
		var c chat.Chat
		apply(&c, chat.Event{Type: chat.TurnStarted},
			chat.Event{Type: chat.User, Text: "x"},
			chat.Event{Type: chat.Notice, Level: "warning", Text: "ojo"},
			chat.Event{Type: chat.Compacted, Text: "resumen"},
			chat.Event{Type: chat.ToolStarted, ID: "t", Tool: "edit", Input: json.RawMessage(`{"path":"a.go"}`)},
			chat.Event{Type: chat.Question, ID: "q", Question: &chat.Ask{Kind: chat.AskPermission, Title: "edit", Message: "a.go", Tool: "t"}},
			chat.Event{Type: chat.Retry, Retry: &chat.Attempt{Number: 2, Max: 3, DelayMS: 4000, Trouble: chat.TroubleServer, Error: "overloaded"}},
			chat.Event{Type: chat.Queue, Queue: &chat.Pending{FollowUp: []string{"después esto"}}})
		s := newScreen(t, 80, 100)
		p := &Painter{Words: es}
		s.write(p.Paint(View{Words: es, Chat: c, Width: 80, Height: 100, Mode: chat.ModeYolo, Hint: "una pista", Text: "uno\ndos", Cursor: 1,
			Ask: &AskView{ID: "q"}}))
		mustContain(t, s.text(), "ojo", "Se resumió la charla", "Permiso para edit", "Reintento 2 de 3",
			"falló el proveedor", "Esperan a que termine", "│ después esto", "una pista", "Sí, esta vez", "modo Yolo")
		if strings.Contains(s.text(), "dos") || !s.CursorHidden() {
			t.Errorf("the box of messages shows with a permission open:\n%s", s.text())
		}
		apply(&c, chat.Event{Type: chat.Answered, ID: "q", Answer: &chat.Answer{Confirmed: ptr(false), Value: "no quiero"}},
			chat.Event{Type: chat.Compacting})
		s.write(p.Paint(View{Words: es, Chat: c, Width: 80, Height: 100}))
		mustContain(t, unmargined(s.text()), "edit  a.go × no lo permitiste\n  no quiero", "Resumiendo la charla", "Esc frenar")
		if strings.Contains(s.text(), "Permiso para") {
			t.Errorf("an answered permission stays:\n%s", s.text())
		}
	})

	// tool starts a call and permit asks for its permission.
	tool := func(id string, action chat.Action, name, input string) chat.Event {
		return chat.Event{Type: chat.ToolStarted, ID: id, Tool: name, Action: action, Input: json.RawMessage(input)}
	}
	permit := func(id, call string) chat.Event {
		return chat.Event{Type: chat.Question, ID: id, Question: &chat.Ask{
			Kind: chat.AskPermission, Title: "bash", Message: "rm " + call, Tool: call, Covers: chat.CoversCommand}}
	}
	answered := func(id string, a chat.Answer) chat.Event {
		return chat.Event{Type: chat.Answered, ID: id, Answer: &a}
	}
	paint := func(c chat.Chat, current string) string {
		v := View{Words: es, Chat: c, Width: 80, Height: 100}
		if current != "" {
			v.Ask = &AskView{ID: current}
		}
		s := newScreen(t, 80, 100)
		s.write((&Painter{Words: es}).Paint(v))
		return unmargined(s.text())
	}
	lacks := func(t *testing.T, got string, not ...string) {
		t.Helper()
		for _, n := range not {
			if strings.Contains(got, n) {
				t.Errorf("%q is in:\n%s", n, got)
			}
		}
	}

	t.Run("permissions", func(t *testing.T) {
		var c chat.Chat
		apply(&c, chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.User, Text: "x"},
			tool("a", chat.ActionRun, "bash", `{"command":"rm a"}`),
			tool("b", chat.ActionRun, "bash", `{"command":"rm b"}`),
			permit("qa", "a"), permit("qb", "b"))

		// waiting: the row of its tool says so, and the box asks
		got := paint(c, "qa")
		mustContain(t, got, "▌  x\n▌\n\nCorre   rm a …\n\nCorre   rm b …", "Te pide permiso ─", "$ rm a\n", "Sí, esta vez")
		lacks(t, got, "$ rm b", "Trabajando")
		if n := strings.Count(got, "$ rm a\n"); n != 1 {
			t.Errorf("the command is %d times:\n%s", n, got)
		}

		// allowed: only the row of the tool, and the next one is asked
		apply(&c, answered("qa", chat.Answer{Confirmed: ptr(true)}))
		got = paint(c, "qb")
		mustContain(t, got, "▌ Corre   rm a\n\nCorre   rm b …", "$ rm b\n")
		lacks(t, got, "→", "$ rm a", "Trabajando")

		apply(&c, answered("qb", chat.Answer{Confirmed: ptr(false), Value: "es peligroso"}),
			chat.Event{Type: chat.ToolEnded, ID: "a", Text: "listo"},
			chat.Event{Type: chat.ToolEnded, ID: "b", Text: "La persona no dio permiso", Failed: true})
		got = paint(c, "")
		mustContain(t, got, "Corrió  rm a\n  listo", "Corrió  rm b × no lo permitiste\n  es peligroso", "Trabajando")
		lacks(t, got, "falló", "Permiso", "no dio permiso")
	})

	t.Run("a stopped tool says it was cancelled", func(t *testing.T) {
		var c chat.Chat
		apply(&c, chat.Event{Type: chat.TurnStarted},
			tool("a", chat.ActionRun, "bash", `{"command":"rm a"}`), permit("qa", "a"),
			answered("qa", chat.Answer{Cancelled: true}),
			chat.Event{Type: chat.ToolEnded, ID: "a", Text: "La persona no dio permiso", Failed: true},
			chat.Event{Type: chat.TurnEnded, Result: chat.Stopped})
		got := paint(c, "")
		mustContain(t, got, "Corrió  rm a cancelada")
		lacks(t, got, "falló", "Permiso", "no dio permiso")
	})

	t.Run("a permission without a tool to show", func(t *testing.T) {
		var c chat.Chat
		apply(&c, chat.Event{Type: chat.TurnStarted}, permit("qa", "a"))
		mustContain(t, paint(c, "qa"), "Te pide permiso ─", "$ rm a")
		apply(&c, answered("qa", chat.Answer{Confirmed: ptr(true)}))
		mustContain(t, paint(c, ""), "Permiso para bash\n  rm a\n  → sí")
	})

	t.Run("output and lines", func(t *testing.T) {
		var c chat.Chat
		apply(&c, chat.Event{Type: chat.TurnStarted},
			tool("1", chat.ActionRead, "read", `{"path":"a.go"}`),
			chat.Event{Type: chat.ToolEnded, ID: "1", Text: "CONTENIDO"},
			tool("2", chat.ActionSearch, "grep", `{"pattern":"x"}`),
			chat.Event{Type: chat.ToolEnded, ID: "2", Text: "HALLADO"},
			tool("3", chat.ActionRead, "read", `{"path":"no.go"}`),
			chat.Event{Type: chat.ToolEnded, ID: "3", Text: "no existe", Failed: true},
			tool("4", chat.ActionEdit, "edit", `{"path":"a.go"}`),
			chat.Event{Type: chat.ToolEnded, ID: "4", Text: "EDITADO", Lines: &chat.Lines{Added: 3, Removed: 1}},
			tool("5", chat.ActionEdit, "write", `{"path":"b.go"}`),
			chat.Event{Type: chat.ToolEnded, ID: "5", Text: "ESCRITO"},
			tool("6", "", "edit", `{"path":"vieja.go"}`),
			chat.Event{Type: chat.ToolEnded, ID: "6", Text: "de una sesión vieja"},
			tool("7", chat.ActionRead, "read", `{"path":"c.go"}`),
			chat.Event{Type: chat.ToolOutput, ID: "7", Text: "A MEDIAS"})
		got := paint(c, "")
		mustContain(t, got, "Miró    a.go\n\nBuscó   \"x\"\n  HALLADO\n\nMiró    no.go × falló\n  no existe",
			"+3 -1\n        b.go\n\nedit  vieja.go\n  de una sesión vieja")
		lacks(t, got, "CONTENIDO", "EDITADO", "ESCRITO", "A MEDIAS")
	})

	t.Run("troubles", func(t *testing.T) {
		words := map[chat.Trouble]string{
			chat.TroubleLimit: "Límite de uso", chat.TroubleLogin: "Login", chat.TroubleServer: "Falló el proveedor",
			chat.TroubleCut: "Se cortó", chat.TroubleTooLong: "Demasiado largo", chat.TroubleOther: "Error", "": "Error",
		}
		for trouble, word := range words {
			var c chat.Chat
			apply(&c, chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.User, Text: "x"},
				chat.Event{Type: chat.TurnEnded, Result: chat.Failed, Text: "detalle", Trouble: trouble})
			s := newScreen(t, 80, 100)
			p := &Painter{Words: es}
			s.write(p.Paint(View{Words: es, Chat: c, Width: 80, Height: 100}))
			s.write(p.Paint(View{Words: es, Chat: c, Width: 80, Height: 100}))
			mustContain(t, s.text(), word, "detalle")
			if n := strings.Count(s.text(), "detalle"); n != 1 {
				t.Errorf("%s: the error is drawn %d times", trouble, n)
			}
		}
	})
}

func TestRenderAsk(t *testing.T) {
	draw := func(ask chat.Ask, view AskView) string {
		var c chat.Chat
		apply(&c, chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.Question, ID: "q", Question: &ask})
		view.ID = "q"
		s := newScreen(t, 90, 200)
		s.write((&Painter{Words: es}).Paint(View{Words: es, Chat: c, Width: 90, Height: 200, Text: "borrador", Ask: &view}))
		return s.text()
	}
	covers := map[string]chat.Covers{"edit": chat.CoversProject, "write": chat.CoversProject, "bash": chat.CoversCommand, "otra": chat.CoversCall}
	permission := func(tool, message string) string {
		return draw(chat.Ask{Kind: chat.AskPermission, Title: tool, Message: message, Covers: covers[tool]}, AskView{})
	}

	mustContain(t, permission("write", `{"path":"a.go"}`), "todas las ediciones en esta carpeta")
	// what is covered goes by the question, not by the name of the tool
	got := draw(chat.Ask{Kind: chat.AskPermission, Title: "edit", Message: `{}`, Covers: chat.CoversOnce}, AskView{})
	mustContain(t, got, "sólo esta vez")
	if strings.Contains(got, "todas las ediciones") || strings.Contains(got, "en esta charla: ") {
		t.Errorf("offers what cannot be given:\n%s", got)
	}

	// the file outside the folder is shown whole, however narrow the screen
	file := "/carpeta/" + strings.Repeat("muy-larga/", 12) + "final.go"
	var narrow chat.Chat
	apply(&narrow, chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.Question, ID: "q", Question: &chat.Ask{
		Kind: chat.AskPermission, Title: "edit", Message: `{"path":"enlace"}`, Covers: chat.CoversFile, File: file,
	}})
	s := newScreen(t, 30, 200)
	s.write((&Painter{Words: es}).Paint(View{Words: es, Chat: narrow, Width: 30, Height: 200, Ask: &AskView{ID: "q"}}))
	mustContain(t, strings.NewReplacer("\n", "", " ", "").Replace(s.text()), "siempreestearchivoenestacharla:"+file)

	// nor does its name give the terminal orders or hide part of it
	got = draw(chat.Ask{Kind: chat.AskPermission, Title: "edit", Message: `{}`, Covers: chat.CoversFile, File: "/a\x1b]oculto\a.go"}, AskView{})
	mustContain(t, got, "oculto", ".go")
	// nor does it draw a row that looks like one more option
	got = draw(chat.Ask{Kind: chat.AskPermission, Title: "edit", Message: `{}`, Covers: chat.CoversFile, File: "/tmp/x\n  3. no\t"}, AskView{})
	mustContain(t, got, `siempre este archivo en esta charla: "/tmp/x\n  3. no\t"`)
	if n := strings.Count(got, "\n    No"); n != 2 {
		t.Errorf("%d rows look like a no:\n%s", n, got)
	}

	mustContain(t, permission("write", `{"path":"a.go","content":"uno\n\u001b[2Jdos\ntres"}`),
		"Permiso para write", "a.go", "uno\n", "dos\n", "tres", "todas las ediciones")
	mustContain(t, permission("edit", `{"path":"a.go","edits":[{"oldText":"viejo","newText":"nuevo"}]}`),
		"a.go", "viejo", "nuevo", "todas las ediciones")
	mustContain(t, permission("bash", "rm x\nrm y"), "rm x\n", "rm y", "siempre este comando")
	mustContain(t, permission("otra", `{"n":12345678901234567}`), "12345678901234567", "siempre esta herramienta con esta misma entrada")

	// what is going to run is never hidden, and still gives the terminal no order:
	// the screen of the test fails on any
	for _, hidden := range []string{
		"echo \x1b]; rm -rf ~; echo \a", "echo \x1bP rm -rf ~ \x1b\\", "echo \x1b[8m rm -rf ~", "echo \r rm -rf ~", "echo \u202e rm -rf ~",
	} {
		mustContain(t, permission("bash", hidden), "rm -rf ~", `echo \`)
		input, _ := json.Marshal(map[string]string{"path": "a.sh", "content": hidden})
		mustContain(t, permission("write", string(input)), "rm -rf ~", `echo \`)
	}

	// a command that names a file with secrets: only yes or no, and it says why
	got = draw(chat.Ask{Kind: chat.AskPermission, Title: "bash", Message: "cat .env", Covers: chat.CoversOnce, Secret: ".env"}, AskView{})
	mustContain(t, got, "nombra un archivo con claves: .env", "Sí, esta vez", "No, y decirle qué prefiero", "↑↓ elegir    Enter confirmar    Esc frenar")
	if strings.Contains(got, "en esta charla") {
		t.Errorf("offers what cannot be given:\n%s", got)
	}

	// a blocked tool did not fail, and says why however narrow the screen
	why := "nxy bloqueó esta herramienta: " + strings.Repeat("muy ", 20) + "secreto"
	var blocked chat.Chat
	apply(&blocked, chat.Event{Type: chat.TurnStarted},
		chat.Event{Type: chat.ToolStarted, ID: "t", Tool: "read", Input: json.RawMessage(`{"path":".env"}`)},
		chat.Event{Type: chat.ToolEnded, ID: "t", Text: why, Failed: true, Blocked: true})
	n := newScreen(t, 30, 200)
	n.write((&Painter{Words: es}).Paint(View{Words: es, Chat: blocked, Width: 30, Height: 200}))
	mustContain(t, n.text(), "bloqueada", "secreto")
	if strings.Contains(n.text(), "falló") {
		t.Errorf("a blocked tool says it failed:\n%s", n.text())
	}

	// a title too long for the plate is whole in the box
	title := "Cuál de todas " + strings.Repeat("muy ", 30) + "fin"
	got = draw(chat.Ask{Kind: chat.AskSelect, Title: title, Options: []string{"alfa"}}, AskView{})
	mustContain(t, got, " Te pregunta ─")
	mustContain(t, strings.Join(strings.Fields(got), " "), title)

	// a permission that does not fit is gone through, saying how much is left
	var command []string
	for i := range 30 {
		command = append(command, fmt.Sprintf("paso %d.", i))
	}
	var long chat.Chat
	apply(&long, chat.Event{Type: chat.TurnStarted},
		chat.Event{Type: chat.ToolStarted, ID: "t", Tool: "bash", Action: chat.ActionRun, Input: json.RawMessage(`{"command":"largo"}`)},
		chat.Event{Type: chat.Question, ID: "q", Question: &chat.Ask{
			Kind: chat.AskPermission, Title: "bash", Message: strings.Join(command, "\n"), Tool: "t", Covers: chat.CoversCommand}})
	l := newScreen(t, 60, 14)
	p := &Painter{Words: es}
	paint := func() string {
		l.write(p.Paint(View{Words: es, Chat: long, Width: 60, Height: 14, Ask: &AskView{ID: "q"}}))
		return l.Text()
	}
	got = paint()
	mustContain(t, got, "Te pide permiso", "paso 0.", "↓ ", " más", "Sí, esta vez", "No, y decirle", "↑↓ elegir")
	if strings.Contains(got, "paso 29.") {
		t.Fatalf("it fits after all:\n%s", got)
	}
	seen := got
	for range 30 {
		if !p.ScrollAsk(0, 1) {
			t.Fatal("it does not scroll")
		}
		seen += paint()
	}
	for _, step := range command {
		if !strings.Contains(seen, step) {
			t.Errorf("%q is never seen", step)
		}
	}
	mustContain(t, paint(), "paso 29.", "↓ 0 más", "Sí, esta vez")
	p.ScrollAsk(-100, 0)
	mustContain(t, paint(), "paso 0.", "↑ 0 antes")
	apply(&long, chat.Event{Type: chat.Answered, ID: "q", Answer: &chat.Answer{Confirmed: ptr(true)}},
		chat.Event{Type: chat.ToolEnded, ID: "t"}, chat.Event{Type: chat.TurnEnded, Result: chat.Done})
	if got := left(t, p, long, 60); got != "Corrió  largo" {
		t.Errorf("left:\n%s", got)
	}
	// one that fits leaves the wheel to the conversation
	f := &Painter{Words: es}
	f.Paint(View{Words: es, Width: 60, Height: 14})
	if f.ScrollAsk(1, 0) {
		t.Error("there is nothing to scroll")
	}

	// the options, the one chosen marked, and no box of messages under them
	for _, c := range []struct {
		ask    chat.Ask
		chosen int
		wants  []string
	}{
		{chat.Ask{Kind: chat.AskPermission, Title: "bash", Message: "x", Covers: chat.CoversCommand}, 1,
			[]string{"› Sí, esta vez", "  Sí, siempre este comando", "  No\n", "  No, y decirle qué prefiero"}},
		{chat.Ask{Kind: chat.AskConfirm, Title: "Seguro"}, 2, []string{"  Sí\n", "› No"}},
		{chat.Ask{Kind: chat.AskSelect, Title: "Cuál", Options: []string{"alfa", "beta"}}, 2,
			[]string{"  alfa", "› beta", "  Contestar con mis palabras"}},
	} {
		got = draw(c.ask, AskView{Selected: c.chosen})
		mustContain(t, got+"\n", c.wants...)
		if strings.Contains(got, "borrador") || strings.Contains(got, "1. ") || strings.Contains(got, "> ") {
			t.Errorf("%s: a box beside the options:\n%s", c.ask.Kind, got)
		}
	}
	// many options are seen through a window that follows the one chosen
	many := chat.Ask{Kind: chat.AskSelect, Title: "Cuál"}
	for i := range 40 {
		many.Options = append(many.Options, fmt.Sprintf("opción %d.", i))
	}
	var long2 chat.Chat
	apply(&long2, chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.Question, ID: "q", Question: &many})
	for _, chosen := range []int{1, 20, 40} {
		m := newScreen(t, 60, 14)
		m.write((&Painter{Words: es}).Paint(View{Words: es, Chat: long2, Width: 60, Height: 14, Ask: &AskView{ID: "q", Selected: chosen}}))
		mustContain(t, m.Text(), fmt.Sprintf("› opción %d.", chosen-1))
	}

	got = draw(chat.Ask{Kind: chat.AskInput, Title: "Nombre"}, AskView{Text: "juan", Cursor: 4})
	mustContain(t, got, "te espera  Nombre", "Escribí la respuesta y Enter:\n  juan", "Enter contestar")
	got = draw(chat.Ask{Kind: chat.AskPermission, Title: "bash", Message: "x", Covers: chat.CoversCommand}, AskView{Selected: 4, Writing: true, Text: "porque no", Cursor: 9})
	mustContain(t, got, "› No, y decirle qué prefiero\n  porque no", "Enter contestar que no")
	if strings.Contains(got, "borrador") {
		t.Errorf("the box shows while the reason is written:\n%s", got)
	}
	got = draw(chat.Ask{Kind: chat.AskSelect, Title: "Cuál", Options: []string{"alfa"}}, AskView{Selected: 2, Writing: true})
	mustContain(t, got, "  alfa\n  › Escribí tu respuesta")
}

// A permission of a command that harms says so over it, and comes on the no.
func TestAskHarm(t *testing.T) {
	for lang, said := range map[string]map[chat.Harm]string{
		"es": {chat.HarmDelete: "Este comando borra archivos", chat.HarmOverwrite: "Este comando pisa archivos que ya existen", chat.HarmDiscard: "Este comando descarta trabajo de git", chat.HarmUnknown: "No se puede saber qué hace este comando: puede borrar archivos"},
		"en": {chat.HarmDelete: "This command deletes files", chat.HarmOverwrite: "This command overwrites existing files", chat.HarmDiscard: "This command discards git work", chat.HarmUnknown: "There is no telling what this command does: it may delete files"},
	} {
		w := words.New(lang)
		for harm, warning := range said {
			ask := chat.Ask{Kind: chat.AskPermission, Title: "bash", Message: "rm -rf dist/", Covers: chat.CoversOnce, Harm: harm}
			var roles []Role
			for _, c := range Choices(w, ask) {
				roles = append(roles, c.Role)
			}
			if !slices.Equal(roles, []Role{RoleNo, RoleWhy, RoleYes}) || Marked(w, ask) != 1 {
				t.Errorf("%s %s: roles %v, marked %d", lang, harm, roles, Marked(w, ask))
			}
			var c chat.Chat
			apply(&c, chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.Question, ID: "q", Question: &ask})
			s := newScreen(t, 90, 30)
			s.write((&Painter{Words: w}).Paint(View{Words: w, Chat: c, Width: 90, Height: 30, Ask: &AskView{ID: "q", Selected: 1}}))
			got := s.text()
			at, command := strings.Index(got, warning), strings.Index(got, "rm -rf dist/")
			if at < 0 || command < at {
				t.Errorf("%s %s: the warning is not over the command:\n%s", lang, harm, got)
			}
			for _, no := range []string{"$ rm", w.Say("shell.permission.command")} {
				if strings.Contains(got, no) {
					t.Errorf("%s %s: %q is in:\n%s", lang, harm, no, got)
				}
			}
			mustContain(t, got, "› "+w.Say("shell.ask.deny"))
			for y := range 30 {
				row := s.Row(y)
				if col := strings.Index(row, warning); col >= 0 {
					if st := s.Cell(y, len([]rune(row[:col]))).Style; st.Fg != canvas.Warning {
						t.Errorf("%s %s: the warning is not orange: %+v", lang, harm, st)
					}
				}
				if col := strings.Index(row, "rm -rf"); col >= 0 && !s.Cell(y, len([]rune(row[:col]))).Style.Bold {
					t.Errorf("%s %s: the command is not bold", lang, harm)
				}
			}
		}
	}
	// with a file with keys both are said
	ask := chat.Ask{Kind: chat.AskPermission, Title: "bash", Message: "rm .env", Covers: chat.CoversOnce, Harm: chat.HarmDelete, Secret: ".env"}
	var c chat.Chat
	apply(&c, chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.Question, ID: "q", Question: &ask})
	s := newScreen(t, 90, 30)
	s.write((&Painter{Words: es}).Paint(View{Words: es, Chat: c, Width: 90, Height: 30, Ask: &AskView{ID: "q", Selected: 1}}))
	mustContain(t, s.text(), "Este comando borra archivos", "nombra un archivo con claves: .env")
}

// A permission asked for a risk says which one over the command. Publishing and
// running what was downloaded come on the no and have no yes for the chat.
func TestAskRisk(t *testing.T) {
	said := map[string]map[chat.Risk]string{
		"es": {
			chat.RiskPublish: "Este comando publica un paquete", chat.RiskDownloaded: "Este comando corre algo bajado de internet",
			chat.RiskOutside: "Este comando escribe fuera del proyecto", chat.RiskServer: "Este comando cambia un servidor o producción",
			chat.RiskPush: "Este comando sube commits con git push", chat.RiskRebase: "Este comando reescribe commits con git rebase",
			chat.RiskRequest: "Este comando abre o mergea un pull request", chat.RiskUnclear: "No se puede entender qué corre este comando",
		},
		"en": {
			chat.RiskPublish: "This command publishes a package", chat.RiskDownloaded: "This command runs something downloaded from the internet",
			chat.RiskOutside: "This command writes outside the project", chat.RiskServer: "This command changes a server or production",
			chat.RiskPush: "This command sends commits with git push", chat.RiskRebase: "This command rewrites commits with git rebase",
			chat.RiskRequest: "This command opens or merges a pull request", chat.RiskUnclear: "There is no telling what this command runs",
		},
	}
	drawn := func(w *words.Words, ask chat.Ask) string {
		var c chat.Chat
		apply(&c, chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.Question, ID: "q", Question: &ask})
		s := newScreen(t, 90, 30)
		s.write((&Painter{Words: w}).Paint(View{Words: w, Chat: c, Width: 90, Height: 30, Ask: &AskView{ID: "q", Selected: 1}}))
		return s.text()
	}
	for lang, risks := range said {
		w := words.New(lang)
		for risk, warning := range risks {
			once := risk == chat.RiskPublish || risk == chat.RiskDownloaded
			ask := chat.Ask{Kind: chat.AskPermission, Title: "bash", Message: "hacer algo", Covers: chat.CoversCommand, Risk: risk}
			want, marked := []Role{RoleYes, RoleAlways, RoleNo, RoleWhy}, 1
			if once {
				ask.Covers, want = chat.CoversOnce, []Role{RoleNo, RoleWhy, RoleYes}
			}
			var roles []Role
			for _, c := range Choices(w, ask) {
				roles = append(roles, c.Role)
			}
			if !slices.Equal(roles, want) || Marked(w, ask) != marked {
				t.Errorf("%s %s: roles %v, marked %d", lang, risk, roles, Marked(w, ask))
			}
			got := drawn(w, ask)
			if at := strings.Index(got, warning); at < 0 || strings.Index(got, "hacer algo") < at {
				t.Errorf("%s %s: %q is not over the command:\n%s", lang, risk, warning, got)
			}
			if once && strings.Contains(got, w.Say("shell.ask.chat.once")) {
				t.Errorf("%s %s: the yes says there is no telling:\n%s", lang, risk, got)
			}
			if n := utf8.RuneCountInString(warning); n >= 93 {
				t.Errorf("%s %s: %d letters", lang, risk, n)
			}
		}
	}
	// an edit out of the folder says so with its path
	file := chat.Ask{Kind: chat.AskPermission, Title: "write", Message: `{"path":"/otro/a.go","content":"x"}`, Covers: chat.CoversFile, File: "/otro/a.go", Risk: chat.RiskOutside}
	mustContain(t, drawn(es, file), "Escribe fuera del proyecto: /otro/a.go", "siempre este archivo")
	// what destroys and publishes says both
	both := chat.Ask{Kind: chat.AskPermission, Title: "bash", Message: "rm x; npm publish", Covers: chat.CoversOnce, Harm: chat.HarmDelete, Risk: chat.RiskPublish}
	mustContain(t, drawn(es, both), "Este comando borra archivos", "Este comando publica un paquete")
}

// A list is titled as a question to the person, says beside each option what it
// is, under it where it does not fit, and is answered on the row of its own.
func TestAskWithOptions(t *testing.T) {
	ask := chat.Ask{Kind: chat.AskSelect, Title: "¿Qué pasa?", Own: true,
		Options: []string{"Es cero", "No se muestra"}, About: []string{"se ve como cero", "desaparece el renglón entero del total"}}
	var c chat.Chat
	apply(&c, chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.Question, ID: "q", Question: &ask})
	draw := func(width int, view AskView) string {
		view.ID = "q"
		s := newScreen(t, width, 24)
		s.write((&Painter{Words: es}).Paint(View{Words: es, Chat: c, Width: width, Height: 24, Ask: &view}))
		return s.text()
	}
	got := draw(80, AskView{Selected: 1})
	mustContain(t, got, "Te pregunta", "¿Qué pasa?\n\n", "› Es cero   se ve como cero\n",
		"  No se muestra   desaparece el renglón entero del total\n", "  Contestar con mis palabras")
	mustContain(t, draw(44, AskView{Selected: 1}), "  No se muestra\n      desaparece el renglón")
	got = draw(80, AskView{Selected: 3, Writing: true, Text: "otra cosa", Cursor: 9})
	mustContain(t, got, "  Es cero   se ve como cero\n", "del total\n  › otra cosa", "Enter contestar", "↑ volver a las opciones")
	if strings.Contains(got, "Contestar con mis palabras") || strings.Contains(got, "Esc frenar") {
		t.Errorf("the option stays beside what is written:\n%s", got)
	}
}

// What did not change is not sent again, until the screen is taken as lost.
func TestPainterInvalidate(t *testing.T) {
	var c chat.Chat
	apply(&c, chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.User, Text: "contá"},
		chat.Event{Type: chat.Text, ID: "1.0", Delta: "a medias"})
	p := &Painter{Words: es}
	view := View{Words: es, Chat: c, Width: 40, Height: 20, Text: "borrador", Cursor: 8}
	p.Paint(view)
	if got := p.Paint(view); got != "" {
		t.Fatalf("sent again: %q", got)
	}
	p.Invalidate()
	s := newScreen(t, 40, 20)
	s.write(p.Paint(view))
	mustContain(t, s.text(), "▌  contá", "a medias", "borrador")
}

func TestPainter(t *testing.T) {
	t.Run("streaming", func(t *testing.T) {
		var c chat.Chat
		s := newScreen(t, 40, 8)
		p := &Painter{Words: es}
		paint := func() {
			width, _ := s.Size()
			s.write(p.Paint(View{Words: es, Chat: c, Width: width, Height: 8, Text: "borrador", Cursor: 8}))
		}
		apply(&c, chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.User, Text: "contá"})
		paint()
		for i := 1; i <= 30; i++ {
			apply(&c, chat.Event{Type: chat.Text, ID: "1.0", Delta: fmt.Sprintf("renglón %d\n", i)})
			paint()
		}
		// the end of the conversation is what is seen, and the rest does not scroll
		mustContain(t, s.Text(), "…\n", "renglón 30", "> borrador")
		if s.History() != "" || strings.Contains(s.Text(), "▌  contá") {
			t.Fatalf("history %q, screen:\n%s", s.History(), s.Text())
		}
		apply(&c, chat.Event{Type: chat.TurnEnded, Result: chat.Done})
		paint()
		s.Resize(30, 8)
		paint()
		if strings.Count(s.Text(), "> borrador") != 1 {
			t.Errorf("redraw leaves copies:\n%s", s.Text())
		}
		got := left(t, p, c, 40)
		for i := 1; i <= 30; i++ {
			if n := strings.Count(got+"\n", fmt.Sprintf("renglón %d\n", i)); n != 1 {
				t.Fatalf("line %d is left %d times:\n%s", i, n, got)
			}
		}
		if strings.Contains(got, "borrador") || !strings.HasPrefix(got, "▌  contá\n") {
			t.Errorf("left:\n%s", got)
		}
	})

	t.Run("a notice in the middle of an answer", func(t *testing.T) {
		var c chat.Chat
		s := newScreen(t, 40, 20)
		p := &Painter{Words: es}
		paint := func(events ...chat.Event) {
			apply(&c, events...)
			s.write(p.Paint(View{Words: es, Chat: c, Width: 40, Height: 20}))
		}
		paint(chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.Text, ID: "1.0", Delta: "antes"})
		paint(chat.Event{Type: chat.Notice, Level: "warning", Text: "ojo"})
		paint(chat.Event{Type: chat.Text, ID: "1.0", Delta: " y después"})
		mustContain(t, s.text(), "antes y después", "ojo")
	})

	t.Run("a line longer than the screen", func(t *testing.T) {
		var c chat.Chat
		s := newScreen(t, 20, 6)
		p := &Painter{Words: es}
		apply(&c, chat.Event{Type: chat.TurnStarted})
		for range 40 {
			apply(&c, chat.Event{Type: chat.Text, ID: "1.0", Delta: "palabra "})
			s.write(p.Paint(View{Words: es, Chat: c, Width: 20, Height: 6, Text: strings.Repeat("a\n", 20), Cursor: 0}))
		}
		apply(&c, chat.Event{Type: chat.TurnEnded, Result: chat.Done})
		s.write(p.Paint(View{Words: es, Chat: c, Width: 20, Height: 6}))
		if got := left(t, p, c, 20); strings.Count(got, "palabra") != 40 {
			t.Errorf("%d words:\n%s", strings.Count(got, "palabra"), got)
		}
	})

	t.Run("the end of a turn stays after the next one starts", func(t *testing.T) {
		var c chat.Chat
		p := &Painter{Words: es}
		for _, e := range []chat.Event{{Type: chat.TurnStarted}, {Type: chat.User, Text: "uno"},
			{Type: chat.TurnEnded, Result: chat.Stopped}, {Type: chat.TurnStarted}, {Type: chat.User, Text: "dos"}} {
			c.Apply(e)
			p.Note(c)
		}
		if got := left(t, p, c, 40); got != "▌  uno\n\nFrenado.\n\n▌  dos" {
			t.Errorf("left: %q", got)
		}
	})

	t.Run("a resumed one is left from where it is shown", func(t *testing.T) {
		c := chat.Chat{Items: []chat.Item{{Kind: chat.KindUser, Text: "vieja"}, {Kind: chat.KindUser, Text: "nueva"}}}
		p := &Painter{Words: es}
		p.From(1)
		if got := left(t, p, c, 40); got != "— 1 entrada anterior —\n\n▌  nueva" {
			t.Errorf("left: %q", got)
		}
	})

	t.Run("close and reset", func(t *testing.T) {
		var c chat.Chat
		apply(&c, chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.Text, ID: "1.0", Text: "a medias"})
		p := &Painter{Words: es}
		p.From(1)
		p.Reset()
		if got := left(t, p, c, 40); got != "a medias" {
			t.Errorf("left: %q", got)
		}
		if got := p.Close(chat.Chat{}, 40); got != "" {
			t.Errorf("of an empty one: %q", got)
		}
	})

	t.Run("NO_COLOR", func(t *testing.T) {
		c := chat.Chat{Items: []chat.Item{{Kind: chat.KindText, Text: "# t\n`c`"}, {Kind: chat.KindNotice, Level: "error", Text: "mal"}}}
		color := (&Painter{Words: es}).Paint(View{Words: es, Chat: c, Width: 40, Height: 20, Mode: chat.ModeYolo})
		plain := (&Painter{Words: es, NoColor: true}).Paint(View{Words: es, Chat: c, Width: 40, Height: 20, Mode: chat.ModeYolo})
		if !strings.Contains(color, "\x1b[33m") {
			t.Errorf("no yellow in %q", color)
		}
		for _, code := range []string{"\x1b[33m", "\x1b[36m", ";33", ";36"} {
			if strings.Contains(plain, code) {
				t.Errorf("color %q in %q", code, plain)
			}
		}
	})
}

func TestClean(t *testing.T) {
	cases := map[string]string{
		"a\x1b[2Jb":                 "ab",
		"a\x1b[31;1mrojo\x1b[0m":    "arojo",
		"a\x1b]0;título\ab":         "ab",
		"a\x1b]52;c;eHg=\x1b\\b":    "ab",
		"a\x1bP1$r\x1b\\b":          "ab",
		"a\x1bcb":                   "ab",
		"a\x1b(0b":                  "ab",
		"a\u009b2Jb":                "a2Jb",
		"a\x9bb":                    "a\ufffdb",
		"uno\r\ndos\rtres\tx":       "uno\ndos\ntres    x",
		"a\b\a\x00\x7f\v\fb":        "ab",
		"a\u202eb\u2066c":           "abc",
		"sin terminar \x1b]0;x\nya": "sin terminar 0;x\nya",
		"cortado \x1b[":             "cortado ",
		"ñ 👩‍💻 漢":                   "ñ 👩‍💻 漢",
	}
	for in, want := range cases {
		if got := Clean(in); got != want {
			t.Errorf("Clean(%q) = %q, want %q", in, got, want)
		}
	}

	const evil = "x\x1b[2J\x1b[H\x1b]0;t\a\u009b3A\r\b\x07y"
	raw, _ := json.Marshal(map[string]string{"command": evil})
	var c chat.Chat
	apply(&c, chat.Event{Type: chat.TurnStarted},
		chat.Event{Type: chat.User, Text: evil},
		chat.Event{Type: chat.Text, ID: "1.0", Text: evil + "\n```" + evil + "\n" + evil},
		chat.Event{Type: chat.Thinking, ID: "1.1", Text: evil},
		chat.Event{Type: chat.ToolStarted, ID: "t", Tool: evil, Input: raw},
		chat.Event{Type: chat.ToolOutput, ID: "t", Text: evil},
		chat.Event{Type: chat.Notice, Text: evil},
		chat.Event{Type: chat.Question, ID: "q", Question: &chat.Ask{Kind: chat.AskSelect, Title: evil, Message: evil, Options: []string{evil}, Placeholder: evil}},
		chat.Event{Type: chat.Retry, Retry: &chat.Attempt{Number: 1, Error: evil}},
		chat.Event{Type: chat.Queue, Queue: &chat.Pending{Steering: []string{evil}}},
		chat.Event{Type: chat.Model, Model: evil + "/" + evil},
		chat.Event{Type: chat.Effort, Effort: evil})
	s := newScreen(t, 30, 200) // fails on any order it does not expect from the painter
	p := &Painter{Words: es}
	s.write(p.Paint(View{Words: es, Chat: c, Width: 30, Height: 200, Text: evil, Cursor: 3, Hint: evil}))
	apply(&c, chat.Event{Type: chat.TurnEnded, Result: chat.Failed, Text: evil})
	s.write(p.Paint(View{Words: es, Chat: c, Width: 30, Height: 200}))
	s.write(p.Close(c, 30))
}

func TestRenderLanguages(t *testing.T) {
	paint := func(w *words.Words, v View, from int) string {
		v.Words, v.Width, v.Height = w, 99, 200 // without the panel
		p := &Painter{Words: w}
		p.From(from)
		s := newScreen(t, v.Width, v.Height)
		s.write(p.Paint(v))
		return s.text()
	}
	chatOf := func(events ...chat.Event) chat.Chat {
		var c chat.Chat
		apply(&c, events...)
		return c
	}
	started := chat.Event{Type: chat.TurnStarted}
	done := chat.Event{Type: chat.TurnEnded, Result: chat.Done}
	asks := func(a chat.Ask, view AskView) View {
		view.ID = "q"
		return View{Chat: chatOf(started, chat.Event{Type: chat.Question, ID: "q", Question: &a}), Ask: &view}
	}
	permission := func(covers chat.Covers, view AskView) View {
		return asks(chat.Ask{Kind: chat.AskPermission, Title: "edit", Message: `{}`, Covers: covers, File: "/a.go"}, view)
	}
	tool := func(end chat.Event) View {
		end.Type, end.ID = chat.ToolEnded, "t"
		return View{Chat: chatOf(started, chat.Event{Type: chat.ToolStarted, ID: "t", Tool: "bash", Action: chat.ActionRun}, end)}
	}
	answered := func(a chat.Answer) View {
		return View{Chat: chatOf(started,
			chat.Event{Type: chat.Question, ID: "q", Question: &chat.Ask{Kind: chat.AskConfirm, Title: "?"}},
			chat.Event{Type: chat.Answered, ID: "q", Answer: &a})}
	}
	retry := func(a chat.Attempt) View {
		return View{Chat: chatOf(chat.Event{Type: chat.Retry, Retry: &a})}
	}
	footer := func(c chat.Chat) View { return View{Chat: c} }
	said := []chat.Item{{Kind: chat.KindText, Text: "x"}}

	cases := []struct {
		name   string
		view   View
		from   int
		es, en []string
	}{
		{name: "footer", view: View{Mode: chat.ModeYolo, Chat: chat.Chat{Model: "a/b", Effort: "low", Items: said,
			Context: &chat.ContextUse{Used: ptr(12000), Window: ptr(200000)}, Usage: chat.Spend{Cost: ptr(0.5)}}},
			es: []string{"modo Yolo · a · b · esfuerzo low · contexto 12k/200k (6%) · gasto $0.50"},
			en: []string{"Yolo mode · a · b · effort low · context 12k/200k (6%) · spent $0.50"}},
		{name: "window only", view: footer(chat.Chat{Items: said, Context: &chat.ContextUse{Window: ptr(1000)},
			Usage: chat.Spend{Cost: ptr(1.0), Partial: true}}),
			es: []string{"contexto máx. 1k · gasto al menos $1.00"},
			en: []string{"max context 1k · spent at least $1.00"}},
		{name: "used unknown", view: footer(chat.Chat{Items: said, Turn: chat.Turn{Result: chat.Done}, Context: &chat.ContextUse{Window: ptr(1000)}}),
			es: []string{"contexto máx. 1k"}, en: []string{"max context 1k"}},
		{name: "used only", view: footer(chat.Chat{Items: said, Context: &chat.ContextUse{Used: ptr(5)}}),
			es: []string{"contexto 5"}, en: []string{"context 5"}},
		{name: "working", view: View{Chat: chatOf(started)}, es: []string{"Trabajando…"}, en: []string{"Working…"}},
		{name: "compacting and queue", view: View{Chat: chatOf(chat.Event{Type: chat.Compacting},
			chat.Event{Type: chat.Queue, Queue: &chat.Pending{FollowUp: []string{"y"}}})},
			es: []string{"Resumiendo la charla…", "│ y"}, en: []string{"Summing up the chat…", "│ y"}},
		{name: "compacted", view: View{Chat: chatOf(chat.Event{Type: chat.Compacted})},
			es: []string{"— Se resumió la charla —"}, en: []string{"— The chat was summed up —"}},
		{name: "retry", view: retry(chat.Attempt{Number: 2, Trouble: chat.TroubleServer, Error: "e"}),
			es: []string{"Reintento 2: falló el proveedor (e)"}, en: []string{"Retry 2: the provider failed (e)"}},
		{name: "retry of", view: retry(chat.Attempt{Number: 2, Max: 3, Trouble: chat.TroubleLimit}),
			es: []string{"Reintento 2 de 3: límite de uso"}, en: []string{"Retry 2 of 3: usage limit"}},
		{name: "retry in", view: retry(chat.Attempt{Number: 2, DelayMS: 4000, Trouble: chat.TroubleCut}),
			es: []string{"Reintento 2 en 4s: se cortó"}, en: []string{"Retry 2 in 4s: the connection"}},
		{name: "retry of in", view: retry(chat.Attempt{Number: 2, Max: 3, DelayMS: 4000}),
			es: []string{"Reintento 2 de 3 en 4s: error"}, en: []string{"Retry 2 of 3 in 4s: error"}},
		{name: "thinking", view: View{Chat: chatOf(started, chat.Event{Type: chat.Thinking, ID: "1", Text: "z"})},
			es: []string{"pensando: z"}, en: []string{"thinking: z"}},
		{name: "hidden lines", view: tool(chat.Event{Text: "1\n2\n3\n4\n5"}),
			es: []string{"… 2 líneas antes"}, en: []string{"… 2 earlier lines"}},
		{name: "failed", view: tool(chat.Event{Failed: true}), es: []string{"× falló"}, en: []string{"× failed"}},
		{name: "blocked", view: tool(chat.Event{Failed: true, Blocked: true}), es: []string{"× bloqueada"}, en: []string{"× blocked"}},
		{name: "tool cancelled", view: View{Chat: chat.Chat{Items: []chat.Item{{Kind: chat.KindTool, Tool: "bash", Cancelled: true}}}},
			es: []string{"bash cancelada"}, en: []string{"bash cancelled"}},
		{name: "denied", view: View{Chat: chatOf(started, chat.Event{Type: chat.ToolStarted, ID: "t", Tool: "bash"},
			chat.Event{Type: chat.Question, ID: "q", Question: &chat.Ask{Kind: chat.AskPermission, Title: "bash", Tool: "t"}},
			chat.Event{Type: chat.Answered, ID: "q", Answer: &chat.Answer{Confirmed: ptr(false)}})},
			es: []string{"× no lo permitiste"}, en: []string{"× you did not allow it"}},
		{name: "yes", view: answered(chat.Answer{Confirmed: ptr(true)}), es: []string{"→ sí"}, en: []string{"→ yes"}},
		{name: "always", view: answered(chat.Answer{Confirmed: ptr(true), Always: true}),
			es: []string{"→ sí en esta charla"}, en: []string{"→ yes, for this chat"}},
		{name: "no", view: answered(chat.Answer{Confirmed: ptr(false)}), es: []string{"→ no"}, en: []string{"→ no"}},
		{name: "no with why", view: answered(chat.Answer{Confirmed: ptr(false), Value: "v"}), es: []string{"→ no: v"}, en: []string{"→ no: v"}},
		{name: "answer cancelled", view: answered(chat.Answer{Cancelled: true}), es: []string{"→ cancelada"}, en: []string{"→ cancelled"}},
		{name: "project", view: permission(chat.CoversProject, AskView{}),
			es: []string{"Te pide permiso", "Permiso para edit", "Sí, esta vez", "Sí, siempre todas las ediciones en esta carpeta", "No, y decirle qué prefiero", "↑↓ elegir    Enter confirmar    Esc frenar"},
			en: []string{"Asking permission", "Permission for edit", "Yes, this time", "Yes, always every edit in this folder", "No, and tell it what I'd rather", "↑↓ choose    Enter confirm    Esc stop"}},
		{name: "file", view: permission(chat.CoversFile, AskView{}),
			es: []string{"siempre este archivo en esta charla: /a.go"}, en: []string{"Yes, always this file for this chat: /a.go"}},
		{name: "command", view: permission(chat.CoversCommand, AskView{}),
			es: []string{"siempre este comando"}, en: []string{"Yes, always this command for this chat"}},
		{name: "call", view: permission(chat.CoversCall, AskView{}),
			es: []string{"siempre esta herramienta con esta misma entrada"}, en: []string{"Yes, always this tool with this same input"}},
		{name: "once", view: permission(chat.CoversOnce, AskView{}),
			es: []string{"Sí, sólo esta vez: no se puede saber qué abarcaría", "No"},
			en: []string{"Yes, just this once: there is no way to tell what else it would cover", "No"}},
		{name: "secret of a command", view: asks(chat.Ask{Kind: chat.AskPermission, Title: "bash", Message: "x", Secret: ".env"}, AskView{}),
			es: []string{"Aviso: el comando nombra un archivo con claves: .env"}, en: []string{"Warning: the command names a file with secrets: .env"}},
		{name: "secret of a tool", view: asks(chat.Ask{Kind: chat.AskPermission, Title: "read", Message: "{}", Secret: ".env"}, AskView{}),
			es: []string{"Aviso: la herramienta nombra un archivo con claves: .env"}, en: []string{"Warning: the tool names a file with secrets: .env"}},
		{name: "reason", view: permission(chat.CoversProject, AskView{Selected: 4, Writing: true}),
			es: []string{"› No, y decirle qué prefiero", "si querés, escribí qué preferís que haga", "Enter contestar que no", "volver a las opciones"},
			en: []string{"› No, and tell it what I'd rather", "if you like, type what you would rather it did", "Enter answer no", "back to the options"}},
		{name: "own words", view: asks(chat.Ask{Kind: chat.AskSelect, Title: "?", Options: []string{"alfa"}}, AskView{Selected: 2, Writing: true}),
			es: []string{"› Escribí tu respuesta", "Enter contestar"},
			en: []string{"› Type your answer", "Enter answer"}},
		{name: "input", view: asks(chat.Ask{Kind: chat.AskInput, Title: "?"}, AskView{}),
			es: []string{"Escribí la respuesta y Enter:"}, en: []string{"Type your answer, then Enter:"}},
		{name: "editor", view: asks(chat.Ask{Kind: chat.AskEditor, Title: "?"}, AskView{}),
			es: []string{"Escribí la respuesta (Ctrl+J, otra línea) y Enter:"}, en: []string{"Type your answer (Ctrl+J for a new line), then Enter:"}},
		{name: "confirm", view: asks(chat.Ask{Kind: chat.AskConfirm, Title: "?"}, AskView{}),
			es: []string{"Sí", "No"}, en: []string{"Yes", "No"}},
		{name: "select", view: asks(chat.Ask{Kind: chat.AskSelect, Title: "?", Options: []string{"alfa"}}, AskView{Selected: 1}),
			es: []string{"› alfa"}, en: []string{"› alfa"}},
		{name: "menu", view: View{Menu: &Menu{Title: "t", Entries: []MenuEntry{{Text: "m", Current: true}}}},
			es: []string{"m  actual", "↑↓ elegir    Enter confirmar    Esc cerrar"},
			en: []string{"m  current", "↑↓ choose    Enter confirm    Esc close"}},
		{name: "menu to read", view: View{Menu: &Menu{Title: "t", Info: true}},
			es: []string{"Esc, Enter o escribir cierran"}, en: []string{"Esc, Enter or typing closes it"}},
		{name: "one earlier", view: View{Chat: chat.Chat{Items: said}}, from: 1,
			es: []string{"— 1 entrada anterior —"}, en: []string{"— 1 earlier entry —"}},
		{name: "earlier", view: View{Chat: chat.Chat{Items: []chat.Item{said[0], said[0]}}}, from: 2,
			es: []string{"— 2 entradas anteriores —"}, en: []string{"— 2 earlier entries —"}},
		{name: "stopped", view: View{Chat: chatOf(started, chat.Event{Type: chat.TurnEnded, Result: chat.Stopped})},
			es: []string{"Frenado."}, en: []string{"Stopped."}},
		{name: "done", view: View{Chat: chatOf(started, done)}},
	}
	en := words.New("en")
	for _, c := range cases {
		mustContain(t, paint(es, c.view, c.from)+"\n", c.es...)
		mustContain(t, paint(en, c.view, c.from)+"\n", c.en...)
	}

	troubles := []struct {
		trouble chat.Trouble
		es, en  []string
	}{
		{chat.TroubleLimit, []string{"Límite de uso", "Esperá un rato o cambiá de modelo con /model."},
			[]string{"Usage limit", "Wait a while or switch models with /model."}},
		{chat.TroubleLogin, []string{"Login: faltan las credenciales, están mal o vencieron", "Entrá con /login y mandá el mensaje de nuevo."},
			[]string{"Login: the credentials are missing, wrong or expired", "Sign in with /login and send the message again."}},
		{chat.TroubleServer, []string{"Falló el proveedor", "Mandá el mensaje de nuevo; si sigue fallando, cambiá de modelo con /model."},
			[]string{"The provider failed", "Send the message again; if it keeps failing, switch models with /model."}},
		{chat.TroubleCut, []string{"Se cortó la conexión o el motor", "Mandá el mensaje de nuevo."},
			[]string{"The connection dropped or the engine stopped", "Send the message again."}},
		{chat.TroubleTooLong, []string{"Demasiado largo: la charla o la respuesta no entran", "Usá /compact o achicá el pedido; o empezá otra charla: salí con /exit y abrí nxy shell."},
			[]string{"Too long: the chat or the answer does not fit", "Use /compact or ask for less; or start a new chat: leave with /exit and run nxy shell."}},
		{chat.TroubleOther, []string{"Error", "Mandá el mensaje de nuevo; si se repite, probá otro modelo con /model."},
			[]string{"Error", "Send the message again; if it happens again, try another model with /model."}},
	}
	for _, c := range troubles {
		for _, in := range []struct {
			w     *words.Words
			wants []string
		}{{es, c.es}, {en, c.en}} {
			v := View{Chat: chatOf(started, chat.Event{Type: chat.TurnEnded, Result: chat.Failed, Trouble: c.trouble, Text: "why"})}
			mustContain(t, paint(in.w, v, 0), in.wants...)
			if got, want := Explain(in.w, c.trouble, "why"), in.wants[0]+": why\n"+in.wants[1]; got != want {
				t.Errorf("Explain: %q, want %q", got, want)
			}
		}
	}

	// the same options, in the same order, in both
	for _, covers := range []chat.Covers{chat.CoversProject, chat.CoversFile, chat.CoversCommand, chat.CoversCall, chat.CoversOnce} {
		q := chat.Ask{Kind: chat.AskPermission, Covers: covers}
		if a, b := len(Choices(es, q)), len(Choices(en, q)); a != b {
			t.Errorf("%v: %d options in es, %d in en", covers, a, b)
		}
	}

	// Close draws with the words of the painter
	got := (&Painter{Words: en}).Close(chatOf(started, chat.Event{Type: chat.TurnEnded, Result: chat.Stopped}), 80)
	mustContain(t, got, "Stopped.")
}
