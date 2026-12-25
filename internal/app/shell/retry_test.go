package shell

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

func TestRetry(t *testing.T) {
	const (
		ctrlR = "\x12"
		offer = "Ctrl+R reintentar    Enter envía"
	)
	// failed is a shell whose turn, that of the message "hola", ended like that.
	failed := func(t *testing.T, result chat.Result, trouble chat.Trouble) *world {
		t.Helper()
		w := start(t)
		w.type_("hola\r")
		w.gets("hola")
		w.accept(nil)
		w.happen(chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.User, ID: "u", Text: "hola"},
			chat.Event{Type: chat.TurnEnded, Result: result, Trouble: trouble, Text: "se rompió"})
		return w
	}
	offered := func(w *world, want bool) {
		w.t.Helper()
		w.until("the offer to try again as wanted", func(s string) bool { return strings.Contains(s, offer) == want })
	}
	quiet := func(w *world) {
		w.t.Helper()
		select {
		case got := <-w.engine.sent:
			w.t.Fatalf("sent %q:\n%s", got, w.frame())
		case <-time.After(200 * time.Millisecond):
		}
	}

	for name, trouble := range map[string]chat.Trouble{
		"a failure of the provider": chat.TroubleServer,
		"the engine went down":      chat.TroubleCut,
	} {
		t.Run(name+" is tried again, once, keeping what was being written", func(t *testing.T) {
			w := failed(t, chat.Failed, trouble)
			offered(w, true)
			w.type_("borrador")
			w.type_(ctrlR + ctrlR)
			w.gets("hola")
			w.type_(ctrlR) // the engine has not answered
			w.accept(nil)
			w.type_(ctrlR) // nor has the turn started
			quiet(w)
			w.sees("> borrador")
			offered(w, false)
			w.happen(chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.User, ID: "v", Text: "hola"})
			w.type_(ctrlR)
			quiet(w)
			offered(w, false)

			// it failed again: it is offered again
			w.happen(chat.Event{Type: chat.TurnEnded, Result: chat.Failed, Trouble: trouble, Text: "otra vez"})
			offered(w, true)
			w.type_(ctrlR)
			w.gets("hola")
			w.accept(nil)
		})
	}

	t.Run("one that is not taken goes back to the box, and Enter sends it", func(t *testing.T) {
		w := failed(t, chat.Failed, chat.TroubleServer)
		offered(w, true)
		w.type_(ctrlR)
		w.gets("hola")
		w.accept(errors.New("no entra"))
		w.until("back in the box", func(s string) bool { return strings.Contains(s, "> hola") })
		offered(w, false)
		w.type_(ctrlR)
		quiet(w)
		w.type_("\r")
		w.gets("hola")
		w.accept(nil)
	})

	for name, result := range map[string]chat.Result{"a stopped turn": chat.Stopped, "one that ended well": chat.Done} {
		t.Run(name+" is not tried again", func(t *testing.T) {
			w := failed(t, result, "")
			w.type_("borrador")
			w.type_(ctrlR)
			quiet(w)
			w.sees("> borrador")
			offered(w, false)
		})
	}

	t.Run("a resumed chat whose last turn failed", func(t *testing.T) {
		var c chat.Chat
		c.Apply(chat.Event{Type: chat.TurnStarted})
		c.Apply(chat.Event{Type: chat.User, ID: "u", Text: "de antes"})
		c.Apply(chat.Event{Type: chat.TurnEnded, Result: chat.Failed, Trouble: chat.TroubleCut, Text: "se cortó"})
		e := newEngine()
		w := startWith(t, e, Config{Chat: saved{e, c}, Resumed: true})
		offered(w, true)
		w.type_(ctrlR)
		w.gets("de antes")
		w.accept(nil)
	})
}
