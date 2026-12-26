package render

import (
	"slices"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/words"
)

// remembering is the memory with the second of three rules chosen.
func remembering(noColor bool) *Memory {
	m := &Memory{Words: words.New("es"), NoColor: noColor, Project: "tienda", Selected: 1}
	m.Sections[MemoryRules] = []MemoryItem{
		{Alias: "K1", Text: "Los importes van en centavos", Rule: true},
		{Alias: "K3", Text: "El IVA se calcula en \x1b[31mimpuestos.go\x1b[0m\x07, no en los handlers", Rule: true,
			Question: "¿Dónde se calcula\x1b]0;x\x07 el IVA?", Where: []string{"src/impuestos/**"}},
		{Alias: "K4", Text: "Todo endpoint nuevo lleva una prueba", Rule: true},
	}
	m.Sections[MemoryLearnings] = []MemoryItem{{Alias: "A7", Text: "CSV con BOM", Files: []string{"src/csv.go"}, Seen: 3}}
	return m
}

// memoryRows is what each row of the memory says.
func memoryRows(m *Memory, width, height int) []string {
	var out []string
	for _, r := range m.Rows(width, height) {
		var s strings.Builder
		for _, c := range r {
			s.WriteString(c.Text)
		}
		out = append(out, strings.TrimRight(s.String(), " "))
	}
	return out
}

