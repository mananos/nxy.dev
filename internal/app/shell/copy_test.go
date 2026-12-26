package shell

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// Copy of a screen that nobody looks at the clipboard of.
func (s *screen) Copy(string) error { return nil }

// board is a screen whose clipboard is looked at.
type board struct {
	*screen
	got  chan string
	mu   *sync.Mutex
	fail *error
}

func (b board) Copy(text string) error {
	b.mu.Lock()
	err := *b.fail
	b.mu.Unlock()
	if err == nil {
		b.got <- text
	}
	return err
}

func (b board) broken(err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	*b.fail = err
}

func startCopy(t *testing.T, cols, rows int) (*world, board) {
	t.Helper()
	w := &world{
		t:      t,
		screen: &screen{input: make(chan []byte), cols: cols, rows: rows},
		engine: newEngine(),
		done:   make(chan error, 1),
	}
	b := board{w.screen, make(chan string, 10), &sync.Mutex{}, new(error)}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() {
		w.done <- Run(ctx, Config{Screen: b, Chat: w.engine, Words: words.New("es"), NoColor: true, Guard: -1,
			Project: "tienda"})
	}()
	return w, b
}

func (b board) copied(t *testing.T) string {
	t.Helper()
	select {
	case got := <-b.got:
		return got
	case <-time.After(wait):
		t.Fatalf("nothing was copied:\n%s", b.visible())
		return ""
	}
}

func (b board) copiedNothing(t *testing.T) {
	t.Helper()
	select {
	case got := <-b.got:
		t.Fatalf("copied %q", got)
	case <-time.After(150 * time.Millisecond):
	}
}

// spot is a cell of the screen, from 0.
type spot struct{ col, row int }

// find waits for text to be seen and returns where it starts.
func (w *world) find(text string) spot {
	w.t.Helper()
	var at spot
	w.until(text, func(seen string) bool {
		for row, l := range strings.Split(seen, "\n") {
			if i := strings.Index(l, text); i >= 0 {
				at = spot{utf8.RuneCountInString(l[:i]), row}
				return true
			}
		}
		return false
	})
	return at
}

func (s spot) plus(n int) spot { return spot{s.col + n, s.row} }

// last is the cell of the last character of a text that starts at s.
func (s spot) last(text string) spot { return s.plus(utf8.RuneCountInString(text) - 1) }

func mouseAt(button int, s spot, end string) string {
	return fmt.Sprintf("\x1b[<%d;%d;%d%s", button, s.col+1, s.row+1, end)
}

func press(s spot) string   { return mouseAt(0, s, "M") }
func dragTo(s spot) string  { return mouseAt(32, s, "M") }
func release(s spot) string { return mouseAt(0, s, "m") }

func drag(from, to spot) string { return press(from) + dragTo(to) + release(to) }

// inverted reports whether a cell of the screen shows as marked.
func (s *screen) inverted(at spot) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.shown.Cell(at.row, at.col).Style.Reverse
}

