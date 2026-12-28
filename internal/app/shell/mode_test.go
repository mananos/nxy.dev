package shell

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// SetMode tells the test which mode was chosen, like the other changes.
func (c *catalog) SetMode(m chat.Mode) error {
	c.chosen <- "mode " + string(m)
	return <-c.refusal
}

func TestShellMode(t *testing.T) {
	const down, ctrlS = "\x1b[B", "\x13"

	// start is a shell whose saved modes are told in kept.
	start := func(t *testing.T, set ...func(*Config, *catalog)) (*world, *catalog, chan chat.Mode) {
		t.Helper()
		kept := make(chan chat.Mode, 10)
		keeps := func(c *Config, _ *catalog) {
			c.Modes.Keep = func(m chat.Mode) error { kept <- m; return nil }
		}
		w, c := startCatalog(t, 30, append([]func(*Config, *catalog){keeps}, set...)...)
		return w, c, kept
	}
	saved := func(t *testing.T, kept chan chat.Mode, want chat.Mode) {
		t.Helper()
		select {
		case got := <-kept:
			if got != want {
				t.Fatalf("kept %q, want %q", got, want)
			}
		case <-time.After(wait):
			t.Fatalf("%q was not kept", want)
		}
	}
	unsaved := func(t *testing.T, kept chan chat.Mode) {
		t.Helper()
		select {
		case got := <-kept:
			t.Fatalf("kept %q", got)
		case <-time.After(100 * time.Millisecond):
		}
	}
	open := func(w *world) {
		w.t.Helper()
		w.type_("/mode\r")
		w.sees("¿Cuánto querés que pregunte?")
	}

	t.Run("lists the four with what each does and marks the one in use", func(t *testing.T) {
		w, c, _ := start(t)
		open(w)
		w.sees("Manual", "Dinámico", "Auto", "Yolo", "Pregunta antes de editar y de correr comandos",
			"push, rebase, PR y servidores", "antes de que corra; gasta más", "antes de borrar, sí", "Ctrl+S y las nuevas")
		for _, l := range strings.Split(w.frame(), "\n") {
			if strings.Contains(l, "✓ en uso") && !strings.Contains(l, "Manual") {
				t.Errorf("marked: %q", l)
			}
		}
		w.sees("✓ en uso")
		w.type_("\x1b")
		w.lacks("¿Cuánto querés que pregunte?")
		c.choseNothing(t)
	})

	t.Run("Enter changes only this chat, also in the middle of a turn", func(t *testing.T) {
		w, c, kept := start(t)
		w.happen(chat.Event{Type: chat.TurnStarted})
		open(w)
		w.type_(down + "\r")
		c.chose(t, "mode dynamic", nil)
		w.sees("modo Dinámico", "Quedó sólo en esta charla: Dinámico.")
		unsaved(t, kept)
		// and it is the one marked now
		open(w)
		w.type_("\r")
		c.chose(t, "mode dynamic", nil)
		unsaved(t, kept)
	})

	t.Run("Ctrl+S keeps it for the new chats, Yolo too, and Manual shows nothing", func(t *testing.T) {
		w, c, kept := start(t)
		open(w)
		w.type_(down + down + down + ctrlS)
		c.chose(t, "mode yolo", nil)
		saved(t, kept, chat.ModeYolo)
		w.sees("modo Yolo", "Quedó en esta charla y en las nuevas: Yolo.")
		w.type_("/mode manual\r")
		c.chose(t, "mode manual", nil)
		w.lacks("modo Yolo", "modo Manual", "modo Dinámico")
		unsaved(t, kept)
	})

	t.Run("choosing Auto says that it asks the model more", func(t *testing.T) {
		w, c, kept := start(t)
		open(w)
		w.type_(down + down + "\r")
		c.chose(t, "mode auto", nil)
		w.sees("modo Auto", "Quedó sólo en esta charla: Auto.", "pedido de más al modelo")
		unsaved(t, kept)
	})

	t.Run("the argument chooses at once, and a wrong one lists them", func(t *testing.T) {
		w, c, kept := start(t)
		w.type_("/mode yolo\r")
		c.chose(t, "mode yolo", nil)
		w.sees("modo Yolo")
		w.type_("/mode turbo\r")
		w.sees("«turbo» no es un modo", "¿Cuánto querés que pregunte?")
		c.choseNothing(t)
		unsaved(t, kept)
	})

	t.Run("one the engine does not take is not shown", func(t *testing.T) {
		w, c, kept := start(t)
		w.type_("/mode yolo\r")
		c.chose(t, "mode yolo", errors.New("no-se-pudo"))
		w.sees("no-se-pudo")
		w.lacks("modo Yolo")
		unsaved(t, kept)
	})

	t.Run("without a way to keep it, Ctrl+S does nothing", func(t *testing.T) {
		w, c := startCatalog(t, 30)
		open(w)
		w.sees("Enter esta charla")
		w.lacks("Ctrl+S")
		w.type_(down + ctrlS)
		c.choseNothing(t)
	})

	t.Run("it starts on the one it was opened with, and says it in the header", func(t *testing.T) {
		w, _, _ := start(t, func(c *Config, _ *catalog) { c.Modes.Start, c.Project = chat.ModeDynamic, "tienda" })
		w.sees("modo Dinámico")
		spoken(w)
		w.sees("tienda", "modo Dinámico")
	})

	t.Run("another chat starts on the one of the opening again", func(t *testing.T) {
		store := newShelf(entry("b", "Lo del login"))
		store.open = map[string]func() (Opened, error){"b": func() (Opened, error) {
			return Opened{ID: "b", Chat: newEngine()}, nil
		}}
		w, c, _ := start(t, func(c *Config, _ *catalog) { c.Sessions, c.ID = store, "ahora" })
		w.type_("/mode yolo\r")
		c.chose(t, "mode yolo", nil)
		w.sees("modo Yolo")
		w.type_("/sessions ")
		w.sees("Charlas", "Lo del login") // the list: the start names the chat too
		w.type_("\r")
		store.chose(t, "b")
		w.lacks("modo Yolo")
	})

	t.Run("in English too", func(t *testing.T) {
		w, c, _ := start(t, func(c *Config, _ *catalog) { c.Words = words.New("en") })
		w.type_("/mode\r")
		w.sees("How much should it ask?", "Manual", "Dynamic", "Auto", "Yolo", "before it runs; costs more", "Asks before editing and before running commands",
			"Ctrl+S new ones too")
		w.type_(down + "\r")
		c.chose(t, "mode dynamic", nil)
		w.sees("Dynamic mode")
	})
}
