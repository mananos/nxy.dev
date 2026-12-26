package shell

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// The keys that search and that jump between messages.
const (
	ctrlF    = "\x06"
	upKey    = "\x1b[A"
	downKey  = "\x1b[B"
	escKey   = "\x1b[27u"
	ctrlUp   = "\x1b[1;5A"
	ctrlDown = "\x1b[1;5B"
	altUp    = "\x1b[1;3A"
	altDown  = "\x1b[1;3B"
)

// marked is the text of what is marked on the screen, a piece for each run of
// cells: of the one found that is current, or of the others.
func (w *world) marked(current bool) []string {
	w.screen.mu.Lock()
	defer w.screen.mu.Unlock()
	var out []string
	cols, rows := w.screen.shown.Size()
	for y := range rows {
		var run strings.Builder
		for x := range cols {
			c := w.screen.shown.Cell(y, x)
			if c.Style.Reverse && c.Style.Bold == current {
				run.WriteString(c.Text)
				continue
			}
			if run.Len() > 0 {
				out = append(out, run.String())
				run.Reset()
			}
		}
		if run.Len() > 0 {
			out = append(out, run.String())
		}
	}
	return out
}

// shows waits for all of texts to be on the screen at once.
func (w *world) shows(texts ...string) string {
	w.t.Helper()
	return w.until(strings.Join(texts, ", "), func(s string) bool {
		for _, t := range texts {
			if !strings.Contains(s, t) {
				return false
			}
		}
		return true
	})
}

// head are the first rows of what is seen that have something written.
func head(seen string) string {
	var out []string
	for _, l := range strings.Split(seen, "\n") {
		if strings.Trim(l, " ▌│┃") != "" {
			out = append(out, l)
		}
		if len(out) == 2 {
			break
		}
	}
	return strings.Join(out, "\n")
}

// answered are n messages, each with an answer that does not fit on a screen.
func turns(n int) []chat.Event {
	var out []chat.Event
	for i := 1; i <= n; i++ {
		var b strings.Builder
		for k := 1; k <= 40; k++ {
			fmt.Fprintf(&b, "\nrenglón %d-%02d", i, k)
		}
		out = append(out, chat.Event{Type: chat.TurnStarted},
			chat.Event{Type: chat.User, Text: fmt.Sprintf("pregunta %d", i)},
			chat.Event{Type: chat.Text, ID: fmt.Sprint("t", i), Delta: b.String()},
			chat.Event{Type: chat.TurnEnded, Result: chat.Done})
	}
	return out
}

