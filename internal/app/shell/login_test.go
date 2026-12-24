package shell

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// signer is an engine with providers to sign in to, and models.
type signer struct {
	*engine
	mu        sync.Mutex
	providers []chat.Provider
	models    []chat.ModelInfo
	asked     []string // the refresh of every Providers call
}

func (s *signer) Providers(refresh string) ([]chat.Provider, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = append(s.asked, refresh)
	return append([]chat.Provider(nil), s.providers...), nil
}

func (s *signer) Models() ([]chat.ModelInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.models, nil
}

// ready says from now on that provider is signed in, with a model of its own.
func (s *signer) ready(provider string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.providers {
		if s.providers[i].ID == provider {
			s.providers[i].Ready = true
			s.models = append(s.models, chat.ModelInfo{Provider: provider, ID: "nuevo-de-" + provider})
		}
	}
}

func (s *signer) refreshed() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.asked...)
}

// broken is a terminal that cannot be taken back after lending it.
type broken struct {
	*screen
	err error
}

func (b broken) Lend(run func()) error {
	run()
	return b.err
}

// signing is a shell whose providers and logins the test decides.
type signing struct {
	*world
	engine *signer
	calls  chan string // "provider way" of every login
	before chan string // what was on the screen when each one began
}

// signIn is what the program of a provider does.
type signIn func(s *signer, provider string) (Entered, error)

func succeeds(s *signer, provider string) (Entered, error) {
	s.ready(provider)
	return Entered{}, nil
}

func startSigning(t *testing.T, lang string, program signIn, set func(*Config)) *signing {
	t.Helper()
	e := newEngine()
	s := &signing{
		engine: &signer{
			engine: e,
			providers: []chat.Provider{
				{ID: "falta", Name: "Falta Uno", Ways: []chat.LoginWay{chat.LoginBrowser, chat.LoginNoBrowser, chat.LoginKey}},
				{ID: "puesto", Name: "Puesto", Ready: true, Ways: []chat.LoginWay{chat.LoginKey}},
				{ID: "solo", Name: "Solo Clave", Ways: []chat.LoginWay{chat.LoginKey}},
			},
			models: []chat.ModelInfo{{Provider: "puesto", ID: "usado"}},
		},
		calls:  make(chan string, 10),
		before: make(chan string, 10),
	}
	out := &screen{input: make(chan []byte)}
	c := Config{Screen: out, Chat: s.engine, Words: words.New(lang), NoColor: true, Guard: -1,
		Login: func(provider string, way chat.LoginWay) (Entered, error) {
			s.before <- out.text()
			s.calls <- provider + " " + string(way)
			return program(s.engine, provider)
		}}
	if set != nil {
		set(&c)
		if b, ok := c.Screen.(broken); ok {
			b.screen = out
			c.Screen = b
		}
	}
	s.world = &world{t: t, screen: out, engine: e, done: make(chan error, 1)}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { s.world.done <- Run(ctx, c) }()
	return s
}

func (s *signing) entered(want string) {
	s.t.Helper()
	select {
	case got := <-s.calls:
		if got != want {
			s.t.Fatalf("entered %q, want %q", got, want)
		}
	case <-time.After(wait):
		s.t.Fatalf("%q was not entered:\n%s", want, s.screen.text())
	}
}

func (s *signing) enteredNothing() {
	s.t.Helper()
	select {
	case got := <-s.calls:
		s.t.Fatalf("entered %q", got)
	case <-time.After(100 * time.Millisecond):
	}
}

// esc closes what is open and lets what follows be read apart.
func (s *signing) esc() {
	s.type_("\x1b")
	time.Sleep(100 * time.Millisecond)
}