func TestMemoryLook(t *testing.T) {
	about := [MemorySections]string{
		"lo que nxy respeta siempre en este proyecto",
		"lo que vale en todos tus proyectos",
		"lo que fue averiguando de este proyecto",
	}
	tabbed := [MemorySections]string{"Reglas 3", "De todos tus proyectos 0", "Aprendizajes 1"}
	// under is what of the first row is over the thick part of the second
	under := func(rows []string) string {
		tabs, rule := []rune(rows[0]), []rune(rows[1])
		var s []rune
		for i, r := range rule {
			if r == '━' && i < len(tabs) {
				s = append(s, tabs[i])
			}
		}
		return string(s)
	}

	t.Run("each section underlined and explained", func(t *testing.T) {
		for section := range MemorySections {
			m := remembering(false)
			m.Section, m.Selected = section, 0
			got := memoryRows(m, 80, 24)
			if under(got) != tabbed[section] {
				t.Errorf("underlined %q, want %q:\n%s", under(got), tabbed[section], strings.Join(got, "\n"))
			}
			if rest := strings.ReplaceAll(strings.TrimPrefix(got[1], "  "), "━", "─"); rest != strings.Repeat("─", 76) {
				t.Errorf("the rule is %q", got[1])
			}
			if got[2] != "  "+about[section] || got[3] != "" {
				t.Errorf("not explained:\n%s", strings.Join(got, "\n"))
			}
			for _, c := range m.Rows(80, 24)[1] {
				if c.Text == "━" && c.Style != theme(false)[attention] {
					t.Fatalf("the chosen part is not yellow: %+v", c.Style)
				}
			}
		}
	})

	t.Run("explained while searching", func(t *testing.T) {
		m := remembering(false)
		m.Sections[MemoryRules], m.Selected, m.Query = nil, 0, "zzz"
		mustContain(t, strings.Join(memoryRows(m, 80, 24), "\n"), about[MemoryRules], "Nada coincide", "━")
	})

	t.Run("an empty row between items", func(t *testing.T) {
		got := strings.Join(memoryRows(remembering(true), 80, 24), "\n")
		mustContain(t, got, "Los importes van en centavos\n\n  › K3", "src/impuestos/**\n\n    K4")
		m := remembering(true)
		m.Selected = 0
		mustContain(t, strings.Join(memoryRows(m, 80, 24), "\n"), "no en los handlers\n\n    K4")
	})

	t.Run("low, the air goes before what is read", func(t *testing.T) {
		texts := []string{"Reglas 3", about[MemoryRules], "K1", "› K3", "K4", "Responde a", "Vale para"}
		for height := 1; height <= 14; height++ {
			got := memoryRows(remembering(true), 80, height)
			all := strings.Join(got, "\n")
			if len(got) > height || !strings.Contains(all, "› K3") {
				t.Fatalf("at %d the chosen one is not in view:\n%s", height, all)
			}
			missing := slices.ContainsFunc(texts, func(s string) bool { return !strings.Contains(all, s) })
			if missing && slices.Contains(got, "") {
				t.Errorf("at %d a text is cut with an empty row left:\n%s", height, all)
			}
			if height >= 7 && missing {
				t.Errorf("at %d all of it fits:\n%s", height, all)
			}
		}
		for height, c := range map[int]struct {
			empty int
			rule  bool
		}{11: {3, true}, 10: {1, true}, 9: {1, true}, 8: {0, true}, 7: {0, false}} {
			got := memoryRows(remembering(true), 80, height)
			empty := 0
			for _, r := range got {
				if r == "" {
					empty++
				}
			}
			if rule := strings.Contains(strings.Join(got, "\n"), "━"); empty != c.empty || rule != c.rule {
				t.Errorf("at %d: %d empty rows and rule %v:\n%s", height, empty, rule, strings.Join(got, "\n"))
			}
		}
	})

	t.Run("the air does not change with the chosen one", func(t *testing.T) {
		for selected := range 3 {
			m := remembering(true)
			m.Selected = selected
			got := memoryRows(m, 80, 10)
			if got[3] != "" || slices.Contains(got[4:], "") {
				t.Errorf("chosen %d:\n%s", selected, strings.Join(got, "\n"))
			}
		}
	})

	t.Run("a long list in a normal window keeps the air", func(t *testing.T) {
		m := remembering(true)
		for range 30 {
			m.Sections[MemoryRules] = append(m.Sections[MemoryRules], MemoryItem{Alias: "K9", Text: "otra"})
		}
		m.Selected = 20
		got := strings.Join(memoryRows(m, 80, 18), "\n")
		mustContain(t, got, "› K9", "Vale para", "otra\n\n    K9")
	})

	t.Run("narrow has no rule", func(t *testing.T) {
		got := strings.Join(memoryRows(remembering(true), 30, 40), "\n")
		mustContain(t, got, "[Reglas 3]")
		if strings.ContainsAny(got, "━─") {
			t.Fatalf("a rule under sections in two rows:\n%s", got)
		}
	})

	t.Run("without color", func(t *testing.T) {
		mustContain(t, drawnMemory(t, remembering(true), 80, 24), "[Reglas 3]", "━", about[MemoryRules])
	})

	t.Run("how much a rule was used", func(t *testing.T) {
		m := remembering(true)
		m.Sections[MemoryRules][1].Used, m.Sections[MemoryRules][1].Cited = 22, 3
		mustContain(t, drawnMemory(t, m, 80, 24), "22 veces, citada 3")
	})
}

func drawnMemory(t *testing.T, m *Memory, width, height int) string {
	t.Helper()
	s := newScreen(t, width, height)
	p := &Painter{Words: m.Words, NoColor: m.NoColor}
	s.write(p.Paint(View{Words: m.Words, Width: width, Height: height, Pane: m, Project: "tienda"}))
	return s.Text()
}

