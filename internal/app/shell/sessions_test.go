package shell

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/session"
	"github.com/mananos/nxy.dev/v2/internal/shell/input"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// saved is a resumed conversation: an engine with something already said.
type saved struct {
	*engine
	chat chat.Chat
}

func (s saved) Snapshot() (chat.Chat, int) { return s.chat, 0 }

// named is a conversation that tells the titles it is given.
type named struct {
	*engine
	titles  chan string
	refusal chan error
}

func (n named) Rename(title string) error {
	n.titles <- title
	return <-n.refusal
}

// shelf are the saved sessions, as the test decides.
type shelf struct {
	entries  []session.Entry
	open     map[string]func() (Opened, error)
	switched chan string
}

func (s *shelf) List() ([]session.Entry, error) { return s.entries, nil }
func (s *shelf) Sent(int) ([]string, error)     { return nil, nil }
func (s *shelf) Delete(string) (error, error)   { return nil, nil }

func (s *shelf) Switch(id string) (Opened, error) {
	s.switched <- id
	return s.open[id]()
}

func (s *shelf) chose(t *testing.T, want string) {
	t.Helper()
	select {
	case got := <-s.switched:
		if got != want {
			t.Fatalf("opened %q, want %q", got, want)
		}
	case <-time.After(wait):
		t.Fatalf("%q was not opened", want)
	}
}

func entry(id, title string) session.Entry {
	return session.Entry{
		Header:  session.Header{ID: id},
		Summary: session.Summary{First: title, Updated: time.Date(2026, 1, 2, 15, 4, 0, 0, time.UTC)},
	}
}

func damaged(id string) session.Entry {
	return session.Entry{Header: session.Header{ID: id}, Err: errors.New("session: línea rota")}
}

// said is a conversation of n messages and their answers.
func said(prefix string, n int) chat.Chat {
	var c chat.Chat
	for i := 1; i <= n; i++ {
		c.Apply(chat.Event{Type: chat.TurnStarted})
		c.Apply(chat.Event{Type: chat.User, ID: fmt.Sprint("u", i), Text: fmt.Sprintf("%s-pregunta-%d", prefix, i)})
		c.Apply(chat.Event{Type: chat.Text, ID: fmt.Sprint("t", i), Delta: fmt.Sprintf("%s-respuesta-%d", prefix, i)})
		c.Apply(chat.Event{Type: chat.TurnEnded, Result: chat.Done})
	}
	return c
}

func newEngine() *engine {
	return &engine{
		records: make(chan session.Record),
		sent:    make(chan string, 10),
		results: make(chan error),
		stops:   make(chan struct{}, 10),
		stopped: make(chan chat.Pending),
		answers: make(chan answered, 10),
	}
}

// startWith is a shell configured by the test, whose conversation is c.
func startWith(t *testing.T, e *engine, c Config) *world {
	t.Helper()
	w := &world{t: t, screen: &screen{input: make(chan []byte)}, engine: e, done: make(chan error, 1)}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	c.Screen, c.NoColor, c.Guard = w.screen, true, -1
	if c.Words == nil {
		c.Words = words.New("es")
	}
	if c.Chat == nil {
		c.Chat = e
	}
	go func() { w.done <- Run(ctx, c) }()
	return w
}

// using makes the world talk with the engine of the session that was opened.
func (w *world) using(e *engine) { w.engine = e }

func newShelf(entries ...session.Entry) *shelf {
	return &shelf{entries: entries, open: map[string]func() (Opened, error){}, switched: make(chan string, 10)}
}