func TestFind(t *testing.T) {
	talk := []chat.Event{
		{Type: chat.TurnStarted},
		{Type: chat.User, Text: "mirá la Función principal"},
		{Type: chat.Text, ID: "a", Text: "la FUNCION esa, y otra funcion más"},
		{Type: chat.TurnEnded, Result: chat.Done},
	}

	t.Run("without case or accents, from the last, and esc leaves the box", func(t *testing.T) {
		w := start(t)
		w.happen(talk...)
		w.expect("más")
		w.type_("borrador" + ctrlF + "funcion")
		w.shows("buscar", "3 de 3")
		check := func(current string, others ...string) {
			t.Helper()
			if got := w.marked(true); fmt.Sprint(got) != fmt.Sprint([]string{current}) {
				t.Errorf("current: %q\n%s", got, w.frame())
			}
			if got := w.marked(false); fmt.Sprint(got) != fmt.Sprint(others) {
				t.Errorf("others: %q\n%s", got, w.frame())
			}
		}
		check("funcion", "Función", "FUNCION")
		w.type_(upKey)
		w.shows("2 de 3")
		check("FUNCION", "Función", "funcion")
		w.type_("\r")
		w.shows("1 de 3")
		check("Función", "FUNCION", "funcion")
		w.type_(upKey)
		w.shows("3 de 3")
		w.type_(downKey)
		w.shows("1 de 3")
		w.type_(escKey)
		w.until("closed", func(s string) bool { return !strings.Contains(s, "1 de 3") && strings.Contains(s, "> borrador") })
		if got := append(w.marked(true), w.marked(false)...); len(got) != 0 {
			t.Errorf("still marked: %q", got)
		}
		w.nothingSent()
	})

	t.Run("what is folded is opened", func(t *testing.T) {
		w := start(t)
		w.happen(chat.Event{Type: chat.TurnStarted},
			chat.Event{Type: chat.Thinking, ID: "p", Text: "una brújula\nfin"},
			chat.Event{Type: chat.ToolStarted, ID: "t", Tool: "bash", Action: chat.ActionRun, Input: json.RawMessage(`{"command":"ls"}`)},
			chat.Event{Type: chat.ToolEnded, ID: "t", Text: "aguja\ndos\ntres\ncuatro\ncinco"},
			chat.Event{Type: chat.TurnEnded, Result: chat.Done})
		w.expect("cinco")
		w.type_(ctrlF + "aguja")
		w.shows("1 de 1", "  aguja")
		w.type_(escKey)
		w.until("it stays opened", func(s string) bool { return !strings.Contains(s, "1 de 1") && strings.Contains(s, "  aguja") })
		w.type_(ctrlF + "brujula")
		w.shows("1 de 1", "una brújula")
	})

	t.Run("in what is not shown of a resumed chat", func(t *testing.T) {
		e := newEngine()
		w := startWith(t, e, Config{Chat: saved{e, said("vieja", 8)}, Resumed: true})
		w.expect("vieja-respuesta-8")
		w.type_(ctrlF + "vieja-pregunta-1")
		w.shows("1 de 1", "▌  vieja-pregunta-1")
	})

	t.Run("nothing found", func(t *testing.T) {
		w := start(t)
		w.happen(talk...)
		w.expect("más")
		w.type_(ctrlF + "zanahoria")
		w.shows("sin resultados")
		w.type_(upKey + "\r")
		w.shows("sin resultados")
		w.nothingSent()
	})

	t.Run("while it works it stays on what was found, and esc does not stop", func(t *testing.T) {
		w := start(t)
		long(w)
		w.type_(ctrlF + "renglon 03")
		w.shows("1 de 1", "renglón 03")
		w.happen(chat.Event{Type: chat.Text, ID: "t", Delta: "\nrenglón 03 bis"})
		w.shows("1 de 2", "renglón 03")
		w.type_(escKey)
		seen := w.until("closed", func(s string) bool { return !strings.Contains(s, "1 de 2") })
		if !strings.Contains(seen, "renglón 03") || strings.Contains(seen, "renglón 80") {
			t.Fatalf("it did not stay there:\n%s", seen)
		}
		select {
		case <-w.engine.stops:
			t.Fatal("esc stopped the turn")
		case <-time.After(100 * time.Millisecond):
		}
	})

	t.Run("a question closes it", func(t *testing.T) {
		w := start(t)
		w.happen(talk...)
		w.expect("más")
		w.type_("borrador" + ctrlF + "funcion")
		w.shows("3 de 3")
		w.happen(chat.Event{Type: chat.Question, ID: "q", Question: &chat.Ask{Kind: chat.AskConfirm, Title: "¿Seguimos?"}})
		w.until("the question", func(s string) bool {
			return strings.Contains(s, "¿Seguimos?") && !strings.Contains(s, "3 de 3") && !strings.Contains(s, "borrador")
		})
	})
}

func TestJump(t *testing.T) {
	// on waits for the message of turn n to be on top.
	on := func(w *world, n int) {
		w.t.Helper()
		w.until(fmt.Sprintf("message %d on top", n), func(s string) bool {
			return strings.Contains(head(s), fmt.Sprintf("pregunta %d", n))
		})
	}

	t.Run("to the one before and after, and past the last to the end", func(t *testing.T) {
		w := start(t)
		w.happen(turns(3)...)
		w.sees("renglón 3-40")
		w.type_("borrador" + ctrlUp)
		on(w, 3)
		w.type_(altUp)
		on(w, 2)
		w.type_(ctrlUp + ctrlUp)
		on(w, 1)
		w.type_(ctrlDown)
		on(w, 2)
		w.type_(altDown)
		on(w, 3)
		w.type_(ctrlDown)
		w.shows("renglón 3-40", "> borrador")
		w.happen(chat.Event{Type: chat.Notice, Text: "después"})
		w.shows("después") // it follows the end again
	})

	t.Run("what was not seen is still told", func(t *testing.T) {
		w := start(t)
		w.happen(turns(2)...)
		w.sees("renglón 2-40")
		w.type_(ctrlUp + ctrlUp)
		on(w, 1)
		w.happen(chat.Event{Type: chat.Notice, Text: "después"})
		w.shows("2 renglones nuevos")
		w.type_(ctrlDown)
		on(w, 2)
		w.shows("renglones nuevos")
	})

	t.Run("back to what is not shown of a resumed chat", func(t *testing.T) {
		e := newEngine()
		w := startWith(t, e, Config{Chat: saved{e, said("vieja", 30)}, Resumed: true})
		w.expect("vieja-respuesta-30")
		w.type_(strings.Repeat(ctrlUp, 40))
		w.shows("▌  vieja-pregunta-1  ")
	})
}
