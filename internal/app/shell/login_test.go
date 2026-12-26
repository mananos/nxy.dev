package shell

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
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
	model     string   // the one the conversation was left with
}

func (s *signer) Snapshot() (chat.Chat, int) { return chat.Chat{Model: s.model}, 0 }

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
		pick, help, incomplete, none                             string
	}
	languages := map[string]texts{
		"es": {
			title: "Entrar a un proveedor", ready: "Listos", missing: "Sin entrar", way: "Cómo entrar a Falta Uno",
			browser: "Con la cuenta, abriendo el navegador", noBrowser: "Con la cuenta, sin abrir el navegador", key: "Con una clave",
			lending: "Le paso la terminal al programa de Solo Clave. Al terminar volvés a la charla.", done: "Entraste a Solo Clave.",
			none:      "Acá no se puede entrar a un proveedor.",
			cancelled: "Cancelaste la entrada a Solo Clave.", failed: "No se pudo entrar a Solo Clave", code: "código 3",
			out: "Solo Clave sigue sin entrar.", retry: "/login solo",
			busy: "Está trabajando: esperá a que termine o frenalo con Esc antes de entrar a un proveedor.",
			pick: "Buscar  solo/", help: "entra a un proveedor",
			incomplete: "No se completó la entrada a Solo Clave: se canceló o falló",
		},
		"en": {
			title: "Sign in to a provider", ready: "Ready", missing: "Not signed in", way: "How to sign in to Falta Uno",
			browser: "With your account, opening the browser", noBrowser: "With your account, without opening the browser", key: "With a key",
			lending: "Handing the terminal to the Solo Clave sign-in program. You'll be back in the chat when it ends.", done: "You are signed in to Solo Clave.",
			none:      "You can't sign in to a provider from here.",
			cancelled: "You cancelled signing in to Solo Clave.", failed: "Could not sign in to Solo Clave", code: "code 3",
			out: "Solo Clave is still not signed in.", retry: "/login solo",
			busy: "It is working: wait for it to finish or stop it with Esc before signing in to a provider.",
			pick: "Search  solo/", help: "sign in to a provider",
			incomplete: "Signing in to Solo Clave was not completed: it was cancelled or it failed",
		},
	}
	const down = "\x1b[B"

	for lang, want := range languages {
		t.Run(lang, func(t *testing.T) {
			testSupply(t, lang)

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
				// their names, at rest; those of the list; and the one entered
				if got := s.engine.refreshed(); len(got) != 3 || got[0] != "" || got[1] != "" || got[2] != "solo" {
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
				s.expect("› " + want.browser)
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

			t.Run("without a way to sign in it says so", func(t *testing.T) {
				s := startSigning(t, lang, succeeds, func(c *Config) { c.Login = nil })
				s.type_("/login\r")
				s.expect(want.none)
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
		s.expect("Buscar  cla")
		s.expect("› Solo Clave")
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
		closed = "/login para entrar o /exit"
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

	// closedSessions signs in with the list of sessions to follow and closes it,
	// the chat left with model
	closedSessions := func(t *testing.T, model string) *signing {
		s := startSigning(t, "es", succeeds, func(c *Config) {
			c.NoProvider, c.Pick = true, true
			c.Sessions = newShelf(entry("a", "charla guardada"))
			c.Chat.(*signer).model = model
		})
		s.expect(title)
		s.esc()
		s.expect(closed)
		s.type_("/login solo\r")
		s.entered("solo key")
		s.expect("charla guardada")
		s.esc()
		return s
	}

	t.Run("closing the sessions opens the models without a usable one", func(t *testing.T) {
		s := closedSessions(t, "")
		s.expect("Buscar  solo/")
		s.expect("nuevo-de-solo")
	})

	t.Run("closing the sessions does not open the models with a usable one", func(t *testing.T) {
		s := closedSessions(t, "puesto/usado")
		s.type_("sigue\r")
		s.gets("sigue")
		if strings.Contains(s.screen.text(), "¿Con cuál seguimos?") {
			t.Fatalf("the models open with a usable one:\n%s", s.screen.text())
		}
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
		s.expect("va ahora: hola")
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

	const (
		down   = "\x1b[B"
		first  = "› Puesto"
		middle = "› Falta Uno"
		last   = "› Solo Clave"
	)
	// offered is a shell that opens with the list, the chat left with model
	offered := func(t *testing.T, model string, set func(*Config)) *signing {
		return startSigning(t, "es", succeeds, func(c *Config) {
			c.NoProvider = true
			c.Chat.(*signer).model = model
			if set != nil {
				set(c)
			}
		})
	}
	// late tells the model of the chat once the list is there, and returns once
	// it was taken and painted
	late := func(s *signing, model string) {
		s.happen(chat.Event{Type: chat.Model, Model: model}, chat.Event{Type: chat.Model, Model: model})
		time.Sleep(3 * frameEvery) // what changed is drawn a little later
	}
	stands := func(s *signing, want string) {
		s.t.Helper()
		if frame := s.frame(); !strings.Contains(frame, want) {
			s.t.Fatalf("not on %q:\n%s", want, frame)
		}
	}

	t.Run("the list starts on the provider of the chat", func(t *testing.T) {
		s := offered(t, "solo/uno", nil)
		s.expect(last)
		s.type_("\r")
		s.entered("solo key")
	})

	t.Run("on the first if that provider is not listed", func(t *testing.T) {
		s := offered(t, "otro/uno", nil)
		s.expect(first)
	})

	t.Run("on the provider of the model asked for", func(t *testing.T) {
		s := offered(t, "falta/uno", func(c *Config) { c.Choose, c.Asked = true, "solo/ninguno" })
		s.expect(last)
	})

	t.Run("a model that arrives late moves it", func(t *testing.T) {
		s := offered(t, "", nil)
		s.expect(first)
		late(s, "solo/uno")
		stands(s, last)
	})

	t.Run("not once the person moved", func(t *testing.T) {
		s := offered(t, "", nil)
		s.expect(first)
		s.type_(down)
		s.expect(middle)
		late(s, "solo/uno")
		stands(s, middle)
	})

	t.Run("nor once it was filtered", func(t *testing.T) {
		s := offered(t, "", nil)
		s.expect(first)
		s.type_("l")
		s.expect(middle)
		late(s, "solo/uno")
		stands(s, middle)
	})

	t.Run("/login written by hand starts on the first", func(t *testing.T) {
		s := startSigning(t, "es", succeeds, func(c *Config) { c.Chat.(*signer).model = "solo/uno" })
		s.type_("/login\r")
		s.expect(first)
		late(s, "solo/uno")
		stands(s, first)
	})

	for name, c := range map[string]struct{ asked, want string }{
		"changing to a chat starts on its provider":          {"", middle},
		"changing to a chat starts on that of the one asked": {"solo/ninguno", last},
	} {
		t.Run(name, func(t *testing.T) {
			store := newShelf(entry("a", "charla guardada"))
			s := startSigning(t, "es", succeeds, func(cfg *Config) { cfg.Sessions, cfg.ID = store, "b" })
			other := &signer{engine: s.engine.engine, providers: s.engine.providers, model: "falta/uno"}
			store.open["a"] = func() (Opened, error) {
				return Opened{ID: "a", Chat: other, NoProvider: true, Missing: c.asked != "", Asked: c.asked}, nil
			}
			s.type_("/sessions\r")
			s.expect("charla guardada")
			s.type_("\r")
			store.chose(t, "a")
			s.expect(c.want)
		})
	}
}

// supplying is a shell with a provider, Claude, that has something to be
// installed before it can be used.
type supplying struct {
	*signing
	installs  atomic.Int32
	restarts  atomic.Int32
	broken    atomic.Bool   // the next restart fails
	result    chan error    // how the install under way ends
	cancelled chan struct{} // the install was cancelled
}

// restarter counts the restarts of the engine of the test.
type restarter struct {
	*signer
	restarts *atomic.Int32
	broken   *atomic.Bool
}

func (r restarter) Restart() error {
	r.restarts.Add(1)
	if r.broken.CompareAndSwap(true, false) {
		return errors.New("no-relanzo")
	}
	return nil
}

func startSupplying(t *testing.T, lang string, set func(*Config)) *supplying {
	t.Helper()
	p := &supplying{result: make(chan error), cancelled: make(chan struct{}, 1)}
	var engine *signer
	p.signing = startSigning(t, lang, succeeds, func(c *Config) {
		engine = c.Chat.(*signer)
		engine.providers = append(engine.providers, chat.Provider{ID: "claude-bridge", Name: "Claude", Install: true,
			Ways: []chat.LoginWay{chat.LoginBrowser}})
		c.Chat = restarter{engine, &p.restarts, &p.broken}
		c.Supply = func(provider string) (Supply, bool) {
			if provider != "claude-bridge" {
				return Supply{}, false
			}
			return Supply{
				Items:  []SupplyItem{{Name: "puente-falso", Version: "1.2.3", From: "registro.falso", Folder: "/carpeta/puente", Size: 360}},
				Notice: "aviso-de-uso-propio",
				ByHand: "pi install puente-falso",
				Install: func(ctx context.Context) error {
					p.installs.Add(1)
					select {
					case <-ctx.Done():
						p.cancelled <- struct{}{}
						return ctx.Err()
					case err := <-p.result:
						if err == nil {
							engine.installed("claude-bridge")
						}
						return err
					}
				},
			}, true
		}
		if set != nil {
			set(c)
		}
	})
	return p
}

// installed says from now on that nothing is missing of provider.
func (s *signer) installed(provider string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.providers {
		if s.providers[i].ID == provider {
			s.providers[i].Install = false
		}
	}
}

// ends ends the install under way.
func (p *supplying) ends(err error) {
	p.t.Helper()
	select {
	case p.result <- err:
	case <-time.After(wait):
		p.t.Fatalf("nothing is installing:\n%s", p.screen.text())
	}
}

func (p *supplying) counts(installs, restarts int32) {
	p.t.Helper()
	if i, r := p.installs.Load(), p.restarts.Load(); i != installs || r != restarts {
		p.t.Fatalf("%d installs and %d restarts, want %d and %d:\n%s", i, r, installs, restarts, p.screen.text())
	}
}

func testSupply(t *testing.T, lang string) {
	type texts struct {
		group, missing, title, yes, no, byHand, installing, busy, later, failed, install string
	}
	want := map[string]texts{
		"es": {group: "Falta instalar", missing: "Sin entrar", title: "¿Instalar lo que falta para Claude?",
			yes: "Sí, instalarlo", no: "› No", byHand: "No se instaló nada. Para hacerlo a mano:",
			installing: "Instalando lo que falta para Claude", busy: "Ya se está instalando",
			later: "Quedó instalado lo que falta para Claude.", failed: "No se pudo instalar lo que falta para Claude",
			install: "falta instalar · Enter para instalar"},
		"en": {group: "To be installed", missing: "Not signed in", title: "Install what Claude is missing?",
			yes: "Yes, install it", no: "› No", byHand: "Nothing was installed. To do it by hand:",
			installing: "Installing what Claude is missing", busy: "is already being installed",
			later: "What Claude was missing is installed.", failed: "Could not install what Claude is missing",
			install: "not installed · Enter to install"},
	}[lang]
	const up, down = "\x1b[A", "\x1b[B"
	asked := func(p *supplying) {
		p.t.Helper()
		p.type_("/login claude-bridge\r")
		p.expect(want.title)
		p.expect(want.no) // Enter alone is no
	}

	t.Run("it is listed last, asked, installed and signed in to", func(t *testing.T) {
		p := startSupplying(t, lang, nil)
		p.happen(chat.Event{Type: chat.Model, Model: "puesto/usado"}) // no list of models after
		p.type_("/login\r")
		p.expect("Solo Clave")
		p.expect(want.group)
		p.expect("Claude")
		if frame := p.frame(); !strings.Contains(frame, "› Puesto") {
			t.Fatalf("not on the first:\n%s", frame)
		}
		p.type_(down + down + down + "\r")
		p.expect(want.title)
		p.expect(want.no)
		for _, text := range []string{"puente-falso 1.2.3", "360 MB", "registro.falso", "/carpeta/puente", "aviso-de-uso-propio", want.yes} {
			if !strings.Contains(p.frame(), text) {
				t.Fatalf("%q is not shown:\n%s", text, p.frame())
			}
		}
		p.counts(0, 0)
		p.enteredNothing()
		p.type_(up + "\r")
		p.expect(want.installing)
		p.ends(nil)
		p.entered("claude-bridge browser")
		p.counts(1, 1)
		p.expect("Claude")
		p.type_("sigue\r")
		p.gets("sigue")
	})

	for name, key := range map[string]string{"Enter alone": "\r", "Esc": "\x1b"} {
		t.Run(name+" says how to do it by hand", func(t *testing.T) {
			p := startSupplying(t, lang, nil)
			asked(p)
			p.type_(key)
			p.expect(want.byHand)
			p.expect("pi install puente-falso")
			p.counts(0, 0)
			p.enteredNothing()
			p.stays()
		})
	}

	t.Run("a failure is told and it is tried again", func(t *testing.T) {
		p := startSupplying(t, lang, nil)
		asked(p)
		p.type_(up + "\r")
		p.expect(want.installing)
		p.ends(errors.New("se-corto"))
		p.expect(want.failed)
		p.expect("se-corto")
		p.enteredNothing()
		p.counts(1, 0)
		asked(p)
		p.type_(up + "\r")
		p.ends(nil)
		p.entered("claude-bridge browser")
		p.counts(2, 1)
	})

	t.Run("a restart that fails is tried again", func(t *testing.T) {
		p := startSupplying(t, lang, nil)
		p.broken.Store(true)
		asked(p)
		p.type_(up + "\r")
		p.expect(want.installing)
		p.ends(nil)
		p.expect("no-relanzo")
		p.enteredNothing()
		p.type_("/login claude-bridge\r")
		p.entered("claude-bridge browser")
		p.counts(1, 2)
	})

	t.Run("one at a time, and with something going on it enters later", func(t *testing.T) {
		p := startSupplying(t, lang, nil)
		asked(p)
		p.type_(up + "\r")
		p.expect(want.installing)
		p.type_("/login claude-bridge\r")
		p.expect(want.busy)
		p.happen(chat.Event{Type: chat.TurnStarted})
		p.ends(nil)
		p.expect(want.later)
		p.enteredNothing()
		p.counts(1, 0)
		p.happen(chat.Event{Type: chat.TurnEnded, Result: chat.Done})
		time.Sleep(100 * time.Millisecond)
		p.type_("/login claude-bridge\r")
		p.entered("claude-bridge browser")
		p.counts(1, 1)
	})

	t.Run("leaving cancels it", func(t *testing.T) {
		p := startSupplying(t, lang, nil)
		asked(p)
		p.type_(up + "\r")
		p.expect(want.installing)
		p.type_("/exit\r")
		select {
		case <-p.cancelled:
		case <-time.After(wait):
			t.Fatalf("not cancelled:\n%s", p.screen.text())
		}
	})

	t.Run("/model leads to the same", func(t *testing.T) {
		p := startSupplying(t, lang, nil)
		p.type_("/model\r")
		p.expect(want.install)
		p.type_("claude")
		time.Sleep(100 * time.Millisecond)
		p.type_("\r")
		p.expect(want.title)
		p.counts(0, 0)
	})
}

// unlendable is a terminal that cannot be lent: run is not called.
type unlendable struct{ *screen }

func (unlendable) Lend(func()) error { return errors.New("no-se-presta") }

// stuck is a terminal whose full screen fails once, on or off, after skip times.
type stuck struct {
	*screen
	on     bool
	skip   *int
	broken error
}

func (s stuck) Full(on bool) error {
	if on == s.on {
		if *s.skip == 0 {
			*s.skip = -1
			return s.broken
		}
		*s.skip--
	}
	return s.screen.Full(on)
}

func TestLoginTerminal(t *testing.T) {
	for name, c := range map[string]struct {
		wrap func(*screen) Screen
		why  string
	}{
		"it cannot be lent": {func(s *screen) Screen { return unlendable{s} }, "no-se-presta"},
		"the full screen cannot be left": {func(s *screen) Screen {
			return stuck{s, false, new(int), errors.New("no-se-apaga")}
		}, "no-se-apaga"},
	} {
		t.Run(name, func(t *testing.T) {
			s := startSigning(t, "es", succeeds, func(cfg *Config) { cfg.Screen = c.wrap(cfg.Screen.(*screen)) })
			s.type_("/login solo\r")
			s.expect("No se pudo entrar a Solo Clave")
			s.expect(c.why)
			s.expect("/login solo")
			s.enteredNothing()
			s.stays()
			s.type_("sigue\r")
			s.gets("sigue")
		})
	}

	t.Run("a full screen that does not come back ends the shell", func(t *testing.T) {
		gone := errors.New("se perdió la terminal")
		s := startSigning(t, "es", succeeds, func(cfg *Config) {
			skip := 1 // the one of opening
			cfg.Screen = stuck{cfg.Screen.(*screen), true, &skip, gone}
		})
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

func TestSupplyNotThere(t *testing.T) {
	es := words.New("es")
	const up, down = "\x1b[A", "\x1b[B"

	t.Run("something started since the list was opened", func(t *testing.T) {
		p := startSupplying(t, "es", nil)
		p.type_("/login\r")
		p.expect("Solo Clave")
		p.happen(chat.Event{Type: chat.TurnStarted})
		p.type_(down + down + down + "\r")
		p.expect(es.Say("shell.login.busy"))
		p.counts(0, 0)
		p.enteredNothing()
		if frame := p.frame(); strings.Contains(frame, "¿Instalar") {
			t.Fatalf("asked anyway:\n%s", frame)
		}
	})

	t.Run("there is nothing to install it with", func(t *testing.T) {
		p := startSupplying(t, "es", func(c *Config) { c.Supply = nil })
		p.type_("/login claude-bridge\r")
		p.expect(es.Say("shell.login.none"))
		p.counts(0, 0)
		p.enteredNothing()
	})

	t.Run("installed and the engine does not list it", func(t *testing.T) {
		p := startSupplying(t, "es", func(c *Config) {
			c.Supply = func(string) (Supply, bool) {
				return Supply{Install: func(context.Context) error { return nil }}, true
			}
		})
		p.type_("/login claude-bridge\r")
		p.expect("¿Instalar lo que falta para Claude?")
		p.type_(up + "\r")
		p.expect(es.Say("shell.supply.unlisted"))
		p.enteredNothing()
		p.stays()
	})
}
