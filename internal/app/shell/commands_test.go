package shell

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/session"
	"github.com/mananos/nxy.dev/v2/internal/shell/input"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// catalog is an engine that also has models, levels and commands of its own.
type catalog struct {
	*engine
	providers []chat.Provider
	models    []chat.ModelInfo
	levels    chan []string // one per Efforts call
	chosen    chan string   // every SetModel and SetEffort
	refusal   chan error    // what each of them returns
	commands  []string
}

func (c *catalog) Models() ([]chat.ModelInfo, error)     { return c.models, nil }
func (c *catalog) Efforts() ([]string, error)            { return <-c.levels, nil }
func (c *catalog) Commands() ([]chat.CommandInfo, error) { return described(c.commands), nil }

// described are commands of the engine with what each does.
func described(names []string) (out []chat.CommandInfo) {
	for _, name := range names {
		out = append(out, chat.CommandInfo{Name: name, About: "de " + name})
	}
	return out
}

func (c *catalog) Providers(string) ([]chat.Provider, error) { return c.providers, nil }

func (c *catalog) SetModel(provider, id string) error {
	c.chosen <- provider + "/" + id
	return <-c.refusal
}

func (c *catalog) SetEffort(level string) error {
	c.chosen <- level
	return <-c.refusal
}

// short is a terminal with few rows.
type short struct {
	*screen
	rows int
}

func (s short) Size() (int, int, error) { return 100, s.rows, nil }