func TestShellLogin(t *testing.T) {
	type texts struct {
		title, ready, missing, way, browser, noBrowser, key      string
		lending, done, cancelled, failed, code, out, retry, busy string
		pick, help, incomplete                                   string
	}
	languages := map[string]texts{
		"es": {
			title: "Entrar a un proveedor", ready: "Listos", missing: "Sin entrar", way: "Cómo entrar a Falta Uno",
			browser: "Con la cuenta, abriendo el navegador", noBrowser: "Con la cuenta, sin abrir el navegador", key: "Con una clave",
			lending: "Le paso la terminal al programa de Solo Clave", done: "Entraste a Solo Clave.",
			cancelled: "Cancelaste la entrada a Solo Clave.", failed: "No se pudo entrar a Solo Clave", code: "código 3",
			out: "Solo Clave sigue sin entrar.", retry: "/login solo",
			busy: "Está trabajando: esperá a que termine o frenalo con Esc antes de entrar a un proveedor.",
			pick: "Elegí el modelo: solo/", help: "entra a un proveedor",
			incomplete: "No se completó la entrada a Solo Clave: se canceló o falló",
		},
		"en": {
			title: "Sign in to a provider", ready: "Ready", missing: "Not signed in", way: "How to sign in to Falta Uno",
			browser: "With your account, opening the browser", noBrowser: "With your account, without opening the browser", key: "With a key",
			lending: "Handing the terminal to the program of Solo Clave", done: "You are signed in to Solo Clave.",
			cancelled: "You cancelled signing in to Solo Clave.", failed: "Could not sign in to Solo Clave", code: "code 3",
			out: "Solo Clave is still not signed in.", retry: "/login solo",
			busy: "It is working: wait for it to finish or stop it with Esc before signing in to a provider.",
			pick: "Choose the model: solo/", help: "sign in to a provider",
			incomplete: "Signing in to Solo Clave was not completed: it was cancelled or it failed",
		},
	}
	const down = "\x1b[B"

	for lang, want := range languages {
		t.Run(lang, func(t *testing.T) {
			t.Run("the list has the ready ones apart and goes back to the chat", func(t *testing.T) {
				s := startSigning(t, lang, succeeds, nil)
				s.happen(chat.Event{Type: chat.Model, Model: "puesto/usado"})
				s.type_("/login\r")
				s.expect(want.title)
				s.expect(want.ready)
				s.expect("Puesto")
				s.expect(want.missing)
				s.expect("Falta Uno")
				s.expect("Solo Clave")
				s.type_(down + down + "\r") // the only way of the last one is not asked
				s.entered("solo key")
				if got := <-s.before; !strings.Contains(got, want.lending) {
					t.Fatalf("not told before lending:\n%s", got)
				}
				s.expect(want.done)
				if got := s.engine.refreshed(); len(got) != 2 || got[0] != "" || got[1] != "solo" {
					t.Fatalf("refreshed %q", got)
				}
				s.type_("sigue\r")
				s.gets("sigue")
				if strings.Contains(s.screen.text(), want.pick) {
					t.Fatal("the models open with a usable one")
				}
			})

			t.Run("the way is chosen, the account and the browser first", func(t *testing.T) {
				s := startSigning(t, lang, succeeds, nil)
				s.type_("/login falta\r")
				s.expect(want.way)
				s.expect("→ " + want.browser)
				s.expect(want.noBrowser)
				s.expect(want.key)
				if strings.Contains(s.screen.text(), "Solo Clave") {
					t.Fatal("the list of providers was not skipped")
				}
				s.enteredNothing()
				s.type_(down + "\r")
				s.entered("falta no_browser")
			})

			t.Run("a name with one way goes straight and the models open without a usable one", func(t *testing.T) {
				s := startSigning(t, lang, succeeds, nil)
				s.type_("/login solo\r")
				s.entered("solo key")
				s.expect(want.done)
				s.expect(want.pick)
				s.expect("nuevo-de-solo")
			})

			for name, c := range map[string]struct {
				program signIn
				says    []string
			}{
				"cancelled": {func(*signer, string) (Entered, error) { return Entered{Code: 1, Interrupted: true}, nil },
					[]string{want.cancelled}},
				"failed": {func(*signer, string) (Entered, error) { return Entered{Code: 3}, nil },
					[]string{want.incomplete, want.code}},
				"no program": {func(*signer, string) (Entered, error) {
					return Entered{}, words.NewFault("pi.program.not_found", "program", "claude").Because(errors.New("no está"))
				}, []string{want.failed, "claude"}},
				"still out": {func(*signer, string) (Entered, error) { return Entered{}, nil }, []string{want.out}},
			} {
				t.Run(name, func(t *testing.T) {
					s := startSigning(t, lang, c.program, nil)
					s.type_("/login solo\r")
					s.entered("solo key")
					for _, text := range c.says {
						s.expect(text)
					}
					s.expect(want.retry)
					s.stays()
					s.type_("sigue\r")
					s.gets("sigue")
				})
			}

			t.Run("a Ctrl+C after the login was saved does not cancel it", func(t *testing.T) {
				s := startSigning(t, lang, func(e *signer, provider string) (Entered, error) {
					e.ready(provider)
					return Entered{Interrupted: true}, nil
				}, nil)
				s.type_("/login solo\r")
				s.entered("solo key")
				s.expect(want.done)
				s.expect(want.pick)
			})

			t.Run("busy when asked", func(t *testing.T) {
				for name, busy := range map[string]func(*signing){
					"a turn": func(s *signing) { s.happen(chat.Event{Type: chat.TurnStarted}) },
					"a message": func(s *signing) {
						s.type_("uno\r")
						s.gets("uno")
					},
					"a question": func(s *signing) {
						s.happen(chat.Event{Type: chat.Question, ID: "q", Question: &chat.Ask{Kind: chat.AskConfirm, Title: "¿va?"}})
					},
				} {
					t.Run(name, func(t *testing.T) {
						s := startSigning(t, lang, succeeds, nil)
						busy(s)
						s.type_("/login solo\r")
						s.expect(want.busy)
						s.enteredNothing()
						if got := s.engine.refreshed(); len(got) != 0 {
							t.Fatalf("asked for providers: %q", got)
						}
					})
				}
			})

			t.Run("busy when lending", func(t *testing.T) {
				s := startSigning(t, lang, succeeds, nil)
				s.type_("/login\r")
				s.expect("Solo Clave")
				s.happen(chat.Event{Type: chat.TurnStarted})
				s.type_(down + down + "\r")
				s.expect(want.busy)
				s.enteredNothing()
			})

			t.Run("the help names it", func(t *testing.T) {
				s := startSigning(t, lang, succeeds, nil)
				s.type_("/help\r")
				s.expect("/login")
				s.expect(want.help)
			})
		})
	}

	t.Run("an unknown name opens the list filtered", func(t *testing.T) {
		s := startSigning(t, "es", succeeds, nil)
		s.type_("/login cla\r")
		s.expect("Entrar a un proveedor: cla")
		s.expect("→ Solo Clave")
		if frame := s.frame(); strings.Contains(frame, "Falta Uno") {
			t.Fatalf("not filtered:\n%s", frame)
		}
		s.enteredNothing()
		s.type_("\r")
		s.entered("solo key")
	})

	t.Run("a message rejected for the login comes back and is not sent", func(t *testing.T) {
		s := startSigning(t, "es", succeeds, nil)
		s.happen(chat.Event{Type: chat.Model, Model: "puesto/usado"})
		s.type_("mi pedido\r")
		s.gets("mi pedido")
		s.accept(&chat.Problem{Trouble: chat.TroubleLogin, Err: errors.New("vencida")})
		s.expect("vencida")
		s.expect("> mi pedido")
		s.type_("\x15/login solo\r")
		s.entered("solo key")
		s.expect("Entraste a Solo Clave.")
		s.expect("> mi pedido")
		s.nothingSent()
		s.type_("\r")
		s.gets("mi pedido")
	})

	t.Run("a terminal that does not come back ends the shell", func(t *testing.T) {
		gone := errors.New("se perdió la terminal")
		s := startSigning(t, "es", succeeds, func(c *Config) { c.Screen = broken{err: gone} })
		s.type_("/login solo\r")
		s.entered("solo key")
		select {
		case err := <-s.done:
			if !errors.Is(err, gone) {
				t.Fatalf("err = %v", err)
			}
		case <-time.After(wait):
			t.Fatalf("still there:\n%s", s.screen.text())
		}
	})
}

