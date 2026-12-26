package shell

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// TestMenuOptions: the lists are answered choosing. Only those with a search
// take what is written.
func TestMenuOptions(t *testing.T) {
	const up = "\x1b[A"

	t.Run("in /effort writing moves nothing", func(t *testing.T) {
		w, c := startCatalog(t, 30)
		c.levels <- []string{"low", "high"}
		w.happen(chat.Event{Type: chat.Effort, Effort: "low"})
		w.type_("/effort\r")
		w.shows("Elegí el esfuerzo", "Enter confirmar", "› low")
		if strings.Contains(w.screen.text()[w.screen.seen:], "Buscar") {
			t.Fatal("a search where there is none")
		}
		w.type_("high\x7f")
		w.type_("\r")
		c.chose(t, "low", nil)
	})

	t.Run("the ways to sign in are not filtered", func(t *testing.T) {
		s := startSigning(t, "es", succeeds, nil)
		s.type_("/login falta\r")
		s.expect("Cómo entrar a Falta Uno")
		s.type_("clave\r")
		s.entered("falta browser")
	})

	t.Run("/model has a search", func(t *testing.T) {
		w, _ := startCatalog(t, 30)
		w.type_("/model\r")
		w.shows("¿Con cuál seguimos?", "Buscar", "nombre del modelo")
		w.type_("media")
		w.shows("Buscar  media", "› mediano")
	})

	t.Run("an update is not moved by writing", func(t *testing.T) {
		u := newOffering(Offer{Current: "3.0.0", Channel: "stable", Version: "3.1.0"})
		w := startWith(t, newEngine(), Config{Updates: u})
		w.type_("/update\r")
		w.shows("¿Instalar la 3.1.0?")
		w.type_(up + "n\x7f\r")
		u.taken(t)
	})

	t.Run("deleting in /memory is chosen among options, on no", func(t *testing.T) {
		m := aMemory()
		w := startMemory(t, m)
		w.type_("/memory\r")
		w.shows("K1", "Responde a")
		w.type_("b")
		w.shows("¿Borrar K1?", "› No", "Sí, borrarla", "Enter confirmar")
		w.type_("s") // no letter confirms
		w.type_("\r")
		w.until("no question", func(s string) bool { return !strings.Contains(s, "¿Borrar") })
		if got := m.gone(); len(got) != 0 {
			t.Fatalf("deleted without a yes: %v", got)
		}
		w.type_("b")
		w.shows("¿Borrar K1?")
		w.type_(downKey + "\r")
		w.shows("Reglas 1", "borré K1")
		if got := m.gone(); !slices.Equal(got, []string{"r1"}) {
			t.Fatalf("deleted %v", got)
		}
	})
}

// slow is Updates whose offer is not told until the gate is closed.
type slow struct {
	*offering
	gate chan struct{}
}

func (s slow) Offer(ctx context.Context) (Offer, error) {
	<-s.gate
	return s.offering.Offer(ctx)
}

// unlisted is an engine whose models cannot be listed.
type unlisted struct{ *engine }

func (unlisted) Models() ([]chat.ModelInfo, error) { return nil, errors.New("no-hay-lista") }

func TestMenuLate(t *testing.T) {
	t.Run("a list closed before it arrives does not open", func(t *testing.T) {
		w, c := startCatalog(t, 30)
		w.type_("/effort\r")
		w.shows("Elegí el esfuerzo", "Cargando")
		w.type_("\x1b")
		w.until("closed", func(s string) bool { return !strings.Contains(s, "Elegí el esfuerzo") })
		c.levels <- []string{"low", "high"}
		time.Sleep(100 * time.Millisecond)
		if frame := w.frame(); strings.Contains(frame, "Elegí el esfuerzo") || strings.Contains(frame, "high") {
			t.Fatalf("it opened:\n%s", frame)
		}
		w.type_("sigue\r")
		w.gets("sigue")
	})

	t.Run("an update closed before it arrives does not open", func(t *testing.T) {
		looking := words.New("es").Say("shell.update.looking")
		u := slow{newOffering(Offer{Current: "3.0.0", Channel: "stable", Version: "3.1.0"}), make(chan struct{})}
		w := startWith(t, newEngine(), Config{Updates: u})
		w.type_("/update\r")
		w.shows(looking)
		w.type_("\x1b")
		w.until("closed", func(s string) bool { return !strings.Contains(s, looking) })
		close(u.gate)
		select {
		case <-u.asked:
		case <-time.After(wait):
			t.Fatal("not asked")
		}
		time.Sleep(100 * time.Millisecond)
		if frame := w.frame(); strings.Contains(frame, "3.1.0") {
			t.Fatalf("it opened:\n%s", frame)
		}
	})

	t.Run("an update that fails says so", func(t *testing.T) {
		looking := words.New("es").Say("shell.update.looking")
		u := newOffering(Offer{})
		u.err = errors.New("sin-red")
		w := startWith(t, newEngine(), Config{Updates: u})
		w.type_("/update\r")
		w.until("the failure and no list", func(s string) bool {
			return strings.Contains(s, "sin-red") && !strings.Contains(s, looking)
		})
	})

	t.Run("a list that fails says so", func(t *testing.T) {
		e := newEngine()
		w := startWith(t, e, Config{Chat: unlisted{e}})
		w.type_("/model\r")
		w.until("the failure and no list", func(s string) bool {
			return strings.Contains(s, "no-hay-lista") && !strings.Contains(s, "¿Con cuál seguimos?")
		})
	})
}
