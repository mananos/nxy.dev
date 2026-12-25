package shell

import (
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// compacting marks what the fake engine got through Compact.
const compacting = "resumir: "

func (e *engine) Compact(notes string) error {
	e.sent <- compacting + notes
	return <-e.results
}

func TestCompact(t *testing.T) {
	talk := []chat.Event{
		{Type: chat.User, Text: "pregunta vieja"},
		{Type: chat.TurnStarted},
		{Type: chat.Text, ID: "a", Text: "respuesta vieja"},
		{Type: chat.TurnEnded, Result: chat.Done},
	}
	talked := func(t *testing.T) *world {
		w := start(t)
		w.happen(talk...)
		w.expect("respuesta vieja")
		return w
	}
	seen := func(w *world, text string) {
		w.t.Helper()
		if !strings.Contains(w.frame(), text) {
			w.t.Fatalf("%q is not on the screen:\n%s", text, w.frame())
		}
	}

	t.Run("what was said before stays and the summary opens with Ctrl+O", func(t *testing.T) {
		w := talked(t)
		w.type_("/compact cuidá los nombres\r")
		w.gets(compacting + "cuidá los nombres")
		// the box says what it does and for how long, and the key that stops it
		timed := regexp.MustCompile(`Resumiendo la charla… .* \d+ s `)
		w.until("what it does, its time and Esc", func(s string) bool {
			return timed.MatchString(s) && strings.Contains(s, "Esc frenar")
		})
		if strings.Contains(w.frame(), "Enter envía") {
			t.Fatalf("the keys at rest while it sums up:\n%s", w.frame())
		}
		w.happen(chat.Event{Type: chat.Compacting},
			chat.Event{Type: chat.Compacted, Text: "primero esto\n\ndespués aquello"})
		w.accept(nil)
		w.expect("— Se resumió la charla · 3 líneas · Ctrl+O")
		seen(w, "pregunta vieja")
		seen(w, "respuesta vieja")
		if strings.Contains(w.frame(), "después aquello") {
			t.Fatalf("the summary is not folded:\n%s", w.frame())
		}
		w.type_("\x0f")
		w.expect("después aquello")
	})

	t.Run("what is written meanwhile waits for it", func(t *testing.T) {
		w := talked(t)
		w.type_("/compact\r")
		w.gets(compacting)
		w.type_("seguimos\r")
		w.expect("seguimos")
		w.nothingSent()
		w.accept(nil)
		w.gets("seguimos")
		w.accept(nil)
	})

	t.Run("Esc stops it and gives back what waited", func(t *testing.T) {
		w := talked(t)
		w.type_("/compact\r")
		w.gets(compacting)
		w.type_("seguimos\r")
		w.type_("\x1b")
		w.asked()
		w.engine.stopped <- chat.Pending{}
		w.accept(errors.New("frenado por el motor"))
		w.expect("Resumen frenado")
		w.expect("> seguimos")
		w.nothingSent()
		if strings.Contains(w.frame(), "frenado por el motor") || strings.Contains(w.frame(), "Resumiendo") {
			t.Fatalf("a stop is not a failure:\n%s", w.frame())
		}
	})

	t.Run("a failure is said once", func(t *testing.T) {
		w := talked(t)
		w.type_("/compact\r")
		w.gets(compacting)
		w.happen(chat.Event{Type: chat.Compacting}, chat.Event{Type: chat.Compacted, Failed: true})
		w.accept(errors.New("sin cupo para resumir"))
		w.expect("sin cupo para resumir")
		if n := strings.Count(w.frame(), "sin cupo para resumir"); n != 1 {
			t.Fatalf("said %d times:\n%s", n, w.frame())
		}
		if strings.Contains(w.frame(), "Mandá el mensaje de nuevo") {
			t.Fatalf("there is no message to send again:\n%s", w.frame())
		}
	})

	t.Run("a failure with a kind gives no advice either", func(t *testing.T) {
		w := talked(t)
		w.type_("/compact\r")
		w.gets(compacting)
		w.accept(&chat.Problem{Trouble: chat.TroubleServer, Err: errors.New("nada que achicar")})
		w.expect("nada que achicar")
		if strings.Contains(w.frame(), "/model") {
			t.Fatalf("advice for a message:\n%s", w.frame())
		}
	})

	t.Run("while it works it does not run", func(t *testing.T) {
		w := talked(t)
		w.happen(chat.Event{Type: chat.TurnStarted})
		w.type_("/compact\r")
		w.expect("antes de resumir")
		w.nothingSent()
	})

	t.Run("it does not run twice", func(t *testing.T) {
		w := talked(t)
		w.type_("/compact\r")
		w.gets(compacting)
		w.type_("/compact\r")
		w.expect("antes de resumir")
		w.nothingSent()
		w.accept(nil)
	})

	t.Run("with nothing said there is nothing to sum up", func(t *testing.T) {
		w := start(t)
		w.type_("/compact\r")
		w.expect("nada que resumir")
		w.nothingSent()
	})
}
