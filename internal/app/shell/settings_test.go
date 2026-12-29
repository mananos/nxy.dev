package shell

import (
	"context"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// configured is a configuration whose content the test decides.
type configured struct {
	mu      sync.Mutex
	own     map[string]any
	project map[string]any
	refused error
	broken  error
	asked   []string
	list    []Setting // factorySettings if nil
	yes     bool      // there is a yes to search the web
}

var factorySettings = []Setting{
	{ID: "shell.sound", Value: true, Options: []any{true, false}},
	{ID: "shell.sound_done", Value: "soft", Options: []any{"soft", "low", "double"}, Bell: true},
	{ID: "shell.sound_failed", Value: "low", Options: []any{"soft", "low", "double"}},
	{ID: "shell.sound_waiting", Value: "double", Options: []any{"soft", "low", "double"}},
	{ID: "shell.sound_after", Value: 10.0, Options: []any{5.0, 10.0, 30.0, 60.0}},
	{ID: "shell.context_notice", Value: 80.0, Options: []any{0.0, 70.0, 80.0, 90.0}},
	{ID: "shell.updates", Value: true, Options: []any{true, false}},
	{ID: "shell.animation", Value: true, Options: []any{true, false}},
}

func (c *configured) List() ([]Setting, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	list := c.list
	if list == nil {
		list = factorySettings
	}
	out := slices.Clone(list)
	for i := range out {
		if v, ok := c.own[out[i].ID]; ok {
			out[i].Value, out[i].Origin = v, OwnSetting
		}
		if v, ok := c.project[out[i].ID]; ok {
			out[i].Value, out[i].Origin = v, ProjectSetting
		}
		if out[i].ID == "shell.web" {
			out[i].Yes = c.yes
		}
	}
	return out, c.broken
}

func (c *configured) Set(id string, value any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.asked = append(c.asked, id)
	if c.refused != nil {
		return c.refused
	}
	if c.own == nil {
		c.own = map[string]any{}
	}
	c.own[id] = value
	return nil
}

func (c *configured) Reset(id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.asked = append(c.asked, "reset "+id)
	switch {
	case c.refused != nil:
	case id == "shell.web" && c.yes:
		c.yes = false
	default:
		delete(c.own, id)
	}
	return c.refused
}

func (c *configured) wrote() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.asked)
}

const leftKey = "\x1b[D"

// TestSettingsInstallWhileWorking: the search is not installed from /config
// while a turn goes on, and an install that ends during one says from when the
// chat has it.
func TestSettingsInstallWhileWorking(t *testing.T) {
	open := func(t *testing.T, result chan error, installs *atomic.Int32) *supplying {
		t.Helper()
		p := startSupplying(t, "es", func(cfg *Config) {
			cfg.Settings = &configured{list: []Setting{{ID: "shell.search_install", Value: "missing"}}}
			cfg.Supply = func(id string) (Supply, bool) {
				return Supply{
					Items: []SupplyItem{{Name: "pi-web-access", Version: "9.9.9", From: "registro", Folder: "tools", Size: 1}},
					Install: func(ctx context.Context) error {
						installs.Add(1)
						select {
						case <-ctx.Done():
							return ctx.Err()
						case err := <-result:
							return err
						}
					},
				}, id == "web-access"
			}
		})
		p.type_("/config\r")
		p.shows("Configuración", "Enter la instala")
		return p
	}
	// said waits for text, however its rows are cut
	said := func(p *supplying, text string) {
		p.t.Helper()
		p.until(text, func(seen string) bool {
			return strings.Contains(strings.Join(strings.Fields(seen), " "), text)
		})
	}

	t.Run("Enter during a turn leaves /config open and says why", func(t *testing.T) {
		var installs atomic.Int32
		p := open(t, make(chan error), &installs)
		p.happen(chat.Event{Type: chat.TurnStarted})
		p.type_("\r")
		said(p, "instalá la búsqueda cuando termine")
		p.shows("Configuración", "Enter la instala")
		if strings.Contains(p.frame(), "9.9.9") || installs.Load() != 0 {
			t.Errorf("it went on to install:\n%s", p.frame())
		}
	})

	t.Run("an install that ends during a turn says from when it counts", func(t *testing.T) {
		var installs atomic.Int32
		result := make(chan error)
		p := open(t, result, &installs)
		p.type_("\r")
		p.shows("9.9.9")
		p.type_(upKey + "\r")
		p.until("installing", func(string) bool { return installs.Load() == 1 })
		p.happen(chat.Event{Type: chat.TurnStarted})
		select {
		case result <- nil:
		case <-time.After(wait):
			t.Fatal("nothing is installing")
		}
		said(p, "desde que abras /model")
		p.counts(0, 0) // not while the turn goes on
		p.happen(chat.Event{Type: chat.TurnEnded})
		// what the note says is true: /model launches the engine again
		p.type_("/model\r")
		p.until("launched again", func(string) bool { return p.restarts.Load() == 1 })
	})
}

