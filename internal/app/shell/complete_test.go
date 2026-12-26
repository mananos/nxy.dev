package shell

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/input"
)

func TestComplete(t *testing.T) {
	const up, down, tab = "\x1b[A", "\x1b[B", "\t"

	// shows waits for a screen with every text of with and none of without
	shows := func(w *world, with, without []string) {
		w.t.Helper()
		w.until(strings.Join(with, ", ")+" without "+strings.Join(without, ", "), func(s string) bool {
			for _, text := range with {
				if !strings.Contains(s, text) {
					return false
				}
			}
			for _, text := range without {
				if strings.Contains(s, text) {
					return false
				}
			}
			return true
		})
	}
	open := func(t *testing.T) (*world, *catalog) {
		t.Helper()
		w, c := startCatalog(t, 30)
		w.type_("/")
		shows(w, []string{"5 de 12"}, nil)
		return w, c
	}

	t.Run("lists the commands with what each does", func(t *testing.T) {
		w, _ := open(t)
		shows(w, []string{"Comandos", "› /model", "cambiar el modelo y el esfuerzo", "/sessions", "↓ hay más", "Tab completar"}, nil)
		w.nothingSent()
	})

	t.Run("narrows with each letter and finds with letters apart", func(t *testing.T) {
		w, _ := open(t)
		w.type_("mdl")
		shows(w, []string{"› /model", "1 de 12"}, []string{"/sessions", "hay más"})
		w.type_("\r")
		shows(w, []string{"¿Con cuál seguimos?"}, []string{"Comandos"})
		w.nothingSent()
	})

	t.Run("the commands of the engine are there with theirs", func(t *testing.T) {
		w, _ := open(t)
		w.type_("rev")
		shows(w, []string{"› /revisar", "de revisar"}, nil)
		w.type_("\r")
		w.gets("/revisar")
	})

	t.Run("the arrows go round", func(t *testing.T) {
		w, _ := open(t)
		w.type_(up)
		shows(w, []string{"› /skill:notas"}, []string{"hay más"})
		w.type_(down)
		shows(w, []string{"› /model"}, nil)
		w.type_(down + "\r")
		shows(w, nil, []string{"Comandos"})
		w.nothingSent() // /sessions, of the shell
	})

	t.Run("tab completes", func(t *testing.T) {
		w, _ := open(t)
		w.type_("mdl" + tab)
		shows(w, []string{"> /model "}, []string{"Comandos", "¿Con cuál"})
		w.nothingSent()
	})

	t.Run("enter only completes what lacks something", func(t *testing.T) {
		w, _ := open(t)
		w.type_("ren\r")
		shows(w, []string{"> /rename "}, []string{"Comandos", "Escribí el nombre"})
		w.type_("Lo del login\r")
		shows(w, []string{"La charla ahora se llama"}, nil)
		w.nothingSent()
	})

	t.Run("esc closes it without stopping", func(t *testing.T) {
		w, _ := startCatalog(t, 30)
		w.happen(chat.Event{Type: chat.TurnStarted})
		w.type_("/")
		shows(w, []string{"Comandos"}, nil)
		w.type_("\x1b")
		shows(w, []string{"> /", "Trabajando"}, []string{"Comandos"})
		select {
		case <-w.engine.stops:
			t.Fatal("stopped")
		case <-time.After(4 * input.EscWait):
		}
		w.type_("m")
		shows(w, []string{"› /model"}, nil) // writing opens it again
	})

	t.Run("a path does not open it", func(t *testing.T) {
		w, _ := startCatalog(t, 30)
		w.type_("/etc/hosts")
		shows(w, []string{"> /etc/hosts"}, []string{"Comandos"})
		w.type_("\r")
		w.gets("/etc/hosts")
	})

	t.Run("what was sent before comes back without it", func(t *testing.T) {
		w, _ := startCatalog(t, 30)
		w.type_("antes\r")
		w.gets("antes")
		w.accept(nil)
		w.type_("/revisar\r")
		w.gets("/revisar")
		w.accept(nil)
		w.type_(up)
		shows(w, []string{"> /revisar"}, []string{"Comandos"})
		w.type_(up)
		shows(w, []string{"> antes"}, nil)
	})
}

