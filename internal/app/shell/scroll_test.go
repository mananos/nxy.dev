package shell

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
)

// The keys and the wheel that move what is seen.
const (
	wheelUp   = "\x1b[<64;10;5M"
	wheelDown = "\x1b[<65;10;5M"
	pageUp    = "\x1b[5~"
	pageDown  = "\x1b[6~"
	endKey    = "\x1b[F"
	homeKey   = "\x1b[H"
)

// until waits for what is seen to be ok, and returns it.
func (w *world) until(what string, ok func(seen string) bool) string {
	w.t.Helper()
	for end := time.Now().Add(wait); ; time.Sleep(5 * time.Millisecond) {
		seen := w.screen.visible()
		if ok(seen) {
			return seen
		}
		if time.Now().After(end) {
			w.t.Fatalf("not seen: %s:\n%s", what, seen)
		}
	}
}

func top(seen string) string {
	first, _, _ := strings.Cut(strings.TrimLeft(seen, "\n "), "\n") // under the margin
	return strings.TrimRight(first, " │┃")                          // without the position bar
}

// below is what goes from the box down.
func below(seen string) string { return seen[max(strings.LastIndex(seen, "╭─"), 0):] }

// long is a conversation that does not fit on the screen, with a turn going on.
func long(w *world) {
	w.t.Helper()
	var b strings.Builder
	for i := 1; i <= 80; i++ {
		fmt.Fprintf(&b, "\nrenglón %02d", i)
	}
	w.happen(chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.User, Text: "pregunta"},
		chat.Event{Type: chat.Text, ID: "t", Delta: b.String()})
	w.sees("renglón 80")
}

func TestShellScroll(t *testing.T) {
	t.Run("up it does not jump, counts what is new and end goes back", func(t *testing.T) {
		w := start(t)
		long(w)
		bottom := w.screen.visible()

		w.type_(wheelUp)
		wheeled := w.until("the wheel goes up", func(s string) bool { return !strings.Contains(s, "renglón 80") })
		if !strings.Contains(wheeled, "renglón 77") {
			t.Fatalf("not three rows up:\n%s", wheeled)
		}
		w.type_(wheelDown)
		w.until("the wheel goes down", func(s string) bool { return s == bottom })

		w.type_(pageUp + pageUp)
		up := w.until("two pages up", func(s string) bool { return !strings.Contains(s, "renglón 60") })
		if strings.Contains(up, "nuevo") {
			t.Fatalf("nothing is new yet:\n%s", up)
		}
		w.happen(chat.Event{Type: chat.Text, ID: "t", Delta: "\nagregado 1\nagregado 2\nagregado 3"})
		told := w.until("what is new", func(s string) bool { return strings.Contains(s, "3 renglones nuevos") })
		if top(told) != top(up) || !strings.Contains(told, "End") {
			t.Fatalf("it jumped, or the key is not told: %q and %q\n%s", top(up), top(told), told)
		}
		w.happen(chat.Event{Type: chat.Text, ID: "t", Delta: "\nagregado 4"})
		w.until("one more", func(s string) bool { return strings.Contains(s, "4 renglones nuevos") })

		w.type_(endKey)
		back := w.until("end goes down", func(s string) bool { return strings.Contains(s, "agregado 4") })
		if strings.Contains(back, "nuevos") {
			t.Fatalf("still told:\n%s", back)
		}
		// down again it follows
		w.happen(chat.Event{Type: chat.Text, ID: "t", Delta: "\nagregado 5"})
		w.sees("agregado 5")
	})

	t.Run("page down gets to the end, and end with something written is of the box", func(t *testing.T) {
		w := start(t)
		long(w)
		w.type_(pageUp)
		w.until("up", func(s string) bool { return !strings.Contains(s, "renglón 80") })
		w.type_("ab" + homeKey + endKey + "c")
		written := w.until("written at the end", func(s string) bool { return strings.Contains(s, "> abc") })
		if strings.Contains(written, "renglón 80") {
			t.Fatalf("end moved the conversation:\n%s", written)
		}
		w.type_(pageDown)
		w.sees("renglón 80")
		w.happen(chat.Event{Type: chat.Text, ID: "t", Delta: "\nagregado"})
		w.sees("agregado")
	})

	t.Run("the place is kept by what is on it", func(t *testing.T) {
		w := start(t)
		long(w)
		w.type_(pageUp + pageUp)
		up := w.until("up", func(s string) bool { return !strings.Contains(s, "renglón 60") })
		w.screen.mu.Lock()
		w.screen.cols, w.screen.rows = 90, 20
		w.screen.shown.Resize(90, 20)
		w.screen.mu.Unlock()
		w.until("the same first row", func(s string) bool { return top(s) == top(up) && strings.Contains(s, "│>") })
	})
}

// probe is another view, of the test.
type probe struct{}

func (probe) Rows(width, height int) [][]canvas.Cell {
	return [][]canvas.Cell{canvas.Cells("vista de prueba", canvas.Style{})}
}

func TestShellPane(t *testing.T) {
	own["prueba"] = ownCommand{run: func(s *shell, _ string) { s.pane = probe{} }}
	t.Cleanup(func() { delete(own, "prueba") })

	for command, shown := range map[string]string{"/help": "Ayuda", "/prueba": "vista de prueba"} {
		t.Run(command+" is a window over the conversation, and esc goes back", func(t *testing.T) {
			w := start(t)
			long(w)
			w.type_(pageUp)
			before := w.until("up", func(s string) bool { return !strings.Contains(s, "renglón 80") })
			w.type_(command + "\r")
			w.until("the view", func(s string) bool { return strings.Contains(s, shown) && s != before })
			w.type_("\x1b")
			w.until("where it was", func(s string) bool { return s == before })
			select {
			case <-w.engine.stops:
				t.Fatal("esc stopped the turn")
			case <-time.After(100 * time.Millisecond):
			}
		})
	}

	t.Run("a question closes the view and is seen", func(t *testing.T) {
		w := start(t)
		long(w)
		w.type_(pageUp + "/prueba\r")
		w.sees("vista de prueba")
		w.happen(chat.Event{Type: chat.Question, ID: "q", Question: &chat.Ask{Kind: chat.AskConfirm, Title: "¿Seguimos?"}})
		w.sees("¿Seguimos?")
	})
}

// pageThrough pages down what is in a window until it does not move, for all of it
// to have been written.
func (w *world) pageThrough() {
	w.t.Helper()
	for range 10 {
		before := w.screen.visible()
		w.type_(pageDown)
		for end := time.Now().Add(300 * time.Millisecond); w.screen.visible() == before; time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				return
			}
		}
	}
}
