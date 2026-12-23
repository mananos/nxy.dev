package shell

import (
	"reflect"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

type answered struct {
	id     string
	answer chat.Answer
}

func (e *engine) Answer(id string, a chat.Answer) error {
	e.answers <- answered{id, a}
	return nil
}

func question(id string, ask chat.Ask) chat.Event {
	return chat.Event{Type: chat.Question, ID: id, Question: &ask}
}

func permission(id, tool, message string) chat.Event {
	covers := chat.CoversCommand
	if tool == "edit" {
		covers = chat.CoversProject
	}
	return question(id, chat.Ask{Kind: chat.AskPermission, Title: tool, Message: message, Tool: "t" + id, Covers: covers})
}

// answers expects an answer to id and reports it back, as the engine does.
func (w *world) answers(id string, want chat.Answer) {
	w.t.Helper()
	select {
	case got := <-w.engine.answers:
		if got.id != id || !reflect.DeepEqual(got.answer, want) {
			w.t.Fatalf("answered %q %+v, want %q %+v", got.id, got.answer, id, want)
		}
	case <-time.After(wait):
		w.t.Fatalf("%q was not answered:\n%s", id, w.screen.text())
	}
	w.happen(chat.Event{Type: chat.Answered, ID: id, Answer: &want})
}

func (w *world) noAnswer() {
	w.t.Helper()
	select {
	case got := <-w.engine.answers:
		w.t.Fatalf("answered %q %+v", got.id, got.answer)
	case <-time.After(100 * time.Millisecond):
	}
}

func yes(v bool) *bool { return &v }

func TestShellAsk(t *testing.T) {
	t.Run("the four kinds", func(t *testing.T) {
		w := start(t)
		w.happen(question("s", chat.Ask{Kind: chat.AskSelect, Title: "Cuál", Options: []string{"alfa", "beta", "gama"}}))
		w.expect("Cuál")
		w.type_("\r") // nothing is chosen yet
		w.noAnswer()
		w.type_("2\r")
		w.answers("s", chat.Answer{Value: "beta"})

		w.happen(question("s2", chat.Ask{Kind: chat.AskSelect, Title: "Otra", Options: []string{"alfa", "beta"}}))
		w.type_("\x1b[B\x1b[B\x1b[B\x1b[A\x1b[B\r")
		w.answers("s2", chat.Answer{Value: "beta"})

		w.happen(question("c", chat.Ask{Kind: chat.AskConfirm, Title: "Seguro"}))
		w.expect("Seguro")
		w.type_("1\r")
		w.answers("c", chat.Answer{Confirmed: yes(true)})
		w.happen(question("c2", chat.Ask{Kind: chat.AskConfirm, Title: "Seguro"}))
		w.type_("2\r")
		w.answers("c2", chat.Answer{Confirmed: yes(false)})

		w.happen(question("i", chat.Ask{Kind: chat.AskInput, Title: "Nombre"}))
		w.expect("Nombre")
		w.type_("juan\r")
		w.answers("i", chat.Answer{Value: "juan"})
		w.happen(question("i2", chat.Ask{Kind: chat.AskInput, Title: "Nada"}))
		w.type_("\r")
		w.answers("i2", chat.Answer{})

		w.happen(question("e", chat.Ask{Kind: chat.AskEditor, Title: "Texto", Prefill: "uno"}))
		w.expect("> uno")
		w.type_("\ndos\r")
		w.answers("e", chat.Answer{Value: "uno\ndos"})
		w.nothingSent()
	})

	t.Run("a permission and its three answers", func(t *testing.T) {
		w := start(t)
		w.happen(chat.Event{Type: chat.TurnStarted}, permission("1", "bash", "rm -r x"))
		w.expect("rm -r x")
		w.expect("sólo este comando")
		w.type_("\r")
		w.noAnswer()
		w.type_("1\r")
		w.answers("1", chat.Answer{Confirmed: yes(true)})

		w.happen(permission("2", "edit", `{"path":"a.go"}`))
		w.expect("todas las ediciones")
		w.type_("2\r")
		w.answers("2", chat.Answer{Confirmed: yes(true), Always: true})

		w.happen(permission("3", "bash", "curl x"))
		w.expect("curl x")
		w.type_("3\r")
		w.expect("Motivo")
		w.noAnswer()
		w.type_("no toques eso\r")
		w.answers("3", chat.Answer{Confirmed: yes(false), Value: "no toques eso"})
		w.nothingSent()
	})

	t.Run("a command that names a file with keys has no yes for the chat", func(t *testing.T) {
		w := start(t)
		secret := func(id string) chat.Event {
			return question(id, chat.Ask{Kind: chat.AskPermission, Title: "bash", Message: "cat .env", Covers: chat.CoversOnce, Secret: ".env"})
		}
		w.happen(chat.Event{Type: chat.TurnStarted}, secret("1"))
		w.expect("archivo con claves")
		w.type_("3\r")
		w.noAnswer()
		w.type_("1\r")
		w.answers("1", chat.Answer{Confirmed: yes(true)})
		w.happen(secret("2"))
		w.type_("2\r")
		w.expect("Motivo")
		w.noAnswer()
		w.type_("\r")
		w.answers("2", chat.Answer{Confirmed: yes(false)})
		w.nothingSent()
	})

	t.Run("several in a row, in order, keeping what was written", func(t *testing.T) {
		w := start(t)
		w.type_("borrador")
		w.happen(chat.Event{Type: chat.TurnStarted}, permission("a", "bash", "primero"), permission("b", "bash", "segundo"))
		w.expect("primero")
		w.type_("1\r")
		w.answers("a", chat.Answer{Confirmed: yes(true)})
		w.type_("3\r\r")
		w.answers("b", chat.Answer{Confirmed: yes(false)})
		w.type_("\r")
		w.gets("borrador")
		w.accept(nil)
	})

	t.Run("one that lapses", func(t *testing.T) {
		w := start(t)
		w.happen(permission("v", "bash", "tarde"))
		w.expect("sólo este comando")
		w.type_("1")
		w.happen(chat.Event{Type: chat.Answered, ID: "v", Answer: &chat.Answer{Cancelled: true}})
		w.expect("cancelada")
		w.type_("hola\r")
		w.gets("hola")
		w.accept(nil)
		w.noAnswer()
	})

	t.Run("a hasty key does not approve", func(t *testing.T) {
		w := startGuarded(t, time.Hour)
		w.type_("versión ")
		w.happen(permission("p", "bash", "peligro"))
		w.expect("peligro")
		w.type_("1\r")
		w.type_("2\r")
		w.noAnswer()
		w.nothingSent()
		w.expect("> versión 12")
	})

	t.Run("esc stops the turn", func(t *testing.T) {
		w := start(t)
		w.happen(chat.Event{Type: chat.TurnStarted}, permission("x", "bash", "algo"))
		w.expect("algo")
		w.type_("\x1b")
		w.asked()
		w.engine.stopped <- chat.Pending{}
		w.noAnswer()
	})
}
