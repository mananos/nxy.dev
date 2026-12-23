package render

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// screen is a terminal that only knows what the painter is allowed to send. Rows
// that scrolled off cannot be reached again, and anything else is a failure.
type screen struct {
	t             *testing.T
	width, height int
	rows          [][]string
	row, col      int
	noWrap        bool
}

func newScreen(t *testing.T, width, height int) *screen {
	return &screen{t: t, width: width, height: height, rows: [][]string{nil}}
}

func (s *screen) top() int { return max(0, len(s.rows)-s.height) }

func (s *screen) newline() {
	s.row++
	if s.row == len(s.rows) {
		s.rows = append(s.rows, nil)
	}
}

func (s *screen) write(out string) {
	s.t.Helper()
	for i := 0; i < len(out); {
		switch c := out[i]; {
		case c == '\r':
			s.col = 0
			i++
		case c == '\n':
			s.newline()
			i++
		case c == 0x1b:
			j := i + 2
			for j < len(out) && (out[j] < 0x40 || out[j] > 0x7e) {
				j++
			}
			if out[i+1] != '[' || j >= len(out) {
				s.t.Fatalf("unknown escape in %q", out[i:])
			}
			arg, final := out[i+2:j], out[j]
			n, _ := strconv.Atoi(arg)
			switch {
			case final == 'm':
			case final == 'A':
				if s.row-n < s.top() {
					s.t.Fatalf("moves up into the scrollback")
				}
				s.row -= n
			case final == 'C':
				s.col += n
			case final == 'J':
				s.rows = s.rows[:s.row+1]
				s.rows[s.row] = s.rows[s.row][:min(s.col, len(s.rows[s.row]))]
			case arg == "?7" && (final == 'l' || final == 'h'):
				s.noWrap = final == 'l'
			default:
				s.t.Fatalf("unknown sequence %q%c", arg, final)
			}
			i = j + 1
		default:
			r, size := utf8.DecodeRuneInString(out[i:])
			if r < 0x20 || r >= 0x7f && r < 0xa0 {
				s.t.Fatalf("control %U reaches the terminal", r)
			}
			s.put(out[i : i+size])
			i += size
		}
	}
}

func (s *screen) put(g string) {
	w := Width(g)
	if w == 0 {
		if s.col > 0 && s.col <= len(s.rows[s.row]) {
			s.rows[s.row][s.col-1] += g
		}
		return
	}
	if s.col+w > s.width {
		if s.noWrap {
			return
		}
		s.col = 0
		s.newline()
	}
	for len(s.rows[s.row]) < s.col+w {
		s.rows[s.row] = append(s.rows[s.row], " ")
	}
	s.rows[s.row][s.col] = g
	for k := 1; k < w; k++ {
		s.rows[s.row][s.col+k] = ""
	}
	s.col += w
}

