package shell

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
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

const (
	up   = "\x1b[A"
	down = "\x1b[B"
)

// why chooses, in a permission with four options, the no that says why.
const why = down + down + down + "\r"

// TestAskOptions: every question is answered the same way, by choosing with the
// arrows and Enter, in the place of the box of messages.
// lacks waits for the screen as it is now not to say any of these.
func (w *world) lacks(not ...string) {
	w.t.Helper()
	w.until("without "+strings.Join(not, " + "), func(s string) bool {
		return !slices.ContainsFunc(not, func(n string) bool { return strings.Contains(s, n) })
	})
}

func TestAskOptions(t *testing.T) {
	t.Run("a permission has its yes marked and the box is gone", func(t *testing.T) {
		w := start(t)
		w.type_("borrador")
		w.sees("borrador")
		w.happen(chat.Event{Type: chat.TurnStarted}, permission("1", "bash", "rm -r x"))
		w.sees("Te pide permiso", "› Sí, esta vez", "  Sí, siempre este comando en esta charla", "  No, y decirle qué prefiero",
			"↑↓ elegir", "Enter confirmar", "Esc frenar")
		w.lacks("borrador", "1  Sí", "Tab ")
		w.type_("hola 1 2 3\x11\x1b[200~pegado\x1b[201~\x12")
		w.noAnswer()
		w.nothingSent()
		w.lacks("hola", "pegado", "borrador")
		w.type_("\r")
		w.answers("1", chat.Answer{Confirmed: yes(true)})
		w.sees("borrador")
		w.lacks("hola", "pegado")
	})

	t.Run("the arrows choose and stop at the ends", func(t *testing.T) {
		w := start(t)
		w.happen(chat.Event{Type: chat.TurnStarted}, permission("1", "bash", "curl x"))
		w.sees("› Sí, esta vez")
		w.type_(up + down)
		w.sees("› Sí, siempre este comando")
		w.type_("\r")
		w.answers("1", chat.Answer{Confirmed: yes(true), Always: true})
		w.happen(permission("2", "bash", "curl y"))
		w.sees("$ curl y", "› Sí, esta vez")
		w.type_(down + down + "\r")
		w.answers("2", chat.Answer{Confirmed: yes(false)})
		w.happen(permission("3", "bash", "curl z"))
		w.sees("$ curl z")
		w.type_(down + down + down + down + down)
		w.sees("› No, y decirle")
		w.noAnswer()
	})

	t.Run("a file with keys and a yes or no come marked in no", func(t *testing.T) {
		w := start(t)
		w.happen(chat.Event{Type: chat.TurnStarted}, question("1", chat.Ask{Kind: chat.AskPermission, Title: "bash", Message: "cat .env", Covers: chat.CoversOnce, Secret: ".env"}))
		w.sees("archivo con claves", "  Sí, esta vez", "› No")
		w.lacks("en esta charla")
		w.type_("\r")
		w.answers("1", chat.Answer{Confirmed: yes(false)})
		w.happen(question("c", chat.Ask{Kind: chat.AskConfirm, Title: "Seguro"}))
		w.sees("Seguro", "  Sí", "› No")
		w.type_("\r")
		w.answers("c", chat.Answer{Confirmed: yes(false)})
		w.happen(question("c2", chat.Ask{Kind: chat.AskConfirm, Title: "Borro"}))
		w.sees("Borro", "› No")
		w.type_(up + "\r")
		w.answers("c2", chat.Answer{Confirmed: yes(true)})
		w.nothingSent()
	})

	t.Run("a reason of a no is written only once it is confirmed", func(t *testing.T) {
		w := start(t)
		w.happen(chat.Event{Type: chat.TurnStarted}, permission("1", "bash", "curl x"))
		w.sees("curl x")
		w.type_(down + down + down + "no toques eso")
		w.sees("› No, y decirle")
		w.lacks("no toques", "si querés")
		w.type_("\r")
		w.sees("si querés, escribí qué preferís que haga", "Enter contestar que no", "volver a las opciones")
		w.noAnswer()
		w.type_("no toques eso 1\r")
		w.answers("1", chat.Answer{Confirmed: yes(false), Value: "no toques eso 1"})

		w.happen(permission("2", "bash", "curl y"))
		w.sees("$ curl y")
		w.type_(why + "\r") // the reason is not needed
		w.answers("2", chat.Answer{Confirmed: yes(false)})

		w.happen(permission("3", "bash", "curl z"))
		w.sees("$ curl z")
		w.type_(why + "a\x7f\x7f") // erasing where nothing is written goes back
		w.until("back to the options", func(s string) bool { return !strings.Contains(s, "si querés") })
		w.noAnswer()
		w.type_("\r") // to the same one
		w.sees("si querés")
		w.type_(up + up + up + "\r") // the arrow up of the first row goes back
		w.answers("3", chat.Answer{Confirmed: yes(true), Always: true})
		w.nothingSent()
	})

	t.Run("an answer of one's own in a list goes as a message", func(t *testing.T) {
		w := start(t)
		w.happen(chat.Event{Type: chat.TurnStarted}, question("s", chat.Ask{Kind: chat.AskSelect, Title: "Cuál", Options: []string{"alfa", "beta"}}))
		w.sees("Cuál", "› alfa", "  beta", "  Contestar con mis palabras")
		w.lacks("1. alfa")
		w.type_("gama")
		w.lacks("gama")
		w.type_(down + down + "\r")
		w.sees("Escribí tu respuesta")
		w.type_("\r") // nothing written says nothing
		w.noAnswer()
		w.type_("gama\r")
		w.answers("s", chat.Answer{Cancelled: true})
		w.gets("gama")
		w.accept(nil)
	})

	t.Run("esc stops while writing too", func(t *testing.T) {
		w := start(t)
		w.happen(chat.Event{Type: chat.TurnStarted}, permission("x", "bash", "algo"))
		w.sees("algo")
		w.type_(why)
		w.sees("si querés")
		w.type_("\x1b")
		w.asked()
		w.engine.stopped <- chat.Pending{}
		w.noAnswer()
	})

	t.Run("an Enter that was on its way does not accept", func(t *testing.T) {
		w := startGuarded(t, 400*time.Millisecond)
		w.happen(chat.Event{Type: chat.TurnStarted}, permission("p", "bash", "peligro"))
		w.sees("peligro", "› Sí, esta vez")
		for range 6 { // each key ignored starts the wait again
			time.Sleep(150 * time.Millisecond)
			w.type_("\r")
		}
		w.type_(down + "x")
		w.noAnswer()
		w.nothingSent()
		w.sees("› Sí, esta vez")
		time.Sleep(600 * time.Millisecond)
		w.type_("\r")
		w.answers("p", chat.Answer{Confirmed: yes(true)})
		w.lacks("x\n")
	})

	t.Run("an Enter right after Tab does not accept the one not seen", func(t *testing.T) {
		w := startGuarded(t, 400*time.Millisecond)
		w.happen(chat.Event{Type: chat.TurnStarted}, permission("a", "bash", "primero"), permission("b", "bash", "segundo"))
		w.sees("1 de 2", "primero")
		time.Sleep(600 * time.Millisecond)
		w.type_("\t\r")
		w.sees("2 de 2", "$ segundo")
		w.noAnswer()
		time.Sleep(600 * time.Millisecond)
		w.type_("\r")
		w.answers("b", chat.Answer{Confirmed: yes(true)})
	})
}

