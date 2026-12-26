package shell

import (
	"context"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/session"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// Paste of a screen whose clipboard is empty.
func (s *screen) Paste(bool) (string, []byte, error) { return "", nil, nil }

func (s *screen) TakesCtrlV() bool { return false }

type clipped struct {
	text  string
	image []byte
	err   error
}

// clip is a screen whose clipboard the test holds: each read is told, and
// waits for what the test gives it.
type clip struct {
	*screen
	asked chan bool // whether it was the selection that was read
	give  chan clipped
}

func (c clip) Paste(selection bool) (string, []byte, error) {
	c.asked <- selection
	got := <-c.give
	return got.text, got.image, got.err
}

func startPaste(t *testing.T, e *engine, c Config) (*world, clip) {
	t.Helper()
	w := &world{t: t, screen: &screen{input: make(chan []byte), cols: 100, rows: 30}, engine: e, done: make(chan error, 1)}
	held := clip{w.screen, make(chan bool, 10), make(chan clipped, 10)}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	c.Screen, c.NoColor, c.Guard = held, true, -1
	if c.Words == nil {
		c.Words = words.New("es")
	}
	if c.Chat == nil {
		c.Chat = e
	}
	go func() { w.done <- Run(ctx, c) }()
	return w, held
}

// reads waits for the clipboard to be read, which gives got.
func (c clip) reads(t *testing.T, selection bool, got clipped) {
	t.Helper()
	c.waits(t, selection)
	c.give <- got
}

// waits waits for the clipboard to be read, and leaves it waiting.
func (c clip) waits(t *testing.T, selection bool) {
	t.Helper()
	select {
	case s := <-c.asked:
		if s != selection {
			t.Fatalf("read the selection: %v, want %v", s, selection)
		}
	case <-time.After(wait):
		t.Fatalf("the clipboard was not read:\n%s", c.visible())
	}
}

func (c clip) notRead(t *testing.T) {
	t.Helper()
	select {
	case <-c.asked:
		t.Fatalf("the clipboard was read:\n%s", c.visible())
	case <-time.After(100 * time.Millisecond):
	}
}

func TestPaste(t *testing.T) {
	const (
		ctrlV  = "\x16"
		right  = "\x1b[<2;5;5M\x1b[<2;5;5m"
		middle = "\x1b[<1;5;5M\x1b[<1;5;5m"
	)
	text := func(s string) clipped { return clipped{text: s} }

	t.Run("several rows go into the box and are not sent", func(t *testing.T) {
		w, c := startPaste(t, newEngine(), Config{})
		w.type_(ctrlV)
		c.reads(t, false, text("uno\r\ndos"))
		w.find("dos")
		w.nothingSent()
		w.type_("\r")
		w.gets("uno\ndos")
	})

	t.Run("orders for a terminal are taken off, whole", func(t *testing.T) {
		w, c := startPaste(t, newEngine(), Config{})
		w.type_(ctrlV)
		c.reads(t, false, text("a\x1b[31mb\x1b]0;título\ac\x03\u202ed\x1b[0m"))
		w.find("abcd")
		w.type_("\x1b[200~ \x1b[1;32me\x1b[0m\x1b[201~\r")
		w.gets("abcd e")
	})

	t.Run("an Enter right after waits for what is pasted", func(t *testing.T) {
		w, c := startPaste(t, newEngine(), Config{})
		w.type_("ya " + ctrlV + "\r")
		c.waits(t, false)
		w.nothingSent()
		c.give <- text("pegado")
		w.gets("ya pegado")
	})

	t.Run("Ctrl+C gives up a slow one, with what waited behind it", func(t *testing.T) {
		w, c := startPaste(t, newEngine(), Config{})
		w.type_(ctrlV + "\r")
		c.waits(t, false)
		w.type_("\x03")
		c.give <- text("tarde")
		w.nothingSent()
		w.type_("hola\r")
		w.gets("hola")
	})

	t.Run("the mouse of each system", func(t *testing.T) {
		w, c := startPaste(t, newEngine(), Config{})
		w.type_(right)
		if runtime.GOOS == "windows" {
			c.reads(t, false, text("derecho"))
			w.find("derecho")
		} else {
			c.notRead(t)
		}
		w.type_(middle)
		if runtime.GOOS == "linux" {
			c.reads(t, true, text("medio"))
			w.find("medio")
		} else {
			c.notRead(t)
		}
	})

	t.Run("an empty clipboard and one that fails are told", func(t *testing.T) {
		w, c := startPaste(t, newEngine(), Config{})
		w.type_(ctrlV)
		c.reads(t, false, text(""))
		w.find("No hay texto para pegar")
		w.type_("hola " + ctrlV + "\r")
		c.reads(t, false, clipped{err: words.NewFault("terminal.paste.remote")})
		w.find("No pude pegar: por SSH")
		w.nothingSent() // the Enter was for the message with what was to be pasted
		w.type_("\r")
		w.gets("hola ")
	})

	t.Run("the search of the models", func(t *testing.T) {
		e := newEngine()
		models := &catalog{engine: e, models: []chat.ModelInfo{{Provider: "alfa", ID: "chico"}, {Provider: "alfa", ID: "grande"}},
			levels: make(chan []string, 10)}
		w, c := startPaste(t, e, Config{Chat: models})
		w.type_("/model\r")
		w.find("chico")
		w.type_(ctrlV)
		c.reads(t, false, text("gran"))
		w.until("filtered", func(s string) bool { return strings.Contains(s, "grande") && !strings.Contains(s, "chico") })
		w.type_("\x1b")
		w.until("the list closed", func(s string) bool { return !strings.Contains(s, "Buscar") })
		// the levels have no search: nothing is read
		models.levels <- []string{"bajo", "alto"}
		w.type_("/effort\r")
		w.find("alto")
		w.type_(ctrlV)
		c.notRead(t)
	})

	t.Run("the search of the sessions", func(t *testing.T) {
		store := newShelf(entry("a", "Lo del login"), entry("b", "Los montos"))
		w, c := startPaste(t, newEngine(), Config{Sessions: store, ID: "a"})
		w.type_("/sessions\r")
		w.find("Los montos")
		w.type_(ctrlV)
		c.reads(t, false, text("montos"))
		w.until("filtered", func(s string) bool { return !strings.Contains(s, "Lo del login") })
	})

	t.Run("the search of the providers", func(t *testing.T) {
		e := newEngine()
		providers := &catalog{engine: e, providers: []chat.Provider{
			{ID: "puesto", Name: "Puesto", Ready: true, Ways: []chat.LoginWay{chat.LoginKey}},
			{ID: "solo", Name: "Solo Clave", Ways: []chat.LoginWay{chat.LoginKey}},
		}}
		w, c := startPaste(t, e, Config{Chat: providers, Login: func(string, chat.LoginWay) (Entered, error) { return Entered{}, nil }})
		w.type_("/login\r")
		w.find("Solo Clave")
		w.type_(ctrlV)
		c.reads(t, false, text("solo"))
		w.until("filtered", func(s string) bool { return !strings.Contains(s, "Puesto") })
	})

	t.Run("the search of the conversation, on one line", func(t *testing.T) {
		w, c := startPaste(t, newEngine(), Config{})
		w.happen(chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.User, ID: "u", Text: "pregunta"},
			chat.Event{Type: chat.TurnEnded, Result: chat.Done})
		w.find("pregunta")
		w.type_("\x06" + ctrlV)
		c.reads(t, false, text("uno\ndos"))
		w.find("uno dos")
	})

	t.Run("the search of the memory", func(t *testing.T) {
		w, c := startPaste(t, newEngine(), Config{Memory: aMemory(), Project: "tienda"})
		w.type_("/memory\r")
		w.find("centavos")
		w.type_(ctrlV)
		c.reads(t, false, text("/IVA"))
		w.until("filtered", func(s string) bool { return strings.Contains(s, "IVA") && !strings.Contains(s, "centavos") })
	})

	t.Run("options take nothing, and an answer that is written takes it", func(t *testing.T) {
		w, c := startPaste(t, newEngine(), Config{})
		w.happen(permission("p", "bash", "ls"))
		w.find("Te pide permiso")
		w.type_(ctrlV + right + middle + "\x1b[200~x\x1b[201~")
		c.notRead(t)
		w.noAnswer()
		w.type_("\r")
		w.answers("p", chat.Answer{Confirmed: yes(true)})
		w.happen(question("i", chat.Ask{Kind: chat.AskInput, Title: "Nombre"}))
		w.find("Nombre")
		w.type_(ctrlV)
		c.reads(t, false, text("juan"))
		w.find("juan")
		w.type_("\r")
		w.answers("i", chat.Answer{Value: "juan"})
	})

	t.Run("a question that comes meanwhile gets none of it", func(t *testing.T) {
		e := newEngine()
		e.records = make(chan session.Record)
		w, c := startPaste(t, e, Config{})
		w.type_(ctrlV + "\r")
		c.waits(t, false)
		w.happen(permission("p", "bash", "ls"))
		w.find("Te pide permiso")
		c.give <- text("tarde")
		w.noAnswer()
		w.type_("\r")
		w.answers("p", chat.Answer{Confirmed: yes(true)})
		w.nothingSent()
	})

	t.Run("the help tells how", func(t *testing.T) {
		for _, lang := range []string{"es", "en"} {
			if said := words.New(lang).Say("shell.help"); !strings.Contains(said, "Ctrl+V") {
				t.Errorf("%s: the help does not tell how to paste:\n%s", lang, said)
			}
		}
	})
}