func TestSettingsPart(t *testing.T) {
	open := func(t *testing.T, c *configured, a Alerts) *world {
		t.Helper()
		w := startWith(t, newEngine(), Config{Settings: c, Project: "tienda", Alerts: a})
		w.type_("/config\r")
		w.shows("Configuración", "Cuando termina")
		return w
	}
	rowOf := func(w *world, name string, want ...string) {
		w.t.Helper()
		w.until(name+" "+strings.Join(want, " "), func(seen string) bool {
			for _, l := range strings.Split(seen, "\n") {
				if !strings.Contains(l, name) {
					continue
				}
				return !slices.ContainsFunc(want, func(s string) bool { return !strings.Contains(l, s) })
			}
			return false
		})
	}

	t.Run("changes with the arrows, goes back with Delete and plays with Enter", func(t *testing.T) {
		c := &configured{}
		w := open(t, c, Alerts{})
		rowOf(w, "Cuando termina", "suave", "de fábrica")
		w.type_(downKey)
		rowOf(w, "Cuando termina", "‹ suave ›", "Enter lo prueba")
		w.shows("campana")
		w.type_(rightKey)
		rowOf(w, "Cuando termina", "grave", "tuya")
		w.type_("\r")
		w.toned("low")
		w.type_(leftKey)
		rowOf(w, "Cuando termina", "suave", "tuya")
		w.type_(deleteKey)
		rowOf(w, "Cuando termina", "suave", "de fábrica")
		want := []string{"shell.sound_done", "shell.sound_done", "reset shell.sound_done"}
		if got := c.wrote(); !slices.Equal(got, want) {
			t.Errorf("wrote %q", got)
		}
		w.type_(deleteKey) // of the factory already: nothing to write
		w.type_(escKey)
		w.until("the conversation", func(s string) bool { return !strings.Contains(s, "Cuando termina") })
		if got := c.wrote(); !slices.Equal(got, want) {
			t.Errorf("wrote %q", got)
		}
		w.nothingSent()
	})

	t.Run("is searched by writing", func(t *testing.T) {
		w := open(t, &configured{}, Alerts{})
		w.type_("animacion")
		w.until("only the animation", func(s string) bool {
			return strings.Contains(s, "Animación") && !strings.Contains(s, "Cuando termina")
		})
		w.type_(rightKey)
		rowOf(w, "Animación", "no", "tuya")
		w.type_(escKey)
		w.shows("Cuando termina")
		w.type_(escKey)
		w.until("the conversation", func(s string) bool { return !strings.Contains(s, "Animación") })
		w.nothingSent()
	})

	t.Run("sound and notices take effect at once", func(t *testing.T) {
		c := &configured{}
		w := open(t, c, Alerts{Away: -1})
		w.type_(downKey)
		w.type_(rightKey)
		rowOf(w, "Cuando termina", "grave")
		w.type_(escKey)
		w.until("the conversation", func(s string) bool { return !strings.Contains(s, "Cuando termina") })
		w.type_("hola\r")
		w.gets("hola")
		w.accept(nil)
		w.happen(chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.User, ID: "u", Text: "hola"},
			chat.Event{Type: chat.TurnEnded, Result: chat.Done})
		w.titled("terminó · tienda")
		w.toned("low")
		w.type_("/config\r")
		w.shows("Cuando termina")
		w.type_(rightKey) // the first one: sound off
		rowOf(w, "Avisar con sonido", "no", "tuya")
		w.type_(escKey)
		w.happen(chat.Event{Type: chat.TurnStarted})
		w.happen(chat.Event{Type: chat.TurnEnded, Result: chat.Failed, Text: "se rompió"})
		w.titled("falló · tienda")
		time.Sleep(50 * time.Millisecond)
		w.toned("low")
	})

	t.Run("what the project says is said", func(t *testing.T) {
		c := &configured{project: map[string]any{"shell.sound_done": "double"}}
		w := open(t, c, Alerts{})
		rowOf(w, "Cuando termina", "doble", "del proyecto")
		w.type_(downKey)
		w.shows("tu cambio no se nota acá")
	})

	t.Run("a broken file is told and not written over", func(t *testing.T) {
		fault := words.NewFault("shell.defaults.broken", "path", "/casa/config.json")
		c := &configured{broken: fault, refused: fault}
		w := open(t, c, Alerts{})
		w.shows("está roto")
		w.type_(rightKey)
		time.Sleep(50 * time.Millisecond)
		rowOf(w, "Avisar con sonido", "sí", "de fábrica")
		w.shows("está roto")
	})

	t.Run("the trimming is turned off under what is spent", func(t *testing.T) {
		c := &configured{list: []Setting{{ID: "shell.trim", Value: true, Options: []any{true, false}}}}
		w := startWith(t, newEngine(), Config{Settings: c, Project: "tienda"})
		w.type_("/config\r")
		w.shows("Gasto", "Recortar salidas largas")
		rowOf(w, "Recortar salidas largas", "sí", "de fábrica")
	})

	t.Run("without a configuration it says so", func(t *testing.T) {
		w := startWith(t, newEngine(), Config{Project: "tienda"})
		w.type_("/config\r")
		w.shows("no se puede ver la configuración")
	})
}