func TestShellNoProvider(t *testing.T) {
	const (
		title  = "Entrar a un proveedor"
		closed = "/login para entrar o /exit para salir"
	)

	t.Run("the list of sessions follows the login", func(t *testing.T) {
		s := startSigning(t, "es", succeeds, func(c *Config) {
			c.NoProvider, c.Pick = true, true
			c.Sessions = newShelf(entry("a", "charla guardada"))
		})
		s.expect(title)
		if strings.Contains(s.screen.text(), "charla guardada") {
			t.Fatalf("the sessions are listed first:\n%s", s.screen.text())
		}
		s.esc()
		s.expect(closed)
		s.type_("/login solo\r")
		s.entered("solo key")
		s.expect("charla guardada")
	})

	t.Run("what is written while such a chat opens goes back to the box", func(t *testing.T) {
		store := newShelf(entry("a", "charla guardada"))
		s := startSigning(t, "es", succeeds, func(c *Config) { c.Sessions, c.ID = store, "b" })
		opening := make(chan struct{})
		store.open["a"] = func() (Opened, error) {
			<-opening
			return Opened{ID: "a", Chat: s.engine, NoProvider: true}, nil
		}
		s.type_("/sessions\r")
		s.expect("charla guardada")
		s.type_("\r")
		store.chose(t, "a")
		s.type_("hola\r")
		s.expect("en cola: hola")
		close(opening)
		s.expect(title)
		s.esc()
		s.expect("> hola")
		s.nothingSent()
	})

	t.Run("changing to a chat without a provider offers to sign in", func(t *testing.T) {
		store := newShelf(entry("a", "charla guardada"))
		s := startSigning(t, "es", succeeds, func(c *Config) { c.Sessions, c.ID = store, "b" })
		store.open["a"] = func() (Opened, error) {
			return Opened{ID: "a", Chat: s.engine, NoProvider: true}, nil
		}
		s.type_("/sessions\r")
		s.expect("charla guardada")
		s.type_("\r")
		store.chose(t, "a")
		s.expect("No hay ningún proveedor listo")
		s.expect(title)
		s.esc()
		s.expect(closed)
	})
}