// TestAskWithOptions: a list of the model has a word on each option, and what is
// written instead of choosing is its answer.
func TestAskWithOptions(t *testing.T) {
	w := start(t)
	w.happen(chat.Event{Type: chat.TurnStarted}, question("s", chat.Ask{Kind: chat.AskSelect, Title: "¿Qué pasa con el envío?",
		Options: []string{"Es cero", "No se muestra"}, About: []string{"se muestra como $ 0", "desaparece el renglón"}, Own: true}))
	w.sees("Te pregunta", "¿Qué pasa con el envío?", "› Es cero   se muestra como $ 0",
		"  No se muestra   desaparece el renglón", "  Contestar con mis palabras")
	w.type_(down + down + "\r")
	w.sees("› Escribí tu respuesta", "Enter contestar", "volver a las opciones")
	w.lacks("Contestar con mis palabras", "Esc frenar")
	w.type_("Mostrá el retiro")
	w.sees("› Mostrá el retiro")
	w.type_("\r")
	w.answers("s", chat.Answer{Value: "Mostrá el retiro"})
	w.nothingSent()
}

func TestAskNext(t *testing.T) {
	w := start(t)
	w.happen(chat.Event{Type: chat.TurnStarted}, permission("a", "bash", "primero"), permission("b", "bash", "segundo"))
	w.sees("Te pide permiso  1 de 2", "primero", "Tab ver el siguiente")
	w.type_("\t")
	w.sees("2 de 2", "$ segundo")
	w.noAnswer()
	w.type_("\t")
	w.sees("1 de 2", "$ primero")
	w.type_(why + "porque\t")
	w.sees("2 de 2", "› Sí, esta vez")
	w.lacks("porque")
	w.type_("\t")
	w.sees("1 de 2")
	w.type_(why)
	w.sees("porque") // what was written of the reason is still there
	w.type_("\t\r")
	w.answers("b", chat.Answer{Confirmed: yes(true)})
	w.until("the first one alone", func(s string) bool {
		return strings.Contains(s, "$ primero") && !strings.Contains(s, " de 2") && !strings.Contains(s, "Tab ")
	})
	w.type_("\r")
	w.answers("a", chat.Answer{Confirmed: yes(true)})
	w.nothingSent()
}