// settingsModels are two models of one provider that accept different efforts.
var settingsModels = []chat.ModelInfo{
	{Provider: "anthropic", ID: "opus", Name: "Claude Opus", Efforts: []string{"low", "high"}},
	{Provider: "anthropic", ID: "haiku", Name: "Claude Haiku", Efforts: []string{"low"}},
}

func (c *configured) set(id string) any {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.own[id]
}

func TestSettingsNewChats(t *testing.T) {
	list := []Setting{
		{ID: "shell.model", Value: ""},
		{ID: "shell.effort", Value: ""},
		{ID: "shell.lang", Value: "es", Options: []any{"es", "en"}},
		{ID: "shell.mode", Value: "manual", Options: []any{"manual", "dynamic", "auto", "yolo"}},
	}
	open := func(t *testing.T, c *configured, searched string) *world {
		t.Helper()
		c.list = list
		e := newEngine()
		w := startWith(t, e, Config{Settings: c, Project: "tienda", Chat: &catalog{engine: e, models: settingsModels}})
		w.type_("/config " + searched + "\r")
		w.shows("Configuración")
		return w
	}
	saved := func(w *world, c *configured, id string, want any) {
		w.t.Helper()
		w.until(id, func(string) bool { return c.set(id) == want })
	}

	t.Run("the model is chosen from a list and drops an effort it does not take", func(t *testing.T) {
		c := &configured{own: map[string]any{"shell.effort": "high"}}
		w := open(t, c, "modelo")
		w.shows("sin elegir", "desde la próxima charla")
		time.Sleep(50 * time.Millisecond) // the models are read apart
		w.type_("\r")
		w.shows("Opus", "Haiku", "Enter guardar")
		w.type_("haiku\r")
		saved(w, c, "shell.model", "anthropic/haiku")
		saved(w, c, "shell.effort", nil)
		w.shows("Configuración", "Haiku", "anthropic", "tuya")
		w.type_(deleteKey)
		saved(w, c, "shell.model", nil)
		w.nothingSent()
	})

	t.Run("the effort is one the model accepts", func(t *testing.T) {
		c := &configured{own: map[string]any{"shell.model": "anthropic/haiku"}}
		w := open(t, c, "esfuerzo")
		w.shows("el del modelo")
		time.Sleep(50 * time.Millisecond)
		w.type_(rightKey)
		saved(w, c, "shell.effort", "low")
		w.type_(rightKey)
		time.Sleep(50 * time.Millisecond)
		saved(w, c, "shell.effort", "low")
	})

	t.Run("the language", func(t *testing.T) {
		c := &configured{}
		w := open(t, c, "idioma")
		w.shows("español", "al volver a abrir")
		w.type_(rightKey)
		saved(w, c, "shell.lang", "en")
		w.shows("english")
	})

	t.Run("the mode is chosen from a list and Auto says it costs more", func(t *testing.T) {
		c := &configured{}
		w := open(t, c, "modo")
		w.shows("Permisos", "Manual", "cuánto pregunta")
		w.type_("\r")
		w.shows("Auto", "gasta más", "Yolo")
		w.type_(downKey + downKey + "\r")
		saved(w, c, "shell.mode", "auto")
		w.shows("Configuración", "un pedido de más", "gasta más")
		w.nothingSent()
	})
}

