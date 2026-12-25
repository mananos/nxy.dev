package shell

import (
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

// lacks expects the screen as it is not to say any of these.
func (w *world) lacks(not ...string) {
	w.t.Helper()
	for _, n := range not {
		if got := w.screen.text(); strings.Contains(got, n) {
			w.t.Fatalf("%q is on screen:\n%s", n, got)
		}
	}
}

func TestAskNothingMarked(t *testing.T) {
	w := start(t)
	w.happen(chat.Event{Type: chat.TurnStarted}, permission("1", "bash", "rm -r x"))
	w.sees("Te pide permiso", "Correr un comando", "rm -r x", "1  Sí, esta vez",
		"2  Sí, siempre este comando en esta charla", "3  No   si querés, escribí qué preferís que haga", "o ↑↓ y Enter")
	w.lacks("› ", " de 1", "Tab ")
	w.type_("\r")
	w.type_("\r")
	w.noAnswer()
	w.nothingSent()
	w.type_("1\r")
	w.answers("1", chat.Answer{Confirmed: yes(true)})
}

func TestAskNoWithReason(t *testing.T) {
	w := start(t)
	w.happen(chat.Event{Type: chat.TurnStarted}, permission("1", "bash", "curl x"))
	w.sees("curl x")
	w.type_("3")
	w.sees("› 3  No   si querés")
	w.noAnswer()
	w.type_("no toques eso 1")
	w.sees("› 3  No   no toques eso 1")
	w.lacks("Motivo")
	w.type_("\r")
	w.answers("1", chat.Answer{Confirmed: yes(false), Value: "no toques eso 1"})

	w.happen(permission("2", "bash", "curl y"))
	w.sees("curl y")
	w.type_("3\r") // the reason is not needed
	w.answers("2", chat.Answer{Confirmed: yes(false)})

	w.happen(permission("3", "bash", "curl z"))
	w.sees("curl z")
	w.type_("3\x7f\r") // erased, nothing is chosen
	w.noAnswer()
	w.type_("\x1b[Ax\x1b[A\r") // the arrows leave the no
	w.answers("3", chat.Answer{Confirmed: yes(true), Always: true})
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
	w.type_("3porque\t")
	w.sees("2 de 2")
	w.lacks("› ")
	w.type_("\t")
	w.sees("1 de 2")
	w.type_("3")
	w.sees("› 3  No   porque") // what was written of the reason is still there
	w.type_("\t1\r")
	w.answers("b", chat.Answer{Confirmed: yes(true)})
	w.until("the first one alone", func(s string) bool {
		return strings.Contains(s, "$ primero") && !strings.Contains(s, " de ") && !strings.Contains(s, "Tab ")
	})
	w.type_("1\r")
	w.answers("a", chat.Answer{Confirmed: yes(true)})
	w.nothingSent()
}

func TestAskAnotherArrives(t *testing.T) {
	w := start(t)
	w.happen(chat.Event{Type: chat.TurnStarted}, permission("a", "bash", "primero"))
	w.sees("primero")
	w.type_("borrador")
	w.sees("borrador")
	w.type_("\x7f\x7f\x7f\x7f\x7f\x7f\x7f\x7f3porque")
	w.sees("› 3  No   porque")
	w.happen(permission("b", "bash", "segundo"))
	w.sees("1 de 2", "› 3  No   porque")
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

	// the reason of a no covers the box: empty, Ctrl+C only says how to leave
	w.happen(chat.Event{Type: chat.TurnStarted}, permission("1", "bash", "curl x"))
	w.sees("curl x")
	w.type_("3")
	w.sees("› 3  No   si querés")
	without("borrador")
	w.type_("\x03")
	w.sees(hint)
	w.type_("porque")
	w.sees("› 3  No   porque")
	without(hint)
	w.type_("\x03") // only the reason goes
	w.sees("› 3  No   si querés")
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
		w.expect("siempre este comando")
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
		w.type_("3")
		w.expect("› 3  No")
		w.noAnswer()
		w.type_("no toques eso\r")
		w.answers("3", chat.Answer{Confirmed: yes(false), Value: "no toques eso"})
		w.nothingSent()
	})

	t.Run("a long permission is gone through with the pages and the wheel", func(t *testing.T) {
		w := start(t)
		var command strings.Builder
		for i := range 80 {
			fmt.Fprintf(&command, "paso %02d\n", i)
		}
		w.happen(chat.Event{Type: chat.TurnStarted}, permission("l", "bash", command.String()))
		w.sees("Te pide permiso", "paso 00", "1  Sí")
		w.type_(pageDown)
		w.until("a page down", func(s string) bool { return !strings.Contains(s, "paso 00") && strings.Contains(s, "1  Sí") })
		w.type_(strings.Repeat(pageDown, 20))
		w.sees("paso 79", "1  Sí")
		w.type_(wheelUp)
		w.until("the wheel goes up", func(s string) bool { return !strings.Contains(s, "paso 79") })
		w.noAnswer()
		w.type_("1\r") // the answer goes by its place in the list
		w.answers("l", chat.Answer{Confirmed: yes(true)})
		w.nothingSent()
	})

	t.Run("a command that names a file with keys has no yes for the chat", func(t *testing.T) {
		w := start(t)
		secret := func(id string) chat.Event {
			return question(id, chat.Ask{Kind: chat.AskPermission, Title: "bash", Message: "cat .env", Covers: chat.CoversOnce, Secret: ".env"})
		}
		w.happen(chat.Event{Type: chat.TurnStarted}, secret("1"))
		w.expect("archivo con claves")
		w.type_("3\r") // there is no third option: it is a message
		w.gets("3")
		w.accept(nil)
		w.noAnswer()
		w.type_("1\r")
		w.answers("1", chat.Answer{Confirmed: yes(true)})
		w.happen(secret("2"))
		w.type_("2")
		w.expect("› 2  No")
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
		w.type_("3\r")
		w.answers("b", chat.Answer{Confirmed: yes(false)})
		w.type_("\r")
		w.gets("borrador")
		w.accept(nil)
	})

	t.Run("one that lapses", func(t *testing.T) {
		w := start(t)
		w.happen(permission("v", "bash", "tarde"))
		w.expect("siempre este comando")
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

	options := func(n int) []string {
		var out []string
		for i := 1; i <= n; i++ {
			out = append(out, fmt.Sprintf("o%d", i))
		}
		return out
	}
	choice := func(id string, n int) chat.Event {
		return question(id, chat.Ask{Kind: chat.AskSelect, Title: "Cuál", Options: options(n)})
	}
	paste := func(text string) string { return "\x1b[200~" + text + "\x1b[201~" }
	queued := func(w *world, text string) {
		w.t.Helper()
		w.gets(text)
		w.accept(nil)
		w.noAnswer()
	}

	t.Run("a message with a question open does not answer it", func(t *testing.T) {
		kinds := []struct {
			name  string
			event chat.Event
			want  chat.Answer
		}{
			{"permission", permission("q", "bash", "rm -r x"), chat.Answer{Confirmed: yes(true)}},
			{"select", choice("q", 3), chat.Answer{Value: "o1"}},
			{"confirm", question("q", chat.Ask{Kind: chat.AskConfirm, Title: "Seguro"}), chat.Answer{Confirmed: yes(true)}},
		}
		for _, kind := range kinds {
			for _, text := range []string{"quiero 1 y 2 archivos", "1 momento"} {
				for _, oneByOne := range []bool{false, true} {
					t.Run(fmt.Sprintf("%s %q one by one %v", kind.name, text, oneByOne), func(t *testing.T) {
						w := start(t)
						w.happen(chat.Event{Type: chat.TurnStarted}, kind.event)
						if oneByOne {
							for _, r := range text + "\r" {
								w.type_(string(r))
							}
						} else {
							w.type_(text + "\r")
						}
						queued(w, text)
						w.type_("1\r")
						w.answers("q", kind.want)
					})
				}
			}
		}
	})

	t.Run("a paste goes to the box, even a number", func(t *testing.T) {
		w := start(t)
		w.happen(chat.Event{Type: chat.TurnStarted}, choice("q", 3))
		w.type_(paste("1"))
		w.type_("\r")
		queued(w, "1")
		w.type_("2" + paste("uno\ndos") + "\r")
		queued(w, "2uno\ndos")
		w.type_("2\r")
		w.answers("q", chat.Answer{Value: "o2"})
	})

	t.Run("text after moving with the arrows undoes the choice", func(t *testing.T) {
		w := start(t)
		w.happen(chat.Event{Type: chat.TurnStarted}, choice("q", 3))
		w.type_("\x1b[B\x1b[Bhola\r")
		queued(w, "hola")
		w.type_("\r") // nothing is chosen any more
		w.noAnswer()
		w.type_("3\r")
		w.answers("q", chat.Answer{Value: "o3"})
	})

	t.Run("a number of two digits", func(t *testing.T) {
		w := start(t)
		w.happen(chat.Event{Type: chat.TurnStarted}, choice("q", 3))
		w.type_("12\r")
		queued(w, "12")
		w.happen(chat.Event{Type: chat.Answered, ID: "q", Answer: &chat.Answer{Cancelled: true}}, choice("r", 12))
		w.type_("12\r")
		w.answers("r", chat.Answer{Value: "o12"})
		w.happen(choice("s", 12))
		w.type_("12\x7f\r")
		w.answers("s", chat.Answer{Value: "o1"})
	})

	t.Run("erasing what was written goes back to choosing", func(t *testing.T) {
		w := start(t)
		w.happen(chat.Event{Type: chat.TurnStarted}, choice("q", 3))
		w.type_("2\x7f\r") // the number erased chooses nothing
		w.noAnswer()
		w.type_("1x\x7f\x7f2\r")
		w.answers("q", chat.Answer{Value: "o2"})
		w.nothingSent()
	})

	t.Run("a draft from before does not stop choosing", func(t *testing.T) {
		w := start(t)
		w.type_("borrador ")
		w.happen(chat.Event{Type: chat.TurnStarted}, choice("q", 3))
		w.type_("x\x7f2\r")
		w.answers("q", chat.Answer{Value: "o2"})
		w.happen(choice("r", 3))
		w.type_("1 sí\r")
		queued(w, "borrador 1 sí")
		w.type_("3\r")
		w.answers("r", chat.Answer{Value: "o3"})
	})

	t.Run("what was typed during the wait is a message too", func(t *testing.T) {
		w := startGuarded(t, 300*time.Millisecond)
		w.happen(chat.Event{Type: chat.TurnStarted}, permission("p", "bash", "peligro"))
		w.expect("peligro")
		w.type_("hola ")
		time.Sleep(400 * time.Millisecond)
		w.type_("1\r")
		queued(w, "hola 1")
		w.type_("1\r")
		w.answers("p", chat.Answer{Confirmed: yes(true)})
	})

	t.Run("a command written there does not eat what follows", func(t *testing.T) {
		w := start(t)
		w.happen(chat.Event{Type: chat.TurnStarted}, choice("q", 3))
		w.type_("/model\r")
		w.type_("hola\r")
		queued(w, "hola")
		w.type_("1\r")
		w.answers("q", chat.Answer{Value: "o1"})
		w.expect("¿Con cuál seguimos?")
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