func TestAskAnotherArrives(t *testing.T) {
	w := start(t)
	w.happen(chat.Event{Type: chat.TurnStarted}, permission("a", "bash", "primero"))
	w.sees("primero")
	w.type_(why + "porque")
	w.sees("porque")
	w.happen(permission("b", "bash", "segundo"))
	w.sees("1 de 2", "porque")
	w.type_("\r")
	w.answers("a", chat.Answer{Confirmed: yes(false), Value: "porque"})
	w.nothingSent()
}

func TestAskCtrlCKeepsTheDraft(t *testing.T) {
	w := start(t)
	hint := words.New("es").Say("shell.leave_hint")
	without := func(texts ...string) { // on what is seen now
		w.t.Helper()
		w.until("without "+strings.Join(texts, " + "), func(s string) bool {
			return !slices.ContainsFunc(texts, func(t string) bool { return strings.Contains(s, t) })
		})
	}
	w.type_("borrador")
	w.sees("borrador")

	// with only options Ctrl+C has nothing to erase: it says how to leave
	w.happen(chat.Event{Type: chat.TurnStarted}, permission("1", "bash", "curl x"))
	w.sees("curl x")
	without("borrador")
	w.type_("\x03")
	w.sees(hint)
	w.type_(why + "porque")
	w.sees("porque")
	without(hint)
	w.type_("\x03") // only the reason goes
	w.sees("si querés")
	without(hint, "porque")
	w.type_("\r")
	w.answers("1", chat.Answer{Confirmed: yes(false)})
	w.sees("borrador")

	// the same with a question that is answered by writing
	w.happen(question("i", chat.Ask{Kind: chat.AskInput, Title: "Nombre"}))
	w.sees("Nombre")
	without("borrador")
	w.type_("\x03")
	w.sees(hint)
	w.type_("juan")
	w.sees("juan")
	w.type_("\x03")
	without("juan", hint)
	w.type_("\r")
	w.answers("i", chat.Answer{})
	w.sees("borrador")
	w.nothingSent()
}

