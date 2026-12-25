package shell

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/session"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

func TestShellHome(t *testing.T) {
	const section = "Seguir una charla"

	aged := func(id, title string, age time.Duration) session.Entry {
		e := entry(id, title)
		e.Summary.Updated = time.Now().Add(-age)
		return e
	}
	three := func() *shelf {
		return newShelf(entry("ahora", ""),
			aged("a", "Login sin salir", 2*time.Hour+time.Minute),
			aged("b", "Shell en dos idiomas", 24*time.Hour+time.Second),
			aged("c", "Sesiones propias", 24*40*time.Hour),
			aged("d", "La cuarta", 24*50*time.Hour))
	}
	// open is a shell on a window of the size given
	open := func(t *testing.T, cols, rows int, c Config) (*engine, *world) {
		t.Helper()
		e := newEngine()
		w := &world{t: t, screen: &screen{input: make(chan []byte), cols: cols, rows: rows}, engine: e, done: make(chan error, 1)}
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		c.Screen, c.Chat, c.Words, c.NoColor, c.Guard = w.screen, e, words.New("es"), true, -1
		go func() { w.done <- Run(ctx, c) }()
		return e, w
	}
	// at is wide enough for the titles to be whole
	at := func(t *testing.T, s *shelf) (*engine, *world) {
		t.Helper()
		return open(t, 150, 44, Config{Sessions: s, ID: "ahora"})
	}
	gone := func(t *testing.T, w *world, text string) {
		t.Helper()
		if got := w.frame(); strings.Contains(got, text) {
			t.Fatalf("%q is shown:\n%s", text, got)
		}
	}

	t.Run("shows the name and the last three with their age", func(t *testing.T) {
		_, w := at(t, three())
		old := time.Now().Add(-24 * 40 * time.Hour).Format("2006-01-02")
		w.sees("▄▀▄", section, "Login sin salir", "hace 2 h", "Shell en dos idiomas", "ayer",
			"Sesiones propias", old, "↓ seguir una charla")
		gone(t, w, "La cuarta")
	})

	t.Run("writing on makes a message, which ends the start", func(t *testing.T) {
		_, w := at(t, three())
		w.sees(section)
		w.type_("cosa\r")
		w.gets("cosa")
		w.accept(nil)
		w.happen(chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.User, ID: "u", Text: "cosa"},
			chat.Event{Type: chat.Text, ID: "t", Delta: "respondido"}, chat.Event{Type: chat.TurnEnded, Result: chat.Done})
		w.sees("respondido")
		gone(t, w, section)
		gone(t, w, "▄▀▄")
	})

	t.Run("a number is a message", func(t *testing.T) {
		_, w := at(t, three())
		w.sees(section)
		w.type_("2\r")
		w.gets("2")
		w.accept(nil)
	})

	t.Run("notices stay in sight", func(t *testing.T) {
		_, w := at(t, three())
		w.happen(chat.Event{Type: chat.Notice, Level: "info", Text: "un aviso"})
		w.sees(section, "un aviso", "▄▀▄")
	})

	t.Run("without conversations there is no section", func(t *testing.T) {
		_, w := at(t, newShelf(entry("ahora", "")))
		w.sees("▄▀▄")
		time.Sleep(100 * time.Millisecond)
		gone(t, w, section)
		w.type_("\x1b[B1\r")
		w.gets("1")
		w.accept(nil)
	})

	t.Run("a damaged one is listed as such", func(t *testing.T) {
		_, w := at(t, newShelf(damaged("rota")))
		w.sees(section, "rota · no se puede")
	})

	t.Run("a narrow window lists them under the name", func(t *testing.T) {
		_, w := open(t, 80, 24, Config{Sessions: three(), ID: "ahora"})
		w.sees(section, "Login sin salir", "hace 2 h")
	})

	t.Run("a resumed one does not show it", func(t *testing.T) {
		e := newEngine()
		w := startWith(t, e, Config{Chat: saved{e, said("vieja", 1)}, Resumed: true, Sessions: three(), ID: "ahora"})
		w.sees("vieja-respuesta-1")
		time.Sleep(100 * time.Millisecond)
		gone(t, w, section)
		gone(t, w, "▄▀▄")
	})

	t.Run("without a provider the list to sign in takes the keys", func(t *testing.T) {
		s := three()
		w := startWith(t, newEngine(), Config{NoProvider: true, Sessions: s, ID: "ahora",
			Login: func(string, chat.LoginWay) (Entered, error) { return Entered{}, nil }})
		w.sees("Entrar a un proveedor")
		time.Sleep(100 * time.Millisecond)
		gone(t, w, section) // it is not offered while the list has the keys
		w.type_("1\r")
		time.Sleep(100 * time.Millisecond)
		select {
		case got := <-s.switched:
			t.Fatalf("opened %q", got)
		default:
		}
	})
}

func TestHomeArrows(t *testing.T) {
	const up, down = "\x1b[A", "\x1b[B"
	open := func(t *testing.T) (*shelf, *engine, *world) {
		t.Helper()
		s := newShelf(entry("ahora", ""), entry("a", "Login sin salir"), entry("b", "Shell en dos idiomas"))
		other := newEngine()
		s.open["b"] = func() (Opened, error) { return Opened{ID: "b", Chat: saved{other, said("otra", 1)}}, nil }
		e := newEngine()
		w := startWith(t, e, Config{Sessions: s, ID: "ahora"})
		w.sees("Seguir una charla", "Login sin salir")
		return s, e, w
	}
	unmarked := func(s string) bool { return !strings.Contains(s, "›") }

	t.Run("arrows choose one and Enter goes on with it", func(t *testing.T) {
		s, e, w := open(t)
		w.type_(down)
		w.sees("› Login sin salir")
		w.type_(down)
		w.sees("› Shell en dos idiomas")
		w.type_(down) // there is none after the last one
		w.type_(up)
		w.sees("› Login sin salir")
		w.type_(down)
		w.sees("› Shell en dos idiomas")
		w.type_("\r")
		s.chose(t, "b")
		w.sees("otra-respuesta-1")
		select {
		case got := <-e.sent:
			t.Fatalf("sent %q", got)
		default:
		}
	})

	t.Run("up from the first and writing go back to the box", func(t *testing.T) {
		_, _, w := open(t)
		w.type_(down)
		w.sees("› Login sin salir")
		w.type_(up)
		w.until("no mark", unmarked)
		w.type_(down)
		w.sees("› Login sin salir")
		w.type_("xyz")
		w.until("written, with no mark", func(s string) bool { return strings.Contains(s, "xyz") && unmarked(s) })
		w.type_(down + "\r") // with something written the arrows are of the box
		w.gets("xyz")
		w.accept(nil)
	})
}