func startCatalog(t *testing.T, rows int, set ...func(*Config, *catalog)) (*world, *catalog) {
	t.Helper()
	w := &world{
		t:      t,
		screen: &screen{input: make(chan []byte), cols: 100, rows: rows},
		engine: &engine{
			records: make(chan session.Record),
			sent:    make(chan string, 10),
			results: make(chan error),
			stops:   make(chan struct{}, 10),
			stopped: make(chan chat.Pending),
			answers: make(chan answered, 10),
		},
		done: make(chan error, 1),
	}
	c := &catalog{
		engine: w.engine,
		models: []chat.ModelInfo{
			{Provider: "alfa", ID: "chico", Name: "Chico"},
			{Provider: "beta", ID: "mediano"},
			{Provider: "alfa", ID: "grande"},
		},
		levels:   make(chan []string, 10),
		chosen:   make(chan string, 10),
		refusal:  make(chan error, 10),
		commands: []string{"revisar", "skill:notas"},
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	config := Config{Screen: short{w.screen, rows}, Chat: c, Words: words.New("es"), NoColor: true, Guard: -1}
	for _, f := range set {
		f(&config, c)
	}
	go func() { w.done <- Run(ctx, config) }()
	return w, c
}

func (c *catalog) chose(t *testing.T, want string, result error) {
	t.Helper()
	c.refusal <- result
	select {
	case got := <-c.chosen:
		if got != want {
			t.Fatalf("chose %q, want %q", got, want)
		}
	case <-time.After(wait):
		t.Fatalf("%q was not chosen", want)
	}
}

func (c *catalog) choseNothing(t *testing.T) {
	t.Helper()
	select {
	case got := <-c.chosen:
		t.Fatalf("chose %q", got)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestShellLanguages(t *testing.T) {
	// texts are what each language says of the same things
	type texts struct {
		help                                                     []string
		unknown, usage, renamed, noSessions, level, nothing      string
		unreadable, noResume, gone, unsaved, saving, back, leave string
	}
	languages := map[string]texts{
		"es": {
			help:       []string{"Ayuda", "Escribir", "Comandos", "elige el modelo", "elige otra charla", "le pone nombre", "esta explicación"},
			unknown:    "No conozco /inventado. /help muestra los comandos.",
			usage:      "Escribí el nombre: /rename nombre",
			renamed:    "La charla ahora se llama «Lo del login».",
			noSessions: "Acá no hay charlas guardadas.",
			level:      "«max» no es un nivel de este modelo.",
			nothing:    "No hay nada para elegir.",
			unreadable: "rota · no se puede leer: la charla está abierta en otro lado",
			noResume:   "la charla no guardó con qué retomarla",
			gone:       "El modelo alfa/retirado ya no está disponible: elegí otro.",
			unsaved:    "La charla ya no se guarda",
			saving:     "no pude guardar la charla: disco lleno",
			back:       "El mensaje volvió a la caja.",
			leave:      "Ctrl+C otra vez para salir",
		},
		"en": {
			help:       []string{"Help", "Typing", "Commands", "choose the model", "choose another chat", "name the chat", "this help"},
			unknown:    "I don't know /inventado. /help shows the commands.",
			usage:      "Type the name: /rename name",
			renamed:    "The chat is now called \"Lo del login\".",
			noSessions: "There are no saved chats in this folder.",
			level:      "\"max\" is not a level of this model.",
			nothing:    "Nothing to choose from.",
			unreadable: "rota · could not be read: this chat is open somewhere else",
			noResume:   "this chat did not save what it needs to be resumed",
			gone:       "The model alfa/retirado is no longer available: choose another one.",
			unsaved:    "The chat is no longer being saved",
			saving:     "could not save the chat: disco lleno",
			back:       "The message is back in the box.",
			leave:      "Ctrl+C again to exit",
		},
	}
	begin := func(t *testing.T, e *engine, c Config, lang string) *world {
		t.Helper()
		c.Words = words.New(lang)
		return startWith(t, e, c)
	}
	for lang, want := range languages {
		t.Run(lang, func(t *testing.T) {
			t.Run("the help, with the same commands", func(t *testing.T) {
				w := begin(t, newEngine(), Config{}, lang)
				w.tall()
				w.type_("/help\r")
				w.expect("Ctrl+J")
				w.pageThrough() // under the name at the start it does not all fit
				w.expect("--resume")
				shown := w.screen.text()
				for _, text := range want.help {
					if !strings.Contains(shown, text) {
						t.Errorf("%q is not in the help:\n%s", text, shown)
					}
				}
				for name := range own {
					if !regexp.MustCompile(`\s/` + name + `\s`).MatchString(shown) {
						t.Errorf("/%s is not in the help:\n%s", name, shown)
					}
				}
			})

			t.Run("what the commands answer", func(t *testing.T) {
				c := &catalog{engine: newEngine(), levels: make(chan []string, 1), commands: nil}
				w := begin(t, c.engine, Config{Chat: c}, lang)
				w.type_("/inventado\r")
				w.expect(want.unknown)
				w.type_("\x15/rename\r\r") // the first only completes it
				w.expect(want.usage)
				w.type_("/rename Lo del login\r")
				w.expect(want.renamed)
				w.type_("/sessions\r")
				w.expect(want.noSessions)
				c.levels <- []string{"off"}
				w.type_("/effort max\r")
				w.expect(want.level)
				w.type_("\x1b")
				time.Sleep(4 * input.EscWait)
				w.type_("/model\r")
				w.expect(want.nothing)
				w.type_("\x1b")
				time.Sleep(4 * input.EscWait)
				w.type_("\x03")
				w.expect(want.leave)
			})

			t.Run("saved chats that cannot be read or gone on with", func(t *testing.T) {
				broken := damaged("rota")
				broken.Err = words.NewFault("sessions.busy")
				s := newShelf(broken)
				s.open["rota"] = func() (Opened, error) { return Opened{}, words.NewFault("conversation.no_resume") }
				w := begin(t, newEngine(), Config{Sessions: s, ID: "ahora"}, lang)
				w.type_("/sessions\r")
				w.expect(want.unreadable)
				w.type_("\r")
				s.chose(t, "rota")
				w.expect(want.noResume)
			})

			t.Run("a model that is gone", func(t *testing.T) {
				was := said("vieja", 1)
				was.Model = "alfa/retirado"
				c := &catalog{engine: newEngine()}
				w := begin(t, c.engine, Config{Chat: snapshotted{c, was}, Resumed: true, Choose: true}, lang)
				w.expect(want.gone)
			})

			t.Run("a chat that cannot be saved", func(t *testing.T) {
				e := newEngine()
				w := begin(t, e, Config{}, lang)
				close(e.records)
				w.expect(want.unsaved)
				w.type_("otra\r")
				w.gets("otra")
				w.accept(words.NewFault("conversation.unsaved").Because(errors.New("disco lleno")))
				w.expect(want.saving)
			})

			t.Run("a failure the chat already tells", func(t *testing.T) {
				w := begin(t, newEngine(), Config{}, lang)
				refused := words.NewFault("conversation.no_resume")
				why := words.New(lang).Error(refused)
				w.happen(chat.Event{Type: chat.Notice, Level: "error", Text: why})
				w.expect(want.noResume)
				w.type_("caro\r")
				w.gets("caro")
				w.accept(refused)
				w.expect(want.back)
				if got := w.screen.text(); strings.Count(got, want.noResume) != 1 {
					t.Fatalf("said again:\n%s", got)
				}
			})
		})
	}
}

func TestShellCommands(t *testing.T) {
	const down = "\x1b[B"

	t.Run("lists the models by provider and changes the one chosen", func(t *testing.T) {
		w, c := startCatalog(t, 30)
		w.happen(chat.Event{Type: chat.Model, Model: "alfa/chico"}, chat.Event{Type: chat.TurnStarted})
		w.type_("/model\r")
		w.expect("¿Con cuál seguimos?")
		w.expect("alfa")
		w.expect("Chico")
		w.expect("en uso")
		w.expect("grande")
		w.expect("beta")
		w.expect("mediano")
		w.type_(down)
		w.expect("› grande")
		w.type_("\r")
		c.chose(t, "alfa/grande", nil)
		w.nothingSent()
		// what the engine says of the provider chosen is shown
		w.happen(chat.Event{Type: chat.Model, Model: "alfa/grande"},
			chat.Event{Type: chat.Notice, Level: "warning", Text: "aviso del proveedor"})
		w.expect("aviso del proveedor")
	})

	t.Run("filters as it is written", func(t *testing.T) {
		w, c := startCatalog(t, 30)
		w.type_("/model\r")
		w.expect("mediano")
		w.type_("media")
		w.expect("Buscar  media")
		w.expect("› mediano")
		if frame := w.screen.text(); strings.Contains(frame[w.screen.seen:], "grande") {
			t.Fatalf("not filtered: %q", frame[w.screen.seen:])
		}
		w.type_("\r")
		c.chose(t, "beta/mediano", nil)
	})

	t.Run("esc closes the list without stopping", func(t *testing.T) {
		w, c := startCatalog(t, 30)
		w.happen(chat.Event{Type: chat.TurnStarted})
		w.type_("/model\r")
		w.expect("mediano")
		w.type_("\x1b")
		w.expect("Trabajando")
		c.choseNothing(t)
		select {
		case <-w.engine.stops:
			t.Fatal("stopped")
		default:
		}
		w.type_("sigue\r")
		w.gets("sigue")
	})

	t.Run("a model given whole changes without a list", func(t *testing.T) {
		w, c := startCatalog(t, 30)
		w.type_("/model beta/mediano\r")
		c.chose(t, "beta/mediano", nil)
	})

	t.Run("a message waits for the change and comes back if it fails", func(t *testing.T) {
		w, c := startCatalog(t, 30)
		w.type_("/model beta/mediano\r")
		w.type_("con el nuevo\r")
		w.nothingSent()
		c.chose(t, "beta/mediano", errors.New("sin credenciales"))
		w.expect("sin credenciales")
		w.nothingSent()
		w.type_("\r")
		w.gets("con el nuevo")
	})

	t.Run("a list that does not fit scrolls", func(t *testing.T) {
		w, c := startCatalog(t, 7)
		w.type_("/model\r")
		w.expect("Chico")
		w.type_(down + down)
		w.expect("beta")
		w.expect("› mediano")
		w.type_("\r")
		c.chose(t, "beta/mediano", nil)
	})

	t.Run("the levels are those of the model in use", func(t *testing.T) {
		w, c := startCatalog(t, 30)
		c.levels <- []string{"off", "low", "high"}
		w.happen(chat.Event{Type: chat.Effort, Effort: "low"})
		w.type_("/effort\r")
		w.expect("Elegí el esfuerzo")
		w.expect("off")
		w.expect("› low")
		w.expect("high")
		w.type_(down + "\r")
		c.chose(t, "high", nil)

		c.levels <- []string{"off"}
		w.type_("/effort high\r")
		w.expect("no es un nivel")
		c.choseNothing(t)
		w.type_("\x1b")
		time.Sleep(4 * input.EscWait) // or what follows would be read with the Esc

		c.levels <- []string{"off", "max"}
		w.type_("/effort max\r")
		c.chose(t, "max", nil)
	})

	t.Run("a command nobody knows is told and not sent", func(t *testing.T) {
		w, _ := startCatalog(t, 30)
		w.type_("/inventado algo\r")
		w.expect("No conozco /inventado")
		w.nothingSent()
		w.type_(" más\r")
		w.expect("No conozco /inventado")
		w.nothingSent()
	})

	t.Run("the old names are not commands any more", func(t *testing.T) {
		for _, text := range []string{
			"/modelo", "/modelo beta/mediano",
			"/ayuda", "/ayuda teclas",
			"/sesiones", "/sesiones primera",
			"/titulo", "/titulo otro",
			"/salir", "/salir ya",
		} {
			t.Run(text, func(t *testing.T) {
				w, c := startCatalog(t, 30)
				w.type_(text + "\r")
				name, _, _ := strings.Cut(text, " ")
				w.expect("No conozco " + name + ". /help muestra los comandos.")
				w.nothingSent()
				w.stays()
				c.choseNothing(t)
				frame := w.frame()
				if !strings.Contains(frame, "> "+text) {
					t.Fatalf("not in the box:\n%s", frame)
				}
				if strings.Contains(frame, "Elegí") || strings.Contains(frame, "Ayuda") {
					t.Fatalf("a list is open:\n%s", frame)
				}
			})
		}
	})

	t.Run("a command of the engine goes as a message", func(t *testing.T) {
		w, _ := startCatalog(t, 30)
		w.type_("/revisar esto\r")
		w.gets("/revisar esto")
		w.accept(nil)
		w.type_("/skill:notas\r")
		w.gets("/skill:notas")
		w.accept(nil)
		w.type_("/etc/hosts no abre\r")
		w.gets("/etc/hosts no abre")
	})

	t.Run("help explains keys and commands", func(t *testing.T) {
		w, _ := startCatalog(t, 40)
		w.type_("/help\r")
		for _, text := range []string{"Ayuda", "/model ", "/effort", "/help"} {
			w.expect(text)
		}
		w.pageThrough() // under the name at the start it does not all fit
		for _, text := range []string{"Enter", "Ctrl+J", "Ctrl+C", "Esc", "--resume"} {
			w.expect(text)
		}
		shown := w.screen.text()
		for _, text := range []string{"/copy", "Shift y arrastrar", "terminal"} {
			if !strings.Contains(shown, text) {
				t.Errorf("%q is not in the help:\n%s", text, shown)
			}
		}
		names := []string{"compact", "config", "copy", "effort", "exit", "help", "login", "memory", "mode", "model", "rename", "sessions", "update"}
		if got := slices.Sorted(maps.Keys(own)); !slices.Equal(got, names) {
			t.Fatalf("own = %q", got)
		}
		for name := range own {
			if !regexp.MustCompile(`\s/` + name + `\s`).MatchString(shown) {
				t.Errorf("/%s is not in the help:\n%s", name, shown)
			}
		}
		if old := regexp.MustCompile(`(^|\s)/(modelo|ayuda|sesiones|titulo|salir)\b`).FindString(shown); old != "" {
			t.Errorf("the help names %q:\n%s", old, shown)
		}
		for _, text := range []string{"elige el modelo", "elige otra charla", "le pone nombre", "sale", "esta explicación"} {
			if !strings.Contains(shown, text) {
				t.Errorf("%q is not in the help:\n%s", text, shown)
			}
		}
		all := strings.ToLower(shown)
		for _, provider := range []string{"claude", "anthropic", "openai", "gemini"} {
			if strings.Contains(all, provider) {
				t.Fatalf("a provider is named: %s", all)
			}
		}
		w.nothingSent()
		w.type_("\x1b")
		time.Sleep(4 * input.EscWait)
		w.type_("hola\r")
		w.gets("hola")
	})

	t.Run("what is written or pasted with the help open closes it and stays", func(t *testing.T) {
		for name, keys := range map[string]string{
			"written": "hola a todos",
			"pasted":  "\x1b[200~hola a todos\x1b[201~",
		} {
			t.Run(name, func(t *testing.T) {
				w, _ := startCatalog(t, 40)
				w.type_("/help\r")
				w.expect("escribir")
				w.type_(keys)
				w.expect("> hola a todos")
				w.nothingSent()
				w.type_("\r")
				w.gets("hola a todos")
			})
		}
	})

	t.Run("enter and esc only close the help", func(t *testing.T) {
		w, _ := startCatalog(t, 40)
		for i, key := range []string{"\r", "\x1b"} {
			w.type_("/help\r")
			w.expect("Ayuda")
			w.type_(key)
			// the help leaves the place of the conversation, and the box stays
			w.until("the help closed", func(s string) bool { return !strings.Contains(s, "Ayuda") })
			time.Sleep(4 * input.EscWait)
			w.nothingSent()
			text := fmt.Sprintf("sigue %d", i)
			w.type_(text + "\r")
			w.gets(text)
			w.accept(nil)
		}
	})
}

func TestModelKeepsFirst(t *testing.T) {
	const down, right = "\x1b[B", "\x1b[C"
	// open has a model saved for the new chats if saved, and what Enter keeps
	// comes out of kept
	open := func(t *testing.T, saved bool, result error) (*world, *catalog, chan string) {
		t.Helper()
		kept := make(chan string, 10)
		var has atomic.Bool
		has.Store(saved)
		w, c := startCatalog(t, 30, func(config *Config, c *catalog) {
			c.models = []chat.ModelInfo{
				{Provider: "alfa", ID: "chico", Efforts: []string{"off", "low", "high"}},
				{Provider: "alfa", ID: "grande", Efforts: []string{"low", "high", "max"}},
			}
			c.levels <- []string{"off", "low", "high"}
			config.HasDefaults = has.Load
			config.KeepDefaults = func(model, effort string) error {
				kept <- model + " " + effort
				if result == nil {
					has.Store(true)
				}
				return result
			}
		})
		w.happen(chat.Event{Type: chat.Model, Model: "alfa/chico"}, chat.Event{Type: chat.Effort, Effort: "low"})
		return w, c, kept
	}
	listed := func(w *world) {
		w.t.Helper()
		w.type_("/model\r")
		w.until("the list", func(s string) bool { return strings.Contains(s, "‹ low ›") })
	}
	shows := func(w *world, texts ...string) {
		w.t.Helper()
		w.until(strings.Join(texts, " and "), func(s string) bool {
			return !slices.ContainsFunc(texts, func(text string) bool { return !strings.Contains(s, text) })
		})
	}
	keeps := func(t *testing.T, kept chan string, want string) {
		t.Helper()
		select {
		case got := <-kept:
			if got != want {
				t.Fatalf("kept %q, want %q", got, want)
			}
		case <-time.After(wait):
			t.Fatal("nothing was kept")
		}
	}
	keptNothing := func(t *testing.T, kept chan string) {
		t.Helper()
		select {
		case got := <-kept:
			t.Fatalf("kept %q", got)
		case <-time.After(100 * time.Millisecond):
		}
	}

	t.Run("enter keeps the first time only", func(t *testing.T) {
		w, c, kept := open(t, false, nil)
		listed(w)
		w.type_(down + right + "\r")
		c.chose(t, "alfa/grande", nil)
		c.chose(t, "high", nil)
		keeps(t, kept, "alfa/grande high")
		shows(w, "y en las nuevas: alfa/grande · high")
		listed(w)
		w.type_("\r")
		c.chose(t, "alfa/chico", nil)
		c.chose(t, "low", nil)
		shows(w, "sólo en esta charla: alfa/chico · low", "Ctrl+S en /model")
		keptNothing(t, kept)
	})

	t.Run("with something saved enter says only this chat", func(t *testing.T) {
		w, c, kept := open(t, true, nil)
		listed(w)
		w.type_(down + "\r")
		c.chose(t, "alfa/grande", nil)
		c.chose(t, "low", nil)
		shows(w, "sólo en esta charla: alfa/grande · low", "Ctrl+S en /model")
		keptNothing(t, kept)
	})

	t.Run("a model written whole", func(t *testing.T) {
		w, c, kept := open(t, false, nil)
		w.type_("/model alfa/grande\r")
		c.chose(t, "alfa/grande", nil)
		c.chose(t, "low", nil)
		keeps(t, kept, "alfa/grande low")
		shows(w, "y en las nuevas: alfa/grande · low")
		w.type_("/model alfa/chico\r")
		c.chose(t, "alfa/chico", nil)
		c.chose(t, "low", nil)
		shows(w, "sólo en esta charla: alfa/chico · low")
		keptNothing(t, kept)
	})

	t.Run("the first time that cannot be saved is told", func(t *testing.T) {
		w, c, _ := open(t, false, errors.New("disco lleno"))
		listed(w)
		w.type_("\r")
		c.chose(t, "alfa/chico", nil)
		c.chose(t, "low", nil)
		shows(w, "no se pudo guardar", "disco lleno")
	})

	t.Run("a level of /effort is not kept", func(t *testing.T) {
		w, c, kept := open(t, false, nil)
		w.type_("/effort high\r")
		c.chose(t, "high", nil)
		keptNothing(t, kept)
	})
}

func TestShellModelAndEffort(t *testing.T) {
	const down, left, right, ctrlS = "\x1b[B", "\x1b[D", "\x1b[C", "\x13"
	// open leaves /model listed on alfa/chico at low, and what is kept for the new
	// chats comes out of kept
	open := func(t *testing.T, result error, set ...func(*Config, *catalog)) (*world, *catalog, chan string) {
		t.Helper()
		kept := make(chan string, 10)
		all := append([]func(*Config, *catalog){func(config *Config, c *catalog) {
			c.models = []chat.ModelInfo{
				{Provider: "alfa", ID: "chico", Efforts: []string{"off", "low", "high"}},
				{Provider: "beta", ID: "mediano", Efforts: []string{"off"}},
				{Provider: "alfa", ID: "grande", Efforts: []string{"low", "high", "max"}},
			}
			config.KeepDefaults = func(model, effort string) error {
				kept <- model + " " + effort
				return result
			}
		}}, set...)
		w, c := startCatalog(t, 30, all...)
		w.happen(chat.Event{Type: chat.Model, Model: "alfa/chico"}, chat.Event{Type: chat.Effort, Effort: "low"})
		w.type_("/model\r")
		w.until("the list", func(s string) bool { return strings.Contains(s, "‹ low ›") })
		return w, c, kept
	}
	shows := func(w *world, texts ...string) {
		w.t.Helper()
		w.until(strings.Join(texts, " and "), func(s string) bool {
			return !slices.ContainsFunc(texts, func(text string) bool { return !strings.Contains(s, text) })
		})
	}
	keptNothing := func(t *testing.T, kept chan string) {
		t.Helper()
		select {
		case got := <-kept:
			t.Fatalf("kept %q", got)
		case <-time.After(100 * time.Millisecond):
		}
	}

	t.Run("the levels and the keys are those of the model marked", func(t *testing.T) {
		w, _, _ := open(t, nil)
		shows(w, "› chico", "✓ en uso", "‹ low ›", "Enter", "Ctrl+S", "Esc")
		w.type_(down)
		shows(w, "› grande", "‹ low ›")
		w.type_(down)
		shows(w, "› mediano", "‹ — ›")
	})

	t.Run("enter applies the model and then the level", func(t *testing.T) {
		w, c, kept := open(t, nil)
		w.type_(down + right)
		shows(w, "‹ high ›")
		w.type_("\r")
		c.chose(t, "alfa/grande", nil)
		c.chose(t, "high", nil)
		keptNothing(t, kept)
	})

	t.Run("only the level", func(t *testing.T) {
		w, c, _ := open(t, nil)
		w.type_(left + "\r")
		c.chose(t, "alfa/chico", nil)
		c.chose(t, "off", nil)
	})

	t.Run("only the model", func(t *testing.T) {
		w, c, _ := open(t, nil)
		w.type_(down + "\r")
		c.chose(t, "alfa/grande", nil)
		c.chose(t, "low", nil)
	})

	t.Run("a model without the level in use keeps its own", func(t *testing.T) {
		w, c, _ := open(t, nil)
		w.type_(down + down + "\r")
		c.chose(t, "beta/mediano", nil)
		c.choseNothing(t)
	})

	t.Run("the filter and the levels", func(t *testing.T) {
		w, c, _ := open(t, nil)
		w.type_("gran" + right + "\r")
		c.chose(t, "alfa/grande", nil)
		c.chose(t, "high", nil)
	})

	t.Run("esc changes nothing", func(t *testing.T) {
		w, c, kept := open(t, nil)
		w.type_(down + right + "\x1b")
		c.choseNothing(t)
		keptNothing(t, kept)
	})

	t.Run("Ctrl+S applies both and keeps them", func(t *testing.T) {
		w, c, kept := open(t, nil)
		w.type_(down + right + ctrlS)
		c.chose(t, "alfa/grande", nil)
		c.chose(t, "high", nil)
		select {
		case got := <-kept:
			if got != "alfa/grande high" {
				t.Fatalf("kept %q", got)
			}
		case <-time.After(wait):
			t.Fatal("nothing was kept")
		}
		shows(w, "y en las nuevas", "alfa/grande")
	})

	t.Run("what cannot be kept is told", func(t *testing.T) {
		w, c, _ := open(t, errors.New("disco lleno"))
		w.type_(ctrlS)
		c.chose(t, "alfa/chico", nil)
		c.chose(t, "low", nil)
		shows(w, "no se pudo guardar", "disco lleno")
	})

	t.Run("a model refused is not kept", func(t *testing.T) {
		w, c, kept := open(t, nil)
		w.type_(down + ctrlS)
		c.chose(t, "alfa/grande", errors.New("sin credenciales"))
		shows(w, "sin credenciales")
		c.choseNothing(t)
		keptNothing(t, kept)
	})

	t.Run("a model written whole is chosen as in the list", func(t *testing.T) {
		w, c, kept := open(t, nil)
		w.type_("\x1b")
		time.Sleep(4 * input.EscWait)
		w.type_("/model alfa/grande\r")
		c.chose(t, "alfa/grande", nil)
		c.chose(t, "low", nil)
		keptNothing(t, kept)
	})

	t.Run("the providers not signed in go last and lead to the login", func(t *testing.T) {
		entered := make(chan string, 1)
		w, c, _ := open(t, nil, func(config *Config, c *catalog) {
			c.providers = []chat.Provider{
				{ID: "alfa", Name: "Alfa", Ready: true, Ways: []chat.LoginWay{chat.LoginKey}},
				{ID: "gama", Name: "Gama", Ways: []chat.LoginWay{chat.LoginKey}},
			}
			config.Login = func(provider string, way chat.LoginWay) (Entered, error) {
				entered <- provider + " " + string(way)
				return Entered{}, nil
			}
		})
		shows(w, "mediano", "Gama · falta entrar")
		w.type_(down + down + down + ctrlS) // there is nothing to keep of it
		c.choseNothing(t)
		w.type_("\r")
		select {
		case got := <-entered:
			if got != "gama key" {
				t.Fatalf("entered %q", got)
			}
		case <-time.After(wait):
			t.Fatal("the login was not entered")
		}
	})
}

// consulted is an engine whose commands are not told until the gate is closed.
type consulted struct {
	*engine
	gate chan struct{}
	err  error
}

func (c consulted) Commands() ([]chat.CommandInfo, error) {
	<-c.gate
	return described([]string{"revisar"}), c.err
}

func TestCommandConsulted(t *testing.T) {
	begin := func(t *testing.T, err error) (*world, consulted) {
		t.Helper()
		c := consulted{engine: newEngine(), gate: make(chan struct{}), err: err}
		return startWith(t, c.engine, Config{Chat: c}), c
	}

	t.Run("stopped meanwhile, it goes back to the box", func(t *testing.T) {
		w, c := begin(t, nil)
		w.type_("/revisar\r")
		w.sees("▌  /revisar")
		w.type_("\x1b")
		w.asked()
		w.engine.stopped <- chat.Pending{}
		close(c.gate)
		w.sees("> /revisar")
		w.nothingSent()
	})

	t.Run("one that cannot be consulted is told and goes back", func(t *testing.T) {
		w, c := begin(t, errors.New("no-pude-consultar"))
		w.type_("/revisar\r")
		w.sees("▌  /revisar")
		close(c.gate)
		w.sees("no-pude-consultar", "> /revisar")
		w.nothingSent()
	})

	t.Run("a command written while another chat opens goes back to the box", func(t *testing.T) {
		store := newShelf(entry("a", "charla guardada"))
		e := newEngine()
		opening := make(chan struct{})
		store.open["a"] = func() (Opened, error) {
			<-opening
			return Opened{ID: "a", Chat: e}, nil
		}
		w := startWith(t, e, Config{Sessions: store, ID: "b"})
		w.type_("/sessions\r")
		w.sees("charla guardada")
		w.type_("\r")
		store.chose(t, "a")
		w.sees(words.New("es").Say("shell.opening"))
		w.type_("/help\r")
		w.sees("> /help")
		if frame := w.frame(); strings.Contains(frame, "Ayuda") {
			t.Fatalf("it ran:\n%s", frame)
		}
		close(opening)
		w.until("opened", func(s string) bool { return !strings.Contains(s, words.New("es").Say("shell.opening")) })
		w.sees("> /help")
		w.nothingSent()
	})
}
