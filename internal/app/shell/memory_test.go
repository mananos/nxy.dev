package shell

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/memory"
	"github.com/mananos/nxy.dev/v2/internal/shell/input"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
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

func TestMemoryPart(t *testing.T) {
	said := words.New("es")
	key := func(k input.Kind) input.Key { return input.Key{Kind: k} }
	write := func(text string) input.Key { return input.Key{Kind: input.Rune, Text: text} }
	opened := func(sought string) *remembering {
		r := newRemembering(said, false, "tienda", sought)
		r.take(aMemory().all, nil, false, said)
		return r
	}
	press := func(t *testing.T, r *remembering, want memoryAct, keys ...input.Key) {
		t.Helper()
		for _, k := range keys {
			if got := r.key(k, "b"); got != want {
				t.Fatalf("%+v: %v, not %v", k, got, want)
			}
		}
	}
	found := func(t *testing.T, r *remembering, section int, counts ...int) {
		t.Helper()
		var got []int
		for _, items := range r.view.Sections {
			got = append(got, len(items))
		}
		if !slices.Equal(got, counts) || r.view.Section != section {
			t.Fatalf("on %d of %v, not on %d of %v", r.view.Section, got, section, counts)
		}
	}

	t.Run("sections", func(t *testing.T) {
		r := opened("")
		found(t, r, render.MemoryRules, 2, 1, 1)
		press(t, r, memoryStays, key(input.Down), key(input.Down))
		if id, alias := r.chosen(); id != "r2" || alias != "K3" {
			t.Fatalf("on the last one: %s %s", id, alias)
		}
		press(t, r, memoryStays, key(input.Left))
		found(t, r, render.MemorySections-1, 2, 1, 1)
		press(t, r, memoryStays, key(input.Right))
		found(t, r, render.MemoryRules, 2, 1, 1)
		press(t, r, memoryClose, key(input.Esc))
	})

	t.Run("search", func(t *testing.T) {
		r := opened("csv")
		found(t, r, render.MemoryLearnings, 0, 0, 1) // goes where it is
		press(t, r, memoryStays, key(input.Esc))     // leaves the search first
		found(t, r, render.MemoryLearnings, 2, 1, 1)
		press(t, r, memoryStays, write("/"), write("montos"), write("b"), key(input.Backspace))
		found(t, r, render.MemoryRules, 1, 0, 0)
		press(t, r, memoryStays, key(input.Enter), key(input.Esc))
		found(t, r, render.MemoryRules, 2, 1, 1)
	})

	t.Run("confirm", func(t *testing.T) {
		r := opened("")
		press(t, r, memoryStays, write("b"))
		if !r.view.Confirm || r.view.Yes {
			t.Fatal("it asks, on no")
		}
		press(t, r, memoryStays, write("x"), key(input.Enter))
		if r.view.Confirm {
			t.Fatal("answered")
		}
		press(t, r, memoryStays, key(input.Delete), key(input.Esc), key(input.Delete), key(input.Down))
		press(t, r, memoryForget, key(input.Enter))
		if id, alias, ok := r.forgetting(); !ok || id != "r1" || alias != "K1" {
			t.Fatalf("forgetting %s %s %v", id, alias, ok)
		}
		press(t, r, memoryStays, write("b"))
		if r.view.Confirm {
			t.Fatal("one deletion at a time")
		}
		r.take(Memories{}, nil, true, said)
		if _, _, ok := r.forgetting(); ok {
			t.Fatal("what was asked about is no longer there")
		}
	})

	t.Run("a memory that cannot be read", func(t *testing.T) {
		r := newRemembering(said, false, "tienda", "")
		r.take(Memories{}, words.NewFault("memory.newer"), false, said)
		if r.view.Loading || r.view.Failed == "" {
			t.Fatalf("%+v", r.view)
		}
		press(t, r, memoryStays, write("b"))
		if r.view.Confirm {
			t.Fatal("nothing to delete")
		}
	})
}

// slowMemory is a memory that is read only when the gate lets it.
type slowMemory struct {
	*remembered
	gate chan struct{}
}