func (s *screen) text() string {
	var out []string
	for _, r := range s.rows {
		out = append(out, strings.TrimRight(strings.Join(r, ""), " "))
	}
	return strings.TrimRight(strings.Join(out, "\n"), "\n")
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
		s := newScreen(t, 60, 100)
		p := &Painter{}
		s.write(p.Paint(View{Chat: c, Width: 60, Height: 100}))
		want := `
> hola

Título

• uno fuerte y x := 1
• dos

  func main() {}
fin **a medio

● bash ls -la ✓
  … 4 líneas antes
  5
  6
  7
  8
  9

>
modelo sin informar · effort sin informar · contexto sin
informar · gasto sin informar`
		if got := s.text(); got != strings.TrimPrefix(want, "\n") {
			t.Errorf("got:\n%s", got)
		}
	})

	t.Run("narrow", func(t *testing.T) {
		var c chat.Chat
		apply(&c, chat.Event{Type: chat.TurnStarted},
			chat.Event{Type: chat.Text, ID: "1.0", Text: "- alfa beta gamma delta\n漢字漢字漢字漢字\nabcdefghijklmnopqrstuvwxyz"},
			chat.Event{Type: chat.TurnEnded, Result: chat.Done})
		s := newScreen(t, 12, 100)
		p := &Painter{}
		s.write(p.Paint(View{Chat: c, Width: 12, Height: 100}))
		mustContain(t, s.text(), "• alfa beta\n  gamma\n  delta\n漢字漢字漢字\n漢字\nabcdefghijkl\nmnopqrstuvwx\nyz\n")
	})

	t.Run("footer", func(t *testing.T) {
		f := chat.Chat{Model: "casa/otro/chico", Effort: "low",
			Context: &chat.ContextUse{Used: ptr(12000), Window: ptr(200000)},
			Usage:   chat.Spend{Cost: ptr(0.5)}}
		draw := func(c chat.Chat) string {
			s := newScreen(t, 120, 100)
			s.write((&Painter{}).Paint(View{Chat: c, Width: 120, Height: 100}))
			return s.text()
		}
		mustContain(t, draw(f), "casa · otro/chico · effort low · contexto 12k/200k (6%) · gasto $0.50")
		f.Usage.Partial = true
		f.Context = &chat.ContextUse{Window: ptr(200000)}
		mustContain(t, draw(f), "contexto máx. 200k · gasto al menos $0.50")
		f.Items = []chat.Item{{Kind: chat.KindText, Text: "hola"}}
		mustContain(t, draw(f), "contexto sin informar (máx. 200k)", "gasto al menos $0.50")
		f.Usage = chat.Spend{Cost: ptr(0.0)}
		mustContain(t, draw(f), "gasto $0.00")
	})

	t.Run("the footer says only what is known", func(t *testing.T) {
		draw := func(noAsk bool, model string, events ...chat.Event) string {
			c := chat.Chat{Model: model}
			apply(&c, events...)
			s := newScreen(t, 120, 100)
			s.write((&Painter{}).Paint(View{Chat: c, Width: 120, Height: 100, NoAsk: noAsk}))
			return s.text()
		}
		started := chat.Event{Type: chat.TurnStarted}
		done := chat.Event{Type: chat.TurnEnded, Result: chat.Done}
		said := chat.Event{Type: chat.Text, ID: "1.0", Text: "hola"}

		if got := draw(false, ""); got != "\n>" {
			t.Errorf("on opening: %q", got)
		}
		if got := draw(true, ""); got != "\n>\nno pide permisos" {
			t.Errorf("on opening without asking: %q", got)
		}
		if got := draw(false, "casa/chico"); got != "\n>\ncasa · chico" {
			t.Errorf("only the model: %q", got)
		}
		if got := draw(false, "casa/chico", started, said); strings.Contains(got, "sin informar") {
			t.Errorf("while the first answer goes on:\n%s", got)
		}
		midTurn := draw(false, "casa/chico", started,
			chat.Event{Type: chat.ToolStarted, ID: "t", Tool: "bash", Input: json.RawMessage(`{"command":"ls"}`)})
		if strings.Contains(midTurn, "contexto") || !strings.Contains(midTurn, "gasto sin informar") {
			t.Errorf("with a tool, in the first turn:\n%s", midTurn)
		}
		mustContain(t, draw(false, "casa/chico", started, said, done),
			"\ncasa · chico · effort sin informar · contexto sin informar · gasto sin informar")
		mustContain(t, draw(false, "", started,
			chat.Event{Type: chat.ToolStarted, ID: "t", Tool: "bash", Input: json.RawMessage(`{"command":"ls"}`)}, done),
			"\nmodelo sin informar · effort sin informar · contexto sin informar · gasto sin informar")
		failed := draw(false, "casa/chico", started, chat.Event{Type: chat.User, Text: "x"},
			chat.Event{Type: chat.TurnEnded, Result: chat.Failed, Text: "mal"})
		if strings.Contains(failed, "sin informar") || !strings.HasSuffix(failed, "\ncasa · chico") {
			t.Errorf("after a turn that failed:\n%s", failed)
		}
	})

	t.Run("notices", func(t *testing.T) {
		var c chat.Chat
		apply(&c, chat.Event{Type: chat.Notice, Level: "note", Text: "uso propio"},
			chat.Event{Type: chat.Notice, Level: "warning", Text: "ojo"},
			chat.Event{Type: chat.Notice, Level: "error", Text: "mal"})
		got := (&Painter{}).Paint(View{Chat: c, Width: 80, Height: 100})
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
			chat.TroubleLogin:   "Entrá con tu cuenta y mandá el mensaje de nuevo",
			chat.TroubleOther:   "/model",
		} {
			for where, c := range failed(trouble, "se rompió") {
				got := (&Painter{}).Paint(View{Chat: c, Width: 200, Height: 100})
				for _, old := range []string{"/modelo", "/ayuda", "/sesiones", "/titulo", "/salir"} {
					if strings.Contains(got, old) {
						t.Errorf("%s, %s: %s is named in %q", trouble, where, old, got)
					}
				}
				for _, want := range []string{TroubleWords(trouble), "se rompió", todo} {
					if n := strings.Count(got, want); n != 1 {
						t.Errorf("%s, %s: %q is %d times in %q", trouble, where, want, n, got)
					}
				}
			}
		}
	})

	t.Run("one that brings its own instructions gets no other", func(t *testing.T) {
		for where, c := range failed(chat.TroubleOther, "falta el modelo.\nElegí otro con /model.") {
			got := (&Painter{}).Paint(View{Chat: c, Width: 200, Height: 100})
			if strings.Count(got, "/model") != 1 || strings.Contains(got, "Mandá") {
				t.Errorf("%s: %q", where, got)
			}
		}
	})

	t.Run("a command to run is one row, however long", func(t *testing.T) {
		command := "VARIABLE='/una carpeta/" + strings.Repeat("larga ", 20) + "' entrar"
		for where, c := range failed(chat.TroubleLogin, "sin cuenta\n\t"+command) {
			got := (&Painter{}).Paint(View{Chat: c, Width: 30, Height: 100})
			if !strings.Contains(got, "\r\n"+command+"\r\n") {
				t.Errorf("%s: %q", where, got)
			}
		}
	})

	t.Run("a command of a warning is one row, however long", func(t *testing.T) {
		command := "instalar " + strings.Repeat("paquete ", 20) + "fin"
		var c chat.Chat
		apply(&c, chat.Event{Type: chat.Notice, Level: "warning", Text: "falta algo:\n" + chat.Command + command + "\ndespués"})
		got := (&Painter{}).Paint(View{Chat: c, Width: 30, Height: 100})
		if !strings.Contains(got, "\r\n"+command+"\r\n") {
			t.Errorf("%q", got)
		}
		mustContain(t, got, "\x1b[33mfalta algo:\x1b[0m", "\x1b[33mdespués\x1b[0m")
	})

	t.Run("a hint of many lines", func(t *testing.T) {
		s := newScreen(t, 80, 100)
		s.write((&Painter{}).Paint(View{Width: 80, Height: 100, Hint: "no anduvo\n\tentrar ya\nprobá de nuevo"}))
		mustContain(t, s.text(), "no anduvo\nentrar ya\nprobá de nuevo")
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
		p := &Painter{}
		s.write(p.Paint(View{Chat: c, Width: 80, Height: 100, NoAsk: true, Hint: "una pista", Text: "uno\ndos", Cursor: 1,
			Ask: &AskView{ID: "q"}}))
		mustContain(t, s.text(), "ojo", "Se compactó la charla", "Permiso para edit", "Reintento 2 de 3",
			"falló el proveedor", "en cola: después esto", "una pista", "> uno\n  dos", "no pide permisos")
		if row := strings.Join(s.rows[s.row], ""); row != "> uno" || s.col != 3 {
			t.Errorf("cursor at %q col %d", row, s.col)
		}
		apply(&c, chat.Event{Type: chat.Answered, ID: "q", Answer: &chat.Answer{Confirmed: ptr(false), Value: "no quiero"}},
			chat.Event{Type: chat.Compacting})
		s.write(p.Paint(View{Chat: c, Width: 80, Height: 100}))
		mustContain(t, s.text(), "● edit a.go ✗ no lo permitiste\n  no quiero", "Compactando")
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
		v := View{Chat: c, Width: 80, Height: 100}
		if current != "" {
			v.Ask = &AskView{ID: current}
		}
		s := newScreen(t, 80, 100)
		s.write((&Painter{}).Paint(v))
		out, _, _ := strings.Cut(s.text(), "\nmodelo sin informar")
		return out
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

		// waiting: in place of the row of its tool, once
		got := paint(c, "qa")
		mustContain(t, got, "> x\n\nPermiso para bash\n  rm a\n\n● bash rm b …", "1. sí")
		lacks(t, got, "● bash rm a", "Permiso para bash\n  rm b", "Trabajando", "¿Permitir")
		if n := strings.Count(got, "rm a"); n != 1 {
			t.Errorf("the command is %d times:\n%s", n, got)
		}

		// allowed: only the row of the tool, and the next one is asked
		apply(&c, answered("qa", chat.Answer{Confirmed: ptr(true)}))
		got = paint(c, "qb")
		mustContain(t, got, "● bash rm a …\n\nPermiso para bash\n  rm b")
		lacks(t, got, "→", "● bash rm b", "Trabajando")

		apply(&c, answered("qb", chat.Answer{Confirmed: ptr(false), Value: "es peligroso"}),
			chat.Event{Type: chat.ToolEnded, ID: "a", Text: "listo"},
			chat.Event{Type: chat.ToolEnded, ID: "b", Text: "La persona no dio permiso", Failed: true})
		got = paint(c, "")
		mustContain(t, got, "● bash rm a ✓\n  listo", "● bash rm b ✗ no lo permitiste\n  es peligroso", "Trabajando")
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
		mustContain(t, got, "● bash rm a cancelada")
		lacks(t, got, "falló", "Permiso", "no dio permiso")
	})

	t.Run("a permission without a tool to show", func(t *testing.T) {
		var c chat.Chat
		apply(&c, chat.Event{Type: chat.TurnStarted}, permit("qa", "a"))
		mustContain(t, paint(c, "qa"), "Permiso para bash\n  rm a")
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
		mustContain(t, got, "● read a.go ✓\n\n● grep x ✓\n\n● read no.go ✗ falló\n  no existe",
			"● edit a.go ✓ +3 −1\n\n● write b.go ✓\n\n● edit vieja.go ✓\n  de una sesión vieja")
		lacks(t, got, "CONTENIDO", "HALLADO", "EDITADO", "ESCRITO", "A MEDIAS")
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
			p := &Painter{}
			s.write(p.Paint(View{Chat: c, Width: 80, Height: 100}))
			s.write(p.Paint(View{Chat: c, Width: 80, Height: 100}))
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
		s.write((&Painter{}).Paint(View{Chat: c, Width: 90, Height: 200, Text: "borrador", Ask: &view}))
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
	s.write((&Painter{}).Paint(View{Chat: narrow, Width: 30, Height: 200, Ask: &AskView{ID: "q"}}))
	mustContain(t, strings.NewReplacer("\n", "", " ", "").Replace(s.text()), "sóloestearchivo,"+file)

	// nor does its name give the terminal orders or hide part of it
	got = draw(chat.Ask{Kind: chat.AskPermission, Title: "edit", Message: `{}`, Covers: chat.CoversFile, File: "/a\x1b]oculto\a.go"}, AskView{})
	mustContain(t, got, "oculto", ".go")
	// nor does it draw a row that looks like one more option
	got = draw(chat.Ask{Kind: chat.AskPermission, Title: "edit", Message: `{}`, Covers: chat.CoversFile, File: "/tmp/x\n  3. no\t"}, AskView{})
	mustContain(t, got, `sólo este archivo, "/tmp/x\n  3. no\t"`)
	if n := strings.Count(got, "\n  3. "); n != 1 {
		t.Errorf("%d rows look like the third option:\n%s", n, got)
	}

	mustContain(t, permission("write", `{"path":"a.go","content":"uno\n\u001b[2Jdos\ntres"}`),
		"Permiso para write", "a.go", "uno\n", "dos\n", "tres", "todas las ediciones", "> borrador")
	mustContain(t, permission("edit", `{"path":"a.go","edits":[{"oldText":"viejo","newText":"nuevo"}]}`),
		"a.go", "viejo", "nuevo", "todas las ediciones")
	mustContain(t, permission("bash", "rm x\nrm y"), "rm x\n", "rm y", "sólo este comando")
	mustContain(t, permission("otra", `{"n":12345678901234567}`), "12345678901234567", "sólo esta herramienta con esta misma entrada")

	// what is going to run is never hidden, and still gives the terminal no order:
	// the screen of the test fails on any
	for _, hidden := range []string{
		"echo \x1b]; rm -rf ~; echo \a", "echo \x1bP rm -rf ~ \x1b\\", "echo \x1b[8m rm -rf ~", "echo \r rm -rf ~", "echo \u202e rm -rf ~",
	} {
		mustContain(t, permission("bash", hidden), "rm -rf ~", `echo \`)
		input, _ := json.Marshal(map[string]string{"path": "a.sh", "content": hidden})
		mustContain(t, permission("write", string(input)), "rm -rf ~", `echo \`)
	}

	// a command that names a file with keys: only yes or no, and it says why
	got = draw(chat.Ask{Kind: chat.AskPermission, Title: "bash", Message: "cat .env", Covers: chat.CoversOnce, Secret: ".env"}, AskView{})
	mustContain(t, got, "nombra un archivo con claves: .env", "1. sí", "2. no, y decir por qué")
	if strings.Contains(got, "en esta charla") || strings.Contains(got, "3. ") {
		t.Errorf("offers what cannot be given:\n%s", got)
	}

	// a blocked tool did not fail, and says why however narrow the screen
	why := "nxy bloqueó esta herramienta: " + strings.Repeat("muy ", 20) + "secreto"
	var blocked chat.Chat
	apply(&blocked, chat.Event{Type: chat.TurnStarted},
		chat.Event{Type: chat.ToolStarted, ID: "t", Tool: "read", Input: json.RawMessage(`{"path":".env"}`)},
		chat.Event{Type: chat.ToolEnded, ID: "t", Text: why, Failed: true, Blocked: true})
	n := newScreen(t, 30, 200)
	n.write((&Painter{}).Paint(View{Chat: blocked, Width: 30, Height: 200}))
	mustContain(t, n.text(), "bloqueada", "secreto")
	if strings.Contains(n.text(), "falló") {
		t.Errorf("a blocked tool says it failed:\n%s", n.text())
	}

	got = draw(chat.Ask{Kind: chat.AskSelect, Title: "Cuál", Options: []string{"alfa", "beta"}}, AskView{Selected: 2})
	mustContain(t, got, "1. alfa", "2. beta", "Elegida: 2. beta")
	got = draw(chat.Ask{Kind: chat.AskPermission, Title: "bash", Message: "x"}, AskView{Reason: true, Text: "porque no", Cursor: 9})
	mustContain(t, got, "Motivo", "> porque no")
	if strings.Contains(got, "borrador") {
		t.Errorf("the box shows while the reason is written:\n%s", got)
	}

	// a message being written: it goes to the queue and nothing is marked
	for _, ask := range []chat.Ask{
		{Kind: chat.AskPermission, Title: "bash", Message: "x"},
		{Kind: chat.AskConfirm, Title: "Seguro"},
		{Kind: chat.AskSelect, Title: "Cuál", Options: []string{"alfa", "beta"}},
	} {
		got = draw(ask, AskView{Message: true})
		mustContain(t, got, "Enter lo deja en cola", "la pregunta sigue abierta", "> borrador")
		if strings.Contains(got, "→ ") || strings.Contains(got, "Elegida") || strings.Contains(got, "El número") {
			t.Errorf("%s: it still looks like choosing:\n%s", ask.Kind, got)
		}
	}
}

func TestPainter(t *testing.T) {
	t.Run("streaming", func(t *testing.T) {
		var c chat.Chat
		s := newScreen(t, 40, 8)
		p := &Painter{}
		paint := func(width int) {
			s.width = width
			s.write(p.Paint(View{Chat: c, Width: width, Height: 8, Text: "borrador", Cursor: 8}))
		}
		apply(&c, chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.User, Text: "contá"})
		paint(40)
		for i := 1; i <= 30; i++ {
			apply(&c, chat.Event{Type: chat.Text, ID: "1.0", Delta: fmt.Sprintf("renglón %d\n", i)})
			paint(40)
		}
		// what no longer fits is already in the history
		mustContain(t, s.text(), "> contá", "renglón 1\n", "renglón 30", "> borrador")
		apply(&c, chat.Event{Type: chat.TurnEnded, Result: chat.Done})
		paint(40)
		paint(30)
		got := s.text()
		for i := 1; i <= 30; i++ {
			if n := strings.Count(got+"\n", fmt.Sprintf("renglón %d\n", i)); n != 1 {
				t.Fatalf("line %d is drawn %d times:\n%s", i, n, got)
			}
		}
		if strings.Count(got, "> borrador") != 1 || strings.Count(got, "> contá") != 1 {
			t.Errorf("redraw leaves copies:\n%s", got)
		}
	})

	t.Run("a notice in the middle of an answer", func(t *testing.T) {
		var c chat.Chat
		s := newScreen(t, 40, 20)
		p := &Painter{}
		paint := func(events ...chat.Event) {
			apply(&c, events...)
			s.write(p.Paint(View{Chat: c, Width: 40, Height: 20}))
		}
		paint(chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.Text, ID: "1.0", Delta: "antes"})
		paint(chat.Event{Type: chat.Notice, Level: "warning", Text: "ojo"})
		paint(chat.Event{Type: chat.Text, ID: "1.0", Delta: " y después"})
		mustContain(t, s.text(), "antes y después", "ojo")
	})

	t.Run("a line longer than the screen", func(t *testing.T) {
		var c chat.Chat
		s := newScreen(t, 20, 6)
		p := &Painter{}
		apply(&c, chat.Event{Type: chat.TurnStarted})
		for range 40 {
			apply(&c, chat.Event{Type: chat.Text, ID: "1.0", Delta: "palabra "})
			s.write(p.Paint(View{Chat: c, Width: 20, Height: 6, Text: strings.Repeat("a\n", 20), Cursor: 0}))
		}
		apply(&c, chat.Event{Type: chat.TurnEnded, Result: chat.Done})
		s.write(p.Paint(View{Chat: c, Width: 20, Height: 6}))
		if n := strings.Count(s.text(), "palabra"); n != 40 {
			t.Errorf("%d words:\n%s", n, s.text())
		}
	})

	t.Run("a permission that does not fit", func(t *testing.T) {
		var c chat.Chat
		var command []string
		for i := range 30 {
			command = append(command, fmt.Sprintf("paso %d", i))
		}
		apply(&c, chat.Event{Type: chat.TurnStarted},
			chat.Event{Type: chat.ToolStarted, ID: "t", Tool: "bash", Action: chat.ActionRun, Input: json.RawMessage(`{"command":"largo"}`)},
			chat.Event{Type: chat.Question, ID: "q", Question: &chat.Ask{
				Kind: chat.AskPermission, Title: "bash", Message: strings.Join(command, "\n"), Tool: "t", Covers: chat.CoversCommand}})
		s := newScreen(t, 60, 14)
		p := &Painter{}
		view := func(current string) {
			v := View{Chat: c, Width: 60, Height: 14}
			if current != "" {
				v.Ask = &AskView{ID: current}
			}
			s.write(p.Paint(v))
		}
		view("q")
		view("q")
		mustContain(t, s.text(), "Permiso para bash", "paso 0\n", "paso 29", "¿Permitir bash paso 0?")
		apply(&c, chat.Event{Type: chat.Answered, ID: "q", Answer: &chat.Answer{Confirmed: ptr(true)}})
		view("")
		apply(&c, chat.Event{Type: chat.ToolEnded, ID: "t"}, chat.Event{Type: chat.TurnEnded, Result: chat.Done})
		view("")
		got := s.text()
		mustContain(t, got, "● bash largo ✓")
		if strings.Count(got, "Permiso para bash") != 1 || strings.Count(got, "paso 29") != 1 || strings.Contains(got, "→") {
			t.Errorf("the permission is repeated:\n%s", got)
		}
	})

	t.Run("close and reset", func(t *testing.T) {
		var c chat.Chat
		apply(&c, chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.Text, ID: "1.0", Text: "a medias"})
		s := newScreen(t, 40, 20)
		p := &Painter{}
		s.write(p.Paint(View{Chat: c, Width: 40, Height: 20}))
		s.write(p.Close(c, 40))
		if got := strings.Trim(s.text(), "\n"); got != "a medias" || s.col != 0 {
			t.Errorf("got %q at col %d", got, s.col)
		}
		p.Reset()
		s.write(p.Paint(View{Chat: c, Width: 40, Height: 20}))
		if strings.Count(s.text(), "a medias") != 2 {
			t.Errorf("after Reset:\n%s", s.text())
		}
	})

	t.Run("NO_COLOR", func(t *testing.T) {
		c := chat.Chat{Items: []chat.Item{{Kind: chat.KindText, Text: "# t\n`c`"}, {Kind: chat.KindNotice, Level: "error", Text: "mal"}}}
		color := (&Painter{}).Paint(View{Chat: c, Width: 40, Height: 20, NoAsk: true})
		plain := (&Painter{NoColor: true}).Paint(View{Chat: c, Width: 40, Height: 20, NoAsk: true})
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
	p := &Painter{}
	s.write(p.Paint(View{Chat: c, Width: 30, Height: 200, Text: evil, Cursor: 3, Hint: evil}))
	apply(&c, chat.Event{Type: chat.TurnEnded, Result: chat.Failed, Text: evil})
	s.write(p.Paint(View{Chat: c, Width: 30, Height: 200}))
	s.write(p.Close(c, 30))
}
