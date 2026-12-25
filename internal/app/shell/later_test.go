package shell

import (
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// later marks what the fake engine got through SendLater.
const later = "después: "

func TestSendLater(t *testing.T) {
	working := chat.Event{Type: chat.TurnStarted}

	t.Run("while it works Enter says it now and Ctrl+Q leaves it for the end", func(t *testing.T) {
		w := start(t)
		w.happen(working)
		w.expect("Enter decirle ahora")
		w.expect("Ctrl+Q cuando termine")
		w.type_("uno\r")
		w.gets("uno")
		w.type_("dos\r")
		w.type_("tres\x11")
		w.expect("va ahora: dos")
		w.expect("cuando termine: tres")
		w.accept(nil)
		w.gets("dos")
		w.accept(nil)
		w.gets(later + "tres")
		w.accept(nil)
	})

	t.Run("what the engine holds says which waits for what", func(t *testing.T) {
		w := start(t)
		w.happen(working, chat.Event{Type: chat.Queue,
			Queue: &chat.Pending{Steering: []string{"ya"}, FollowUp: []string{"luego"}}})
		w.expect("va ahora: ya")
		w.expect("cuando termine: luego")
	})

	t.Run("at rest both send", func(t *testing.T) {
		w := start(t)
		w.type_("uno\x11")
		w.gets(later + "uno")
		w.accept(nil)
		w.type_("dos\r")
		w.gets("dos")
		w.accept(nil)
	})

	t.Run("Ctrl+Q with its modifier told apart", func(t *testing.T) {
		w := start(t)
		w.type_("uno\x1b[113;5u")
		w.gets(later + "uno")
		w.accept(nil)
	})

	t.Run("nothing written sends nothing", func(t *testing.T) {
		w := start(t)
		w.type_("\x11")
		w.nothingSent()
	})

	t.Run("a command of the shell runs the same", func(t *testing.T) {
		w := start(t)
		w.happen(working)
		w.type_("/help\x11")
		w.expect("Ctrl+Q")
		w.nothingSent()
	})

	t.Run("a command of the engine is left for the end too", func(t *testing.T) {
		w := start(t)
		w.engine.offered = []chat.CommandInfo{{Name: "revisar"}}
		w.happen(working)
		w.type_("/revisar todo\x11")
		w.gets(later + "/revisar todo")
		w.accept(nil)
	})

	t.Run("Esc gives both back to the box in order", func(t *testing.T) {
		w := start(t)
		w.happen(working)
		w.type_("enviando\r")
		w.gets("enviando")
		w.type_("para el final\x11")
		w.type_("para ya\r")
		w.expect("va ahora: para ya")
		w.type_("\x1b")
		w.asked()
		w.accept(nil)
		w.engine.stopped <- chat.Pending{Steering: []string{"ahora"}, FollowUp: []string{"luego"}}
		w.expect("> ahora")
		w.happen(chat.Event{Type: chat.TurnEnded, Result: chat.Stopped})
		w.nothingSent()
		w.type_("\r")
		w.gets("ahora\nluego\npara el final\npara ya")
		w.accept(nil)
		if strings.Contains(w.frame(), "cuando termine:") {
			t.Fatalf("still waiting:\n%s", w.frame())
		}
	})

	t.Run("with a permission open", func(t *testing.T) {
		w := start(t)
		w.happen(working, permission("1", "bash", "ls"))
		w.type_("\x11") // choosing: there is no message
		w.nothingSent()
		w.type_("espera\x11")
		w.gets(later + "espera")
		w.accept(nil)
		w.noAnswer()
	})

	t.Run("a question that just opened takes no Ctrl+Q", func(t *testing.T) {
		w := startGuarded(t, wait)
		w.happen(working)
		w.type_("borrador")
		w.happen(permission("1", "bash", "ls"))
		w.expect("Te pide permiso")
		w.type_("\x11")
		w.nothingSent()
		w.noAnswer()
	})
}