func (m slowMemory) List(ctx context.Context) (Memories, error) {
	<-m.gate
	return m.remembered.List(ctx)
}

// read lets one read of the memory end.
func (m slowMemory) read(t *testing.T) {
	t.Helper()
	select {
	case m.gate <- struct{}{}:
	case <-time.After(wait):
		t.Fatal("the memory is not read")
	}
}

func TestMemorySearchKeys(t *testing.T) {
	const upKey, leftKey = "\x1b[A", "\x1b[D"
	open := func(t *testing.T) *world {
		t.Helper()
		w := startMemory(t, aMemory())
		w.type_("/memory\r")
		w.shows("Reglas 2")
		return w
	}

	t.Run("erasing letters, a word and all", func(t *testing.T) {
		w := open(t)
		w.type_("/")
		w.type_("montox")
		w.shows("Reglas 0")
		w.type_("\x7f")
		w.shows("Reglas 1", "monto")
		w.type_("s como")
		w.shows("montos como")
		w.type_("\x17")
		w.until("without the last word", func(s string) bool { return !strings.Contains(s, "como ") && strings.Contains(s, "Reglas 1") })
		w.type_("\x15")
		w.shows("Reglas 2", "K3")
		w.type_("csv") // still searching
		w.shows("Reglas 0", "Aprendizajes 1")
	})

	t.Run("erasing without searching does nothing", func(t *testing.T) {
		w := open(t)
		w.type_("\x7f\x17\x15")
		w.type_(downKey)
		w.shows("Reglas 2", "¿Dónde se calcula el IVA?")
	})

	t.Run("the arrows move in what was found and esc leaves the search first", func(t *testing.T) {
		w := open(t)
		w.type_("/")
		w.type_("en")
		w.shows("Reglas 2", "¿Cómo guardamos los montos?")
		w.type_(downKey)
		w.shows("¿Dónde se calcula el IVA?")
		w.type_(upKey)
		w.shows("¿Cómo guardamos los montos?")
		w.type_(rightKey)
		w.shows("Sin abreviaturas")
		w.type_(leftKey)
		w.shows("¿Cómo guardamos los montos?")
		w.type_(escKey)
		w.shows("Reglas 2", "Aprendizajes 1")
		w.type_("b") // not searching any more: it asks to delete
		w.shows("¿Borrar K1?")
		w.type_(escKey)
		w.until("no question", func(s string) bool { return !strings.Contains(s, "¿Borrar") })
		w.type_(escKey)
		w.until("closed", func(s string) bool { return !strings.Contains(s, "Reglas 2") })
		w.nothingSent()
	})
}

func TestMemoryClosedWhileRead(t *testing.T) {
	closed := func(w *world) {
		w.t.Helper()
		w.until("closed", func(s string) bool { return !strings.Contains(s, "memoria · tienda") })
	}
	stays := func(w *world) {
		w.t.Helper()
		time.Sleep(100 * time.Millisecond)
		if frame := w.frame(); strings.Contains(frame, "memoria · tienda") || strings.Contains(frame, "Reglas") {
			w.t.Fatalf("it came back:\n%s", frame)
		}
	}

	t.Run("on opening", func(t *testing.T) {
		m := slowMemory{aMemory(), make(chan struct{})}
		w := startMemory(t, m)
		w.type_("/memory\r")
		w.shows("memoria · tienda")
		w.type_(escKey)
		closed(w)
		m.read(t)
		stays(w)
		w.type_("sigue\r")
		w.gets("sigue")
	})

	t.Run("after deleting, which is told", func(t *testing.T) {
		m := slowMemory{aMemory(), make(chan struct{})}
		w := startMemory(t, m)
		w.type_("/memory\r")
		m.read(t)
		w.shows("K1", "Responde a")
		w.type_("b")
		w.shows("¿Borrar K1?")
		w.type_(downKey + "\r")
		w.type_(escKey)
		closed(w)
		m.read(t)
		w.shows("borré K1")
		stays(w)
	})
}