func TestShellCopy(t *testing.T) {
	// say is a finished turn where the model answered text
	say := func(w *world, text string) {
		w.happen(chat.Event{Type: chat.Model, Model: "alfa/chico"}, chat.Event{Type: chat.TurnStarted},
			chat.Event{Type: chat.User, ID: "u", Text: "pregunta"}, chat.Event{Type: chat.Text, ID: "t", Delta: text},
			chat.Event{Type: chat.TurnEnded, Result: chat.Done})
	}
	paragraph := "primero " + strings.Repeat("palabra ", 30) + "final"

	t.Run("cut rows are joined and the panel stays out", func(t *testing.T) {
		w, b := startCopy(t, 140, 30)
		say(w, paragraph+"\nsegundo renglón")
		from, end := w.find("primero"), w.find("segundo renglón")
		to := end.last("segundo renglón")
		if end.row-from.row < 2 {
			t.Fatalf("the paragraph is not cut:\n%s", w.frame())
		}
		w.type_(press(from) + dragTo(to))
		w.until("marked", func(string) bool { return w.screen.inverted(from) && w.screen.inverted(to) })
		for row := from.row; row <= to.row; row++ {
			if w.screen.inverted(spot{139, row}) || w.screen.inverted(spot{100, row}) {
				t.Fatalf("the panel is marked at row %d", row)
			}
		}
		b.copiedNothing(t) // only on letting go
		w.type_(release(to))
		want := paragraph + "\nsegundo renglón"
		if got := b.copied(t); got != want {
			t.Fatalf("copied %q, want %q", got, want)
		}
		w.until("told and unmarked", func(s string) bool {
			return strings.Contains(s, fmt.Sprintf("Copié %d caracteres", utf8.RuneCountInString(want))) && !w.screen.inverted(from)
		})
	})

	t.Run("a drag into the panel stops at the end of the conversation", func(t *testing.T) {
		w, b := startCopy(t, 140, 30)
		say(w, "una sola línea")
		from := w.find("una sola")
		w.type_(drag(from, spot{139, from.row}))
		if got := b.copied(t); got != "una sola línea" {
			t.Fatalf("copied %q", got)
		}
		// pressed on the panel, nothing is marked
		w.type_(drag(spot{135, from.row}, from))
		b.copiedNothing(t)
	})

	t.Run("neither the bar nor the time of a message, and backwards too", func(t *testing.T) {
		w, b := startCopy(t, 100, 30)
		say(w, "respuesta")
		asked, answer := w.find("pregunta"), w.find("respuesta")
		w.type_(drag(spot{60, answer.row}, spot{0, asked.row}))
		if got := b.copied(t); got != "pregunta\n\nrespuesta" {
			t.Fatalf("copied %q", got)
		}
	})

	t.Run("code and a long command are copied whole", func(t *testing.T) {
		w, b := startCopy(t, 100, 30)
		command := "npm install --save " + strings.Repeat("paquete-largo ", 9) + strings.Repeat("x", 150)
		say(w, "antes\n```\nif a {\n  b()\n}\n```")
		w.happen(chat.Event{Type: chat.Notice, Level: "warning", Text: chat.Command + command})
		from, last := w.find("if a {"), w.find("xxxxxxxx")
		w.type_(drag(from, spot{60, last.row + 5}))
		if got, want := b.copied(t), "if a {\n  b()\n}\n\n"+command; got != want {
			t.Fatalf("copied %q, want %q", got, want)
		}
	})

	// numbered are the lines of long, from one to another
	numbered := func(from, to int) string {
		var out []string
		for i := from; i <= to; i++ {
			out = append(out, fmt.Sprintf("renglón %02d", i))
		}
		return strings.Join(out, "\n")
	}

	t.Run("several pages, going up with the wheel", func(t *testing.T) {
		w, b := startCopy(t, 100, 30)
		long(w)
		end := w.find("renglón 80")
		w.type_(press(end.last("renglón 80")))
		w.type_(strings.Repeat(wheelUp, 20))
		first := w.find("renglón 10")
		w.type_(dragTo(first) + release(first))
		if got, want := b.copied(t), numbered(10, 80); got != want {
			t.Fatalf("copied %q, want %q", got, want)
		}
	})

	t.Run("dragging over the top goes up", func(t *testing.T) {
		w, b := startCopy(t, 100, 30)
		long(w)
		end := w.find("renglón 80")
		w.type_(press(end.last("renglón 80")) + dragTo(spot{0, 0}) + dragTo(spot{0, 0}))
		w.until("two rows up", func(s string) bool { return !strings.Contains(s, "renglón 79") })
		w.type_(release(spot{0, 0}))
		got := b.copied(t)
		if !strings.HasSuffix(got, "renglón 80") || len(strings.Split(got, "\n")) < 20 {
			t.Fatalf("copied %q", got)
		}
	})

	t.Run("a click copies nothing, and neither does a drag on the help", func(t *testing.T) {
		w, b := startCopy(t, 100, 40)
		say(w, "respuesta")
		at := w.find("respuesta")
		w.type_(press(at) + release(at))
		b.copiedNothing(t)
		w.type_("/help\r")
		keys := w.find("Comandos")
		w.type_(drag(keys, keys.plus(4)))
		b.copiedNothing(t)
	})

	t.Run("/copy copies the last answer as it was written", func(t *testing.T) {
		w, b := startCopy(t, 100, 30)
		w.type_("/copy\r")
		w.find("Todavía no hay ninguna respuesta")
		b.copiedNothing(t)
		reply := "**Listo**:\n\n```go\nfunc a() {}\n```\n* uno  "
		w.happen(chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.User, ID: "u", Text: "hacelo"},
			chat.Event{Type: chat.Text, ID: "1", Delta: "voy a mirar"},
			chat.Event{Type: chat.ToolStarted, ID: "l", Tool: "read", Action: chat.ActionRead},
			chat.Event{Type: chat.ToolEnded, ID: "l"},
			chat.Event{Type: chat.Thinking, ID: "p", Delta: "pensando"},
			chat.Event{Type: chat.Text, ID: "2", Delta: reply},
			chat.Event{Type: chat.TurnEnded, Result: chat.Done})
		w.find("Listo")
		w.type_("/copy\r")
		if got := b.copied(t); got != reply {
			t.Fatalf("copied %q, want %q", got, reply)
		}
		w.find(fmt.Sprintf("Copié %d caracteres", utf8.RuneCountInString(reply)))
		w.nothingSent()
	})

	t.Run("a clipboard that fails is told", func(t *testing.T) {
		w, b := startCopy(t, 100, 30)
		say(w, "respuesta")
		at := w.find("respuesta")
		b.broken(errors.New("sin portapapeles"))
		w.type_(drag(at, at.last("respuesta")))
		w.find("No pude copiar: sin portapapeles")
		w.type_("hola\r")
		w.gets("hola")
		w.accept(nil)
		w.until("the hint gone", func(s string) bool { return !strings.Contains(s, "No pude copiar") })
		w.type_("/copy\r")
		w.find("No pude copiar: sin portapapeles")
	})

	t.Run("the help tells how, also with Shift", func(t *testing.T) {
		for lang, texts := range map[string][]string{
			"es": {"/copy", "Arrastrar", "Shift y arrastrar", "terminal"},
			"en": {"/copy", "Dragging", "Shift and drag", "terminal"},
		} {
			said := words.New(lang).Say("shell.help")
			for _, text := range texts {
				if !strings.Contains(said, text) {
					t.Errorf("%s: %q is not in the help:\n%s", lang, text, said)
				}
			}
		}
	})
}
