package shell

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/memory"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// remembered is a memory whose content the test decides.
type remembered struct {
	mu      sync.Mutex
	all     Memories
	listed  error
	refused error
	deleted []string
}

func (m *remembered) List(context.Context) (Memories, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := m.all
	out.Rules = slices.Clone(out.Rules)
	out.Learnings = slices.Clone(out.Learnings)
	return out, m.listed
}

func (m *remembered) Delete(_ context.Context, ref string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.deleted = append(m.deleted, ref)
	alias := ""
	m.all.Rules = slices.DeleteFunc(slices.Clone(m.all.Rules), func(r memory.Rule) bool {
		if r.ID == ref {
			alias = r.Short
		}
		return r.ID == ref
	})
	return alias, m.refused
}

func (m *remembered) gone() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.deleted)
}

func aMemory() *remembered {
	rule := func(id, short, text, question string, paths ...string) memory.Rule {
		return memory.Rule{Meta: memory.Meta{ID: id}, Short: short, Text: text, Question: question, Paths: paths}
	}
	learnt := func(id, short, text string, files ...string) memory.Learning {
		return memory.Learning{Meta: memory.Meta{ID: id}, Short: short, Text: text, Files: files, Seen: 3}
	}
	return &remembered{all: Memories{
		Rules: []memory.Rule{
			rule("r1", "K1", "Los importes se guardan en centavos", "¿Cómo guardamos los montos?"),
			rule("r2", "K3", "El IVA se calcula en impuestos.go", "¿Dónde se calcula el IVA?", "src/impuestos/**"),
		},
		GlobalRules: []memory.Rule{rule("g1", "G1", "Sin abreviaturas en los nombres", "¿Cómo se nombra?")},
		Learnings:   []memory.Learning{learnt("a1", "A7", "El importador de CSV falla con BOM", "src/csv.go")},
	}}
}

func startMemory(t *testing.T, m Memory) *world {
	t.Helper()
	return startWith(t, newEngine(), Config{Memory: m, Project: "tienda"})
}

const (
	rightKey  = "\x1b[C"
	deleteKey = "\x1b[3~"
)

func TestMemoryView(t *testing.T) {
	t.Run("sections with their count and the chosen one opened", func(t *testing.T) {
		w := startMemory(t, aMemory())
		w.type_("/memory\r")
		seen := w.shows("memoria · tienda", "Reglas 2", "De todos tus proyectos 1", "Aprendizajes 1",
			"K1", "Los importes se guardan en centavos", "Responde a", "¿Cómo guardamos los montos?", "K3")
		if strings.Contains(seen, "¿Dónde se calcula") {
			t.Fatalf("only the chosen one is opened:\n%s", seen)
		}
		w.type_(downKey)
		w.shows("¿Dónde se calcula el IVA?", "Vale para", "src/impuestos/**")
		w.type_(rightKey)
		w.shows("G1", "Sin abreviaturas")
		w.type_(rightKey)
		w.shows("A7", "falla con BOM", "src/csv.go")
		w.type_(escKey)
		w.until("the conversation", func(s string) bool { return !strings.Contains(s, "Reglas 2") })
		w.nothingSent()
	})

	t.Run("searches by words, without accents or case", func(t *testing.T) {
		w := startMemory(t, aMemory())
		w.type_("/memory\r")
		w.shows("Reglas 2")
		w.type_("/")
		w.type_("MONTOS como")
		w.shows("Reglas 1", "De todos tus proyectos 0", "Aprendizajes 0", "K1", "MONTOS como")
		w.type_(escKey)
		w.shows("Reglas 2", "K3")
		w.type_("/")
		w.type_("csv")
		w.shows("Reglas 0", "Aprendizajes 1", "A7", "falla con BOM") // goes where it is
	})

	t.Run("with a text it opens searching it", func(t *testing.T) {
		w := startMemory(t, aMemory())
		w.type_("/memory iva\r")
		w.shows("Reglas 1", "K3", "¿Dónde se calcula el IVA?")
	})

	for name, key := range map[string]string{"with its letter": "b", "with Supr": deleteKey} {
		t.Run("deletes only after saying yes, "+name, func(t *testing.T) {
			m := aMemory()
			w := startMemory(t, m)
			w.type_("/memory\r")
			w.shows("K1", "Responde a")
			w.type_(key)
			w.shows("¿Borrar K1?", "charlas nuevas", "› No")
			w.type_(escKey)
			w.until("no question", func(s string) bool { return !strings.Contains(s, "¿Borrar") })
			w.type_(key)
			w.shows("¿Borrar K1?")
			w.type_("\r") // Enter alone is no
			w.until("no question", func(s string) bool { return !strings.Contains(s, "¿Borrar") })
			if got := m.gone(); len(got) != 0 {
				t.Fatalf("deleted without a yes: %v", got)
			}
			w.type_(key)
			w.shows("¿Borrar K1?")
			w.type_(downKey + "\r")
			w.shows("Reglas 1", "borré K1", "charlas nuevas")
			if got := m.gone(); !slices.Equal(got, []string{"r1"}) {
				t.Fatalf("deleted %v", got)
			}
		})
	}

	t.Run("deleted from somewhere else", func(t *testing.T) {
		m := aMemory()
		m.refused = words.NewFault("memory.not_found")
		w := startMemory(t, m)
		w.type_("/memory\r")
		w.shows("K1")
		w.type_("b")
		w.shows("¿Borrar K1?")
		w.type_(downKey + "\r")
		w.shows("no existe en la memoria", "Reglas 1") // read again
	})

	t.Run("empty", func(t *testing.T) {
		w := startMemory(t, &remembered{})
		w.type_("/memory\r")
		w.shows("Reglas 0", "Todavía no hay nada")
		w.type_("b")
		w.type_(deleteKey)
		w.type_(escKey)
		w.until("closed", func(s string) bool { return !strings.Contains(s, "Reglas 0") })
	})

	t.Run("a base that cannot be used", func(t *testing.T) {
		w := startMemory(t, &remembered{listed: words.NewFault("memory.newer")})
		w.type_("/memory\r")
		w.shows("La memoria tiene un formato más nuevo", "Esc volver")
	})

	t.Run("no memory at all", func(t *testing.T) {
		w := startMemory(t, nil)
		w.type_("/memory\r")
		w.shows("Acá no hay memoria")
	})

	t.Run("a turn goes on, and a question closes it", func(t *testing.T) {
		w := startMemory(t, aMemory())
		w.happen(chat.Event{Type: chat.TurnStarted})
		w.type_("/memory\r")
		w.shows("Reglas 2")
		w.type_(escKey)
		w.until("closed", func(s string) bool { return !strings.Contains(s, "Reglas 2") })
		select {
		case <-w.engine.stops:
			t.Fatal("Esc stopped the turn")
		default:
		}
		w.type_("/memory\r")
		w.shows("╭─ memoria · tienda", "Reglas 2", "Esc volver") // a window over the turn
		w.happen(chat.Event{Type: chat.Question, ID: "q", Question: &chat.Ask{Kind: chat.AskConfirm, Title: "¿Seguimos?"}})
		w.shows("¿Seguimos?")
		w.happen(chat.Event{Type: chat.Answered, ID: "q", Answer: &chat.Answer{}})
		// the question stays in the conversation, which is back, and the memory
		// does not come back
		w.until("closed for good", func(s string) bool {
			return strings.Contains(s, "╭─ nxy") && !strings.Contains(s, "Reglas 2")
		})
	})
}