func TestShellAsk(t *testing.T) {
	t.Run("the four kinds", func(t *testing.T) {
		w := start(t)
		w.happen(question("s", chat.Ask{Kind: chat.AskSelect, Title: "Cuál", Options: []string{"alfa", "beta", "gama"}}))
		w.expect("Cuál")
		w.type_(down + "\r")
		w.answers("s", chat.Answer{Value: "beta"})

		w.happen(question("s2", chat.Ask{Kind: chat.AskSelect, Title: "Otra", Options: []string{"alfa", "beta"}}))
		w.type_(down + down + down + up + up + down + "\r")
		w.answers("s2", chat.Answer{Value: "beta"})

		w.happen(question("c", chat.Ask{Kind: chat.AskConfirm, Title: "Seguro"}))
		w.expect("Seguro")
		w.type_(up + "\r")
		w.answers("c", chat.Answer{Confirmed: yes(true)})
		w.happen(question("c2", chat.Ask{Kind: chat.AskConfirm, Title: "Seguro"}))
		w.type_("\r")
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

	t.Run("a long permission is gone through with the pages and the wheel", func(t *testing.T) {
		w := start(t)
		var command strings.Builder
		for i := range 80 {
			fmt.Fprintf(&command, "paso %02d\n", i)
		}
		w.happen(chat.Event{Type: chat.TurnStarted}, permission("l", "bash", command.String()))
		w.sees("Te pide permiso", "paso 00", "› Sí")
		w.type_(pageDown)
		w.until("a page down", func(s string) bool { return !strings.Contains(s, "paso 00") && strings.Contains(s, "› Sí") })
		w.type_(strings.Repeat(pageDown, 20))
		w.sees("paso 79", "› Sí")
		w.type_(wheelUp)
		w.until("the wheel goes up", func(s string) bool { return !strings.Contains(s, "paso 79") })
		w.noAnswer()
		w.type_("\r")
		w.answers("l", chat.Answer{Confirmed: yes(true)})
		w.nothingSent()
	})

	t.Run("several in a row, in order", func(t *testing.T) {
		w := start(t)
		w.type_("borrador")
		w.happen(chat.Event{Type: chat.TurnStarted}, permission("a", "bash", "primero"), permission("b", "bash", "segundo"))
		w.expect("primero")
		w.type_("\r")
		w.answers("a", chat.Answer{Confirmed: yes(true)})
		w.type_(down + down + "\r")
		w.answers("b", chat.Answer{Confirmed: yes(false)})
		w.type_("\r")
		w.gets("borrador")
		w.accept(nil)
	})

	t.Run("one that lapses", func(t *testing.T) {
		w := start(t)
		w.happen(permission("v", "bash", "tarde"))
		w.expect("siempre este comando")
		w.happen(chat.Event{Type: chat.Answered, ID: "v", Answer: &chat.Answer{Cancelled: true}})
		w.expect("cancelada")
		w.type_("hola\r")
		w.gets("hola")
		w.accept(nil)
		w.noAnswer()
	})

	t.Run("a command written there does nothing", func(t *testing.T) {
		w := start(t)
		w.happen(chat.Event{Type: chat.TurnStarted}, question("q", chat.Ask{Kind: chat.AskSelect, Title: "Cuál", Options: []string{"o1", "o2"}}))
		w.sees("› o1")
		w.type_("/model\r") // the Enter answers: nothing was written
		w.answers("q", chat.Answer{Value: "o1"})
		w.nothingSent()
		w.lacks("/model", "¿Con cuál seguimos?")
	})
}

// refusing is an engine that does not take any answer.
type refusing struct{ *engine }

func (r refusing) Answer(id string, a chat.Answer) error {
	r.answers <- answered{id, a}
	return errors.New("no-la-tomé")
}

func TestAskRefused(t *testing.T) {
	e := newEngine()
	w := startWith(t, e, Config{Chat: refusing{e}})
	w.happen(chat.Event{Type: chat.TurnStarted}, permission("1", "bash", "curl x"))
	w.sees("curl x", "› Sí, esta vez")
	w.type_("\r")
	w.answers("1", chat.Answer{Confirmed: yes(true)})
	w.sees("no-la-tomé")
}

func TestAskAgain(t *testing.T) {
	// fresh waits for the question to show its options and nothing written
	fresh := func(w *world, command string) {
		w.t.Helper()
		w.until(command+" from the start", func(s string) bool {
			return strings.Contains(s, "$ "+command) && strings.Contains(s, "› Sí, esta vez") &&
				!strings.Contains(s, "porque") && !strings.Contains(s, "si querés")
		})
	}

	t.Run("the one that takes the keys", func(t *testing.T) {
		w := start(t)
		w.happen(chat.Event{Type: chat.TurnStarted}, permission("a", "bash", "primero"))
		w.sees("primero")
		w.type_(why + "porque")
		w.sees("porque")
		w.happen(permission("a", "bash", "primero"))
		fresh(w, "primero")
		w.type_(why)
		w.sees("si querés")
		w.lacks("porque")
		w.noAnswer()
	})

	t.Run("one left with Tab", func(t *testing.T) {
		w := start(t)
		w.happen(chat.Event{Type: chat.TurnStarted}, permission("a", "bash", "primero"), permission("b", "bash", "segundo"))
		w.sees("1 de 2", "primero")
		w.type_(why + "porque\t")
		w.sees("2 de 2", "$ segundo")
		w.happen(permission("a", "bash", "primero"))
		w.type_("\t")
		fresh(w, "primero")
		w.type_(why)
		w.sees("si querés")
		w.lacks("porque")
	})

	t.Run("one that was answered", func(t *testing.T) {
		w := start(t)
		w.happen(chat.Event{Type: chat.TurnStarted}, permission("a", "bash", "primero"))
		w.sees("primero")
		w.type_("\r")
		select {
		case <-w.engine.answers: // the engine does not say it took it
		case <-time.After(wait):
			t.Fatal("not answered")
		}
		w.until("no question", func(s string) bool { return !strings.Contains(s, "› Sí, esta vez") })
		w.happen(permission("a", "bash", "primero"))
		fresh(w, "primero")
		w.type_("\r")
		w.answers("a", chat.Answer{Confirmed: yes(true)})
	})
}