func TestSettingsWeb(t *testing.T) {
	list := []Setting{
		{ID: "shell.web", Value: true, Options: []any{true, false}},
		{ID: "shell.searcher", Value: "auto", Options: []any{"auto", "brave", "exa"}, Choices: []Choice{
			{Value: "brave", Name: "Brave", Needs: "key"}, {Value: "exa", Name: "Exa"}}},
		{ID: "shell.search_install", Value: "missing"},
		{ID: "shell.channel", Value: "stable", Options: []any{"stable", "beta"}},
	}
	var installed atomic.Int32
	open := func(t *testing.T, c *configured, searched string) *world {
		t.Helper()
		c.list = list
		w := startWith(t, newEngine(), Config{Settings: c, Project: "tienda", Supply: func(id string) (Supply, bool) {
			return Supply{
				Items:  []SupplyItem{{Name: "pi-web-access", Version: "9.9.9", From: "registro", Folder: "tools", Size: 1}},
				ByHand: "a-mano",
				Install: func(context.Context) error {
					installed.Add(1)
					return nil
				},
			}, id == "web-access"
		}})
		w.type_("/config " + searched + "\r")
		w.shows("Configuración")
		return w
	}
	wrote := func(w *world, c *configured, want ...string) {
		w.t.Helper()
		w.until("wrote "+strings.Join(want, ", "), func(string) bool { return slices.Equal(c.wrote(), want) })
	}

	t.Run("Delete takes the yes back and the arrows turn the web off", func(t *testing.T) {
		c := &configured{yes: true}
		w := open(t, c, "web")
		w.shows("Buscar en la web", "Supr retira tu sí")
		w.type_(deleteKey)
		wrote(w, c, "reset shell.web")
		w.until("no yes", func(s string) bool { return !strings.Contains(s, "Supr retira tu sí") })
		w.type_(rightKey)
		wrote(w, c, "reset shell.web", "shell.web")
		if c.set("shell.web") != false {
			t.Errorf("web: %v", c.set("shell.web"))
		}
	})

	t.Run("the searcher is chosen from a list, and a fixed one says it", func(t *testing.T) {
		c := &configured{}
		w := open(t, c, "buscador")
		w.shows("automático", "si falla, usa otro", "de fábrica")
		w.type_("\r")
		w.shows("Brave", "pide clave", "Enter guardar")
		w.type_("brave\r")
		wrote(w, c, "shell.searcher")
		w.shows("Configuración", "Brave", "si falla no usa otro")
	})

	t.Run("installs the search when it is missing", func(t *testing.T) {
		w := open(t, &configured{}, "instalar")
		w.shows("falta", "Enter la instala")
		w.type_("\r")
		w.shows("9.9.9")
		w.type_("\r") // the no comes marked
		w.shows("a-mano")
		if installed.Load() != 0 {
			t.Fatal("installed without a yes")
		}
		w.type_("/config instalar\r")
		w.shows("Enter la instala")
		w.type_("\r")
		w.shows("9.9.9")
		w.type_(upKey + "\r")
		w.shows("quedó instalada")
		if installed.Load() != 1 {
			t.Errorf("installed %d times", installed.Load())
		}
		w.nothingSent()
	})

	t.Run("the versions are the stable or the trial ones", func(t *testing.T) {
		c := &configured{}
		w := open(t, c, "versiones")
		w.shows("Actualizar", "estables", "o de prueba")
		w.type_(rightKey)
		wrote(w, c, "shell.channel")
		w.shows("de prueba", "tuya")
	})
}