func TestCompleteArguments(t *testing.T) {
	// shows waits for a screen with every text of with and none of without
	shows := func(w *world, with, without []string) {
		w.t.Helper()
		w.until(strings.Join(with, ", ")+" without "+strings.Join(without, ", "), func(s string) bool {
			for _, text := range with {
				if !strings.Contains(s, text) {
					return false
				}
			}
			for _, text := range without {
				if strings.Contains(s, text) {
					return false
				}
			}
			return true
		})
	}

	t.Run("models", func(t *testing.T) {
		w, c := startCatalog(t, 30)
		w.type_("/model ")
		shows(w, []string{"Modelos", "› alfa/chico", "beta/mediano"}, nil)
		w.type_("gr")
		shows(w, []string{"› alfa/grande"}, []string{"beta/mediano"})
		w.type_("\r")
		c.chose(t, "alfa/grande", nil)
		w.nothingSent()
	})

	t.Run("tab on the command goes on with its arguments", func(t *testing.T) {
		w, c := startCatalog(t, 30)
		w.type_("/mdl\t")
		shows(w, []string{"> /model ", "Modelos", "alfa/grande"}, nil)
		w.type_("med\t")
		shows(w, []string{"> /model beta/mediano", "› beta/mediano"}, nil)
		w.type_("\x1b")
		shows(w, []string{"> /model beta/mediano"}, []string{"Modelos"})
		c.choseNothing(t)
	})

	t.Run("efforts", func(t *testing.T) {
		w, c := startCatalog(t, 30)
		c.levels <- []string{"low", "medium", "high"}
		w.type_("/effort ")
		shows(w, []string{"Esfuerzos", "› low", "medium"}, nil)
		w.type_("hi")
		shows(w, []string{"› high"}, []string{"medium"})
		c.levels <- []string{"low", "medium", "high"} // for choosing it
		w.type_("\r")
		c.chose(t, "high", nil)
		w.nothingSent()
	})

	t.Run("chats by their name", func(t *testing.T) {
		store := newShelf(entry("a", "Lo de la caja"), entry("b", "Lo del login"))
		store.open = map[string]func() (Opened, error){"b": func() (Opened, error) { return Opened{}, errors.New("no") }}
		w, _ := startCatalog(t, 30, func(c *Config, _ *catalog) { c.Sessions, c.ID = store, "ahora" })
		w.type_("/sessions ")
		shows(w, []string{"Charlas", "Lo de la caja", "Lo del login"}, nil)
		w.type_("login")
		shows(w, []string{"› Lo del login", "Charlas  1 de 2"}, nil) // the start names both below
		w.type_("\r")
		store.chose(t, "b")
		w.nothingSent()
	})

	t.Run("providers, asked once while it is written", func(t *testing.T) {
		s := startSigning(t, "es", succeeds, nil)
		s.type_("/login ")
		shows(s.world, []string{"Proveedores", "falta", "solo"}, nil)
		asked := len(s.engine.refreshed())
		for _, key := range "solo" {
			s.type_(string(key))
		}
		shows(s.world, []string{"› solo"}, []string{"falta"})
		if now := len(s.engine.refreshed()); now != asked {
			t.Fatalf("asked %d times more while it was written", now-asked)
		}
		s.type_("\r")
		s.entered("solo key")
	})
}

func TestCompleteFiles(t *testing.T) {
	const tab = "\t"
	shows := func(w *world, with, without []string) {
		w.t.Helper()
		w.until(strings.Join(with, ", ")+" without "+strings.Join(without, ", "), func(s string) bool {
			for _, text := range with {
				if !strings.Contains(s, text) {
					return false
				}
			}
			for _, text := range without {
				if strings.Contains(s, text) {
					return false
				}
			}
			return true
		})
	}
	open := func(t *testing.T) *world {
		t.Helper()
		w, _ := startCatalog(t, 30, func(c *Config, _ *catalog) {
			c.Files = func(context.Context) []string {
				return []string{"README.md", "cmd/nxy/shell.go", "docs/la guia.md", "mal\x1b[2Jo"}
			}
		})
		return w
	}

	t.Run("at lists the files of the project", func(t *testing.T) {
		w := open(t)
		w.type_("@")
		shows(w, []string{"Archivos", "3 de 3", "› README.md", "cmd/nxy/shell.go"}, []string{"/README", "mal"})
		w.type_("\x1b")
		shows(w, []string{"> @"}, []string{"Archivos"})
		w.nothingSent()
	})

	t.Run("enter writes the path without sending", func(t *testing.T) {
		w := open(t)
		w.type_("mira @shgo")
		shows(w, []string{"› cmd/nxy/shell.go"}, []string{"README"})
		w.type_("\r")
		shows(w, []string{"> mira cmd/nxy/shell.go"}, []string{"Archivos", "@"})
		w.nothingSent()
		w.type_("ya\r")
		w.gets("mira cmd/nxy/shell.go ya")
	})

	t.Run("tab quotes a path with spaces", func(t *testing.T) {
		w := open(t)
		w.type_("@guia")
		shows(w, []string{"› docs/la guia.md"}, nil)
		w.type_(tab)
		shows(w, []string{`> "docs/la guia.md"`}, []string{"Archivos"})
		w.nothingSent()
	})

	t.Run("an at inside a word is only text", func(t *testing.T) {
		w := open(t)
		w.type_("yo@md")
		shows(w, []string{"> yo@md"}, []string{"Archivos"})
		w.type_("\r")
		w.gets("yo@md")
	})

	t.Run("without matches enter sends", func(t *testing.T) {
		w := open(t)
		w.type_("@")
		shows(w, []string{"Archivos"}, nil)
		w.type_("zzz")
		shows(w, []string{"> @zzz"}, []string{"Archivos"})
		w.type_("\r")
		w.gets("@zzz")
	})
}
