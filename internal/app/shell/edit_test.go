package shell

import (
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// editor is a conversation that says what is withdrawn from its queue, and
// answers once the test says whether it could.
type editor struct {
	*engine
	withdraws chan string
	took      chan bool
}

func (e editor) Withdraw(text string, later bool) (bool, error) {
	group := "now"
	if later {
		group = "later"
	}
	e.withdraws <- group + ": " + text
	return <-e.took, nil
}

func TestEditWaiting(t *testing.T) {
	const (
		up    = "\x1b[A"
		esc   = "\x1b"
		ctrlQ = "\x11"
	)
	working := chat.Event{Type: chat.TurnStarted}
	queued := func(steering, followUp []string) chat.Event {
		return chat.Event{Type: chat.Queue, Queue: &chat.Pending{Steering: steering, FollowUp: followUp}}
	}
	open := func(t *testing.T) (*world, editor) {
		t.Helper()
		e := editor{newEngine(), make(chan string, 10), make(chan bool)}
		w := startWith(t, e.engine, Config{Chat: e})
		w.happen(working)
		return w, e
	}
	asks := func(w *world, e editor, want string) {
		w.t.Helper()
		select {
		case got := <-e.withdraws:
			if got != want {
				w.t.Fatalf("withdrew %q, want %q", got, want)
			}
		case <-time.After(wait):
			w.t.Fatalf("%q was not withdrawn:\n%s", want, w.frame())
		}
	}
	notStopped := func(w *world) {
		w.t.Helper()
		if len(w.engine.stops) > 0 {
			w.t.Fatalf("stopped:\n%s", w.frame())
		}
	}

	t.Run("the last one in view, of those that wait here", func(t *testing.T) {
		w, e := open(t)
		w.type_("uno\r")
		w.gets("uno")
		w.type_("dos" + ctrlQ)
		w.type_("tres\r")
		w.find("│ dos")
		w.type_(up)
		w.find("> dos")
		w.find("Esperan a que termine")
		w.find("│ modificando este")
		w.find("│ tres")
		w.find("Enter decirle ahora")
		w.find("Ctrl+Q dejarlo en la cola")
		w.find("Esc no cambiarlo")
		w.type_(" y medio" + ctrlQ)
		w.accept(nil)
		w.gets("tres")
		w.accept(nil)
		w.gets(later + "dos y medio")
		w.accept(nil)
		if len(e.withdraws) > 0 {
			t.Fatal("the engine did not have it")
		}
	})

	t.Run("one of the engine, and Enter says it now", func(t *testing.T) {
		w, e := open(t)
		w.happen(queued(nil, []string{"a", "b"}))
		w.find("│ b")
		w.type_(up)
		asks(w, e, "later: b")
		e.took <- true
		w.happen(queued(nil, []string{"a"}))
		w.find("> b")
		w.find("│ modificando este")
		w.type_("\r")
		w.gets("b")
		w.accept(nil)
		w.until("the usual keys", func(seen string) bool {
			return !strings.Contains(seen, "modificando este") && strings.Contains(seen, "Esc frenar")
		})
	})

	t.Run("Esc gives it back as it was, without stopping", func(t *testing.T) {
		w, e := open(t)
		w.happen(queued([]string{"a"}, nil))
		w.find("Van ahora")
		w.type_(up)
		asks(w, e, "now: a")
		e.took <- true
		w.happen(queued(nil, nil))
		w.find("> a")
		w.type_(" cambiado")
		w.type_(esc)
		w.gets("a")
		w.accept(nil)
		notStopped(w)
		w.until("an empty box", func(seen string) bool { return !strings.Contains(seen, "cambiado") })
	})

	t.Run("Esc before it comes gives it back too", func(t *testing.T) {
		w, e := open(t)
		w.happen(queued(nil, []string{"a"}))
		w.type_(up)
		asks(w, e, "later: a")
		w.type_(esc)
		e.took <- true
		w.gets(later + "a")
		w.accept(nil)
		notStopped(w)
	})

	t.Run("one that was just used is told", func(t *testing.T) {
		w, e := open(t)
		w.happen(queued([]string{"a"}, nil))
		w.type_(up)
		asks(w, e, "now: a")
		e.took <- false
		w.find("Ya lo usó")
		w.nothingSent()
		w.type_("nuevo\r")
		w.gets("nuevo")
		w.accept(nil)
	})

	t.Run("with something written meanwhile it goes back to the queue", func(t *testing.T) {
		w, e := open(t)
		w.happen(queued(nil, []string{"a"}))
		w.type_(up)
		asks(w, e, "later: a")
		w.type_("otra")
		e.took <- true
		w.gets(later + "a")
		w.accept(nil)
		w.find("> otra")
	})

	t.Run("the one on its way is taken once the engine has it", func(t *testing.T) {
		w, e := open(t)
		w.type_("uno\r")
		w.gets("uno")
		w.find("│ uno")
		w.type_(up)
		w.accept(nil)
		asks(w, e, "now: uno")
		e.took <- true
		w.find("> uno")
		w.find("│ modificando este")
	})

	t.Run("a stop in the middle gives it back in its order", func(t *testing.T) {
		w, e := open(t)
		w.happen(queued(nil, []string{"x", "a"}))
		w.type_(up)
		asks(w, e, "later: a")
		w.type_(esc) // not to change it
		w.type_(esc) // and now to stop
		w.asked()
		w.engine.stopped <- chat.Pending{FollowUp: []string{"x"}}
		e.took <- true
		w.find("> x")
		w.type_("\r")
		w.gets("x\na")
		w.accept(nil)
	})

	t.Run("with nothing waiting up goes through what was sent", func(t *testing.T) {
		e := editor{newEngine(), make(chan string, 10), make(chan bool)}
		w := startWith(t, e.engine, Config{Chat: e}) // at rest
		w.type_("hola\r")
		w.gets("hola")
		w.accept(nil)
		w.type_(up)
		w.find("> hola")
		if len(e.withdraws) > 0 {
			t.Fatal("asked the engine")
		}
	})
}
