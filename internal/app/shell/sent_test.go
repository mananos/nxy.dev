package shell

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// block is a message of the person as the conversation shows it.
const block = "▌  hola"

func TestSentAtOnce(t *testing.T) {
	w := start(t)
	w.happen(chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.TurnEnded, Result: chat.Stopped})
	w.sees("Frenado.")
	w.type_("hola\r")
	w.gets("hola") // the engine has not answered
	w.sees(block, "Trabajando…")
	if got := w.frame(); strings.Contains(got, "Van ahora") {
		t.Fatalf("it is queued:\n%s", got)
	}

	w.accept(nil) // the engine took it, but it is not in the conversation yet
	time.Sleep(100 * time.Millisecond)
	w.sees(block, "Trabajando…")

	// what comes before the message takes the place it was drawn in
	w.happen(chat.Event{Type: chat.Notice, Level: "info", Text: "un aviso"},
		chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.User, ID: "u", Text: "hola"})
	got := w.until("the message of the engine, once", func(s string) bool {
		return strings.Contains(s, "un aviso") && strings.Count(s, block) == 1
	})
	if strings.Index(got, "un aviso") > strings.Index(got, block) || strings.Count(got, "Frenado.") != 1 {
		t.Fatalf("out of order:\n%s", got)
	}
	w.happen(chat.Event{Type: chat.TurnEnded, Result: chat.Done})
	w.until("done", func(s string) bool { return !strings.Contains(s, "Trabajando") })
}

func TestSentFails(t *testing.T) {
	w := start(t)
	w.type_("hola\r")
	w.gets("hola")
	w.sees(block, "Trabajando…")
	w.accept(errors.New("se cayó"))
	w.until("back in the box", func(s string) bool {
		return strings.Contains(s, "> hola") && strings.Contains(s, "se cayó") &&
			!strings.Contains(s, block) && !strings.Contains(s, "Trabajando")
	})
}

// it takes quietAfter
func TestSentNeverShown(t *testing.T) {
	w := start(t)
	w.type_("hola\r")
	w.gets("hola")
	w.accept(nil)
	w.sees(block, "Trabajando…")
	w.until("no longer waited for", func(s string) bool {
		return !strings.Contains(s, block) && !strings.Contains(s, "Trabajando")
	})
}