func TestMemoryRender(t *testing.T) {
	for name, c := range map[string]struct {
		width, height int
		noColor       bool
	}{"wide": {140, 36, false}, "eighty columns": {80, 24, false}, "without color": {80, 24, true}} {
		t.Run(name, func(t *testing.T) {
			got := drawnMemory(t, remembering(c.noColor), c.width, c.height)
			mustContain(t, got, "memoria · tienda", "Reglas 3", "Aprendizajes 1", "K1", "› K3", "K4",
				"Responde a", "¿Dónde se calcula el IVA?", "Vale para", "src/impuestos/**", "impuestos.go",
				"buscar, por ejemplo", "B borrar", "Esc volver")
			if c.noColor {
				mustContain(t, got, "[Reglas 3]")
			}
			if strings.Contains(got, "31m") {
				t.Fatalf("orders of the terminal are seen:\n%s", got)
			}
		})
	}

	t.Run("low keeps the chosen one in view", func(t *testing.T) {
		m := remembering(true)
		m.Selected = 2
		mustContain(t, drawnMemory(t, m, 80, 14), "Reglas 3", "› K4", "Todo endpoint nuevo")
	})

	t.Run("searching and confirming", func(t *testing.T) {
		m := remembering(true)
		m.Searching, m.Query, m.Cursor = true, "iva", 3
		mustContain(t, drawnMemory(t, m, 80, 24), "/ iva", "Supr borrar", "quitar la búsqueda")
		m.Confirm = true
		got := drawnMemory(t, m, 80, 24)
		mustContain(t, got, "¿Borrar K3?", "charlas nuevas", "› No", "  Sí, borrarla", "Enter confirmar", "Esc no")
		if strings.Contains(got, "/ iva") {
			t.Errorf("the search is seen beside the options:\n%s", got)
		}
		m.Yes = true
		mustContain(t, drawnMemory(t, m, 80, 24), "  No", "› Sí, borrarla")
		// in a low window the one marked is still seen
		mustContain(t, drawnMemory(t, m, 80, 8), "› Sí, borrarla")
	})
}

// TestMemoryHeight: the window of the memory is as tall as its longest section,
// and stays so from one to another and while it is searched.
func TestMemoryHeight(t *testing.T) {
	full := func(n int) *Memory {
		m := remembering(false)
		for range n {
			m.Sections[MemoryLearnings] = append(m.Sections[MemoryLearnings], MemoryItem{Alias: "A9", Text: "otra"})
		}
		m.All = m.Sections
		return m
	}
	tall := func(m *Memory) int {
		t.Helper()
		s := painted(t, View{Words: m.Words, Project: "tienda", Chat: talked(36000), Title: "t", Pane: m, Width: 140, Height: 50})
		top := rowWith(s, 50, "╭─ memoria")
		if top < windowAir {
			t.Fatalf("no window:\n%s", s.text())
		}
		left := columnOf(s, top, "╭─ memoria")
		for y := top + 1; y < 50; y++ {
			if s.Cell(y, left).Text == "╰" {
				return y - top + 1
			}
		}
		t.Fatalf("it does not close:\n%s", s.text())
		return 0
	}
	empty := tall(&Memory{Words: es, Project: "tienda"})
	if empty < memoryLeast+2 || empty > 20 {
		t.Errorf("empty is %d rows", empty)
	}
	long := full(12)
	h := tall(long)
	if h <= empty || h > 50-2*windowAir {
		t.Errorf("with much it is %d rows, empty %d", h, empty)
	}
	if most := tall(full(80)); most != 50-2*windowAir {
		t.Errorf("with too much it is %d rows", most)
	}
	for section := range MemorySections {
		long.Section, long.Selected = section, 0
		if got := tall(long); got != h {
			t.Errorf("section %d: %d rows, not %d", section, got, h)
		}
	}
	long.Section, long.Searching, long.Query = MemoryRules, true, "zzz"
	long.Sections = [MemorySections][]MemoryItem{}
	if got := tall(long); got != h {
		t.Errorf("searching: %d rows, not %d", got, h)
	}

	// at the start the dog fits over it
	s := painted(t, View{Words: es, Project: "tienda", Pane: &Memory{Words: es, Project: "tienda"}, Width: 140, Height: 40})
	top := rowWith(s, 40, "╭─ memoria")
	dog := strings.IndexFunc(s.text(), func(r rune) bool { return r > '⠀' && r <= '⣿' })
	if top < 0 || dog < 0 || dog > strings.Index(s.text(), "╭─ memoria") {
		t.Errorf("no dog over it:\n%s", s.text())
	}
}