func TestShellSessions(t *testing.T) {
	const down = "\x1b[B"

	t.Run("the last one is the one to go on with", func(t *testing.T) {
		empty := entry("vacia", "")
		renamed := entry("nombrada", "")
		renamed.Summary.Named = "Sin mensajes"
		for _, c := range []struct {
			entries []session.Entry
			want    string
		}{
			{[]session.Entry{empty, entry("a", "A"), entry("b", "B")}, "a"},
			{[]session.Entry{renamed, entry("a", "A")}, "nombrada"},
			// a damaged one is not skipped in silence: opening it says why
			{[]session.Entry{damaged("rota"), entry("a", "A")}, "rota"},
			{[]session.Entry{empty}, ""},
			{nil, ""},
		} {
			id, ok := Latest(c.entries)
			if id != c.want || ok != (c.want != "") {
				t.Errorf("Latest(%v) = %q, %v; want %q", c.entries, id, ok, c.want)
			}
		}
	})

	t.Run("a resumed one shows the last of it", func(t *testing.T) {
		e := newEngine()
		w := startWith(t, e, Config{Chat: saved{e, said("vieja", 8)}, Resumed: true})
		w.expect("anteriores")
		w.expect("vieja-respuesta-8")
		if strings.Contains(w.screen.text(), "vieja-pregunta-1") {
			t.Fatalf("all of it is shown:\n%s", w.screen.text())
		}
		w.type_("sigo\r")
		w.gets("sigo")
		w.accept(nil)
		w.happen(chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.Text, ID: "n", Delta: "respuesta nueva"})
		w.expect("respuesta nueva")
	})

	t.Run("chooses one of the list and goes on with it", func(t *testing.T) {
		current, other := newEngine(), newEngine()
		s := newShelf(entry("ahora", ""), entry("a", "Arreglar el login"), entry("b", "Otra cosa"))
		s.open["b"] = func() (Opened, error) { return Opened{ID: "b", Chat: saved{other, said("otra", 1)}}, nil }
		w := startWith(t, current, Config{Sessions: s, ID: "ahora"})
		w.type_("/sessions\r")
		w.expect("Elegí la charla")
		w.expect("Arreglar el login")
		w.expect("Otra cosa")
		if strings.Contains(w.screen.text(), "sin título") {
			t.Fatalf("a conversation without messages is listed:\n%s", w.screen.text())
		}
		w.type_(down + "\r")
		s.chose(t, "b")
		w.expect("otra-respuesta-1")
		w.using(other)
		w.type_("seguimos\r")
		w.gets("seguimos")
		w.accept(nil)
		w.happen(chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.Text, ID: "n", Delta: "desde la otra"})
		w.expect("desde la otra")
		// the one left is closed by who switched: that is not a failure to save
		close(current.records)
		time.Sleep(100 * time.Millisecond)
		if strings.Contains(w.screen.text(), "no se guarda") {
			t.Fatalf("the one left is still followed:\n%s", w.screen.text())
		}
		select {
		case got := <-current.sent:
			t.Fatalf("the one left was sent %q", got)
		default:
		}
	})

	t.Run("a folder without conversations says so", func(t *testing.T) {
		w := startWith(t, newEngine(), Config{Sessions: newShelf(entry("ahora", "")), ID: "ahora"})
		w.type_("/sessions\r")
		w.expect("No hay nada para elegir")
	})

	t.Run("the list opens at the start when asked", func(t *testing.T) {
		w := startWith(t, newEngine(), Config{Sessions: newShelf(entry("a", "Arreglar el login")), Pick: true})
		w.expect("Elegí la charla")
		w.expect("Arreglar el login")
	})

	for name, why := range map[string]string{
		"busy":            "la charla está abierta en otro lado",
		"of other engine": "la charla es de otro motor",
		"without Pi file": "no está el archivo de sesión de Pi",
		"damaged":         "session: línea rota",
	} {
		t.Run("one "+name+" is told and the one going on stays", func(t *testing.T) {
			e := newEngine()
			other := entry("a", "La otra")
			if name == "damaged" {
				other = damaged("a")
			}
			s := newShelf(other)
			s.open["a"] = func() (Opened, error) { return Opened{}, errors.New(why) }
			w := startWith(t, e, Config{Sessions: s, ID: "ahora"})
			w.happen(chat.Event{Type: chat.Notice, Text: "lo de antes"})
			w.type_("/sessions\r")
			w.expect("Elegí la charla")
			if name == "damaged" {
				w.expect("no se puede leer")
			} else {
				w.expect("La otra")
			}
			w.type_("\r")
			s.chose(t, "a")
			w.expect(why)
			w.happen(chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.Text, ID: "n", Delta: "sigue viva"})
			w.expect("sigue viva")
			w.type_("sigo\r")
			w.gets("sigo")
		})
	}

	t.Run("does not change while it works", func(t *testing.T) {
		s := newShelf(entry("a", "La otra"))
		w := startWith(t, newEngine(), Config{Sessions: s, ID: "ahora"})
		w.happen(chat.Event{Type: chat.TurnStarted})
		w.type_("/sessions\r")
		w.expect("Elegí la charla") // the start names the other one too
		w.expect("La otra")
		w.type_("\r")
		w.expect("frenalo")
		select {
		case id := <-s.switched:
			t.Fatalf("opened %q", id)
		case <-time.After(100 * time.Millisecond):
		}
	})

	t.Run("a title names the conversation", func(t *testing.T) {
		n := named{newEngine(), make(chan string, 10), make(chan error, 10)}
		w := startWith(t, n.engine, Config{Chat: n})
		n.refusal <- nil
		w.type_("/rename Lo del login\r")
		select {
		case got := <-n.titles:
			if got != "Lo del login" {
				t.Fatalf("title %q", got)
			}
		case <-time.After(wait):
			t.Fatalf("no title:\n%s", w.screen.text())
		}
		w.expect("se llama «Lo del login»")
		n.refusal <- errors.New("disco lleno")
		w.type_("/rename otro\r")
		w.expect("disco lleno")
		w.type_("/rename\r\r") // the first only completes it
		w.expect("Escribí el nombre: /rename nombre")
		w.nothingSent()
	})

	t.Run("exit leaves", func(t *testing.T) {
		w := startWith(t, newEngine(), Config{})
		w.type_("/exit\r")
		w.leaves()
		w.nothingSent()
	})

	t.Run("exit leaves while another one is opening", func(t *testing.T) {
		s := newShelf(entry("a", "La otra"))
		opening := make(chan struct{})
		t.Cleanup(func() { close(opening) })
		s.open["a"] = func() (Opened, error) {
			<-opening
			return Opened{}, errors.New("tarde")
		}
		w := startWith(t, newEngine(), Config{Sessions: s, ID: "ahora"})
		w.type_("/sessions\r")
		w.expect("Elegí la charla")
		w.expect("La otra")
		w.type_("\r")
		s.chose(t, "a")
		w.type_("/exit\r")
		w.leaves()
		w.nothingSent()
	})

	t.Run("help names the commands of sessions", func(t *testing.T) {
		w := startWith(t, newEngine(), Config{})
		w.tall()
		w.type_("/help\r")
		w.expect("/model ")
		w.pageThrough() // under the name at the start it does not all fit
		for _, text := range []string{"/sessions", "/rename", "/exit", "--continue", "--resume"} {
			w.expect(text)
		}
		w.type_("\x1b")
		time.Sleep(4 * input.EscWait)
	})

	// gone is a resumed conversation whose model is not configured any more.
	gone := func() (*catalog, chat.Chat) {
		c := said("vieja", 1)
		c.Model = "alfa/retirado"
		return &catalog{engine: newEngine(), models: []chat.ModelInfo{{Provider: "beta", ID: "mediano"}},
			chosen: make(chan string, 10), refusal: make(chan error, 10)}, c
	}

	t.Run("a model that is gone is told and another one chosen", func(t *testing.T) {
		c, was := gone()
		w := startWith(t, c.engine, Config{Chat: snapshotted{c, was}, Resumed: true, Choose: true})
		w.sees("¿Con cuál seguimos?", "mediano", "alfa/retirado ya no está disponible")
		w.type_("\r")
		c.chose(t, "beta/mediano", nil)
	})

	// the engine also says why, in a notice
	unusable := chat.Event{Type: chat.Notice, Level: "error", Text: "no puedo usar alfa/retirado; elegí otro"}

	t.Run("a missing model the conversation already tells is not told again", func(t *testing.T) {
		c, was := gone()
		was.Apply(unusable)
		w := startWith(t, c.engine, Config{Chat: snapshotted{c, was}, Resumed: true, Choose: true})
		w.expect("¿Con cuál seguimos?")
		w.expect("mediano")
		if got := w.screen.text(); strings.Contains(got, "ya no está disponible") {
			t.Fatalf("said twice:\n%s", got)
		}
	})

	t.Run("nor when it is told afterwards", func(t *testing.T) {
		c, was := gone()
		w := startWith(t, c.engine, Config{Chat: snapshotted{c, was}, Resumed: true, Choose: true})
		w.expect("mediano")
		w.happen(unusable)
		w.expect(unusable.Text)
		if got := w.frame(); strings.Contains(got, "ya no está disponible") || !strings.Contains(got, "¿Con cuál seguimos?") {
			t.Fatalf("frame:\n%s", got)
		}
	})

	t.Run("also when switching to it", func(t *testing.T) {
		c, was := gone()
		s := newShelf(entry("a", "La vieja"))
		s.open["a"] = func() (Opened, error) {
			return Opened{ID: "a", Chat: snapshotted{c, was}, Missing: true}, nil
		}
		w := startWith(t, newEngine(), Config{Sessions: s, ID: "ahora"})
		w.type_("/sessions\r")
		w.expect("La vieja")
		w.type_("\r")
		s.chose(t, "a")
		w.sees("¿Con cuál seguimos?", "mediano", "alfa/retirado ya no está disponible")
		w.type_("\r")
		c.chose(t, "beta/mediano", nil)
	})
}

// snapshotted is a catalog with something already said.
type snapshotted struct {
	*catalog
	chat chat.Chat
}

func (s snapshotted) Snapshot() (chat.Chat, int) { return s.chat, 0 }
