package render

import (
	"math"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/words"
)

func pinnedSettings() *Settings {
	sound := SettingGroup{Name: "Sonido", Rows: []SettingRow{
		{Name: "Avisar con sonido", Value: "sí", Origin: "tuya", Own: true},
		{Name: "Cuando termina", Value: "suave", Note: "Enter lo prueba", Origin: "tuya", Own: true},
		{Name: "Cuando falla", Value: "grave", Note: "Enter lo prueba", Origin: "de fábrica"},
		{Name: "Cuando te espera", Value: "doble", Note: "Enter lo prueba", Origin: "de fábrica"},
		{Name: "Si no tocás una tecla en", Value: "10 segundos", Origin: "de fábrica"},
	}}
	notices := SettingGroup{Name: "Avisos", Rows: []SettingRow{
		{Name: "Charla casi llena", Value: "al 80%", Note: "antes de resumir", Origin: "de fábrica"},
		{Name: "Versión nueva", Value: "sí", Note: "tu cambio no se nota acá", Origin: "del proyecto"},
	}}
	screen := SettingGroup{Name: "Pantalla", Rows: []SettingRow{{Name: "Animación", Value: "sí", Origin: "de fábrica"}}}
	return &Settings{Words: es, Groups: []SettingGroup{sound, notices, screen}, Selected: 1}
}

func settingsRows(s *Settings, width, height int) []string {
	var out []string
	for _, r := range s.Rows(width, height) {
		out = append(out, said(r))
	}
	return out
}

func TestSettingsView(t *testing.T) {
	has := func(t *testing.T, rows []string, want ...string) {
		t.Helper()
		all := strings.Join(rows, "\n")
		for _, w := range want {
			if !strings.Contains(all, w) {
				t.Errorf("%q is not seen:\n%s", w, all)
			}
		}
	}
	line := func(t *testing.T, rows []string, name string) string {
		t.Helper()
		for _, r := range rows {
			if strings.Contains(r, name) {
				return r
			}
		}
		t.Fatalf("no row of %q:\n%s", name, strings.Join(rows, "\n"))
		return ""
	}

	t.Run("by group, with the value and whose it is", func(t *testing.T) {
		rows := settingsRows(pinnedSettings(), 82, math.MaxInt)
		has(t, rows, "Buscar", "Sonido", "Avisos", "Pantalla", "tu cambio no se nota acá", "del proyecto")
		chosen := line(t, rows, "Cuando termina")
		for _, w := range []string{"› ", "‹ suave ›", "Enter lo prueba", "tuya"} {
			if !strings.Contains(chosen, w) {
				t.Errorf("the chosen one lacks %q: %q", w, chosen)
			}
		}
		other := line(t, rows, "Cuando falla")
		if strings.Contains(other, "‹") || strings.Contains(other, "›") || !strings.HasSuffix(strings.TrimRight(other, " "), "de fábrica") {
			t.Errorf("one not chosen: %q", other)
		}
		if at, want := Width(chosen[:strings.Index(chosen, "suave")]), Width(other[:strings.Index(other, "grave")]); at != want {
			t.Errorf("the values are not in a column: %d and %d", at, want)
		}
	})

	t.Run("nothing passes the width, and the chosen one says all", func(t *testing.T) {
		for _, width := range []int{76, 50, 34, 18} {
			rows := settingsRows(pinnedSettings(), width, math.MaxInt)
			for _, r := range rows {
				if Width(r) > width {
					t.Errorf("at %d: too wide: %q", width, r)
				}
			}
			if width >= 34 {
				has(t, rows, "suave", "tuya", "Enter lo prueba")
			}
		}
	})

	t.Run("two or more spaces part the note from whose it is", func(t *testing.T) {
		for _, lang := range []string{"es", "en"} {
			said := words.New(lang)
			test, project := said.Say("shell.config.test"), said.Say("shell.config.project_note")
			withdraw := said.Say("shell.config.withdraw")
			own, factory, repo := said.Say("shell.config.own"), said.Say("shell.config.factory"), said.Say("shell.config.project")
			rows := []SettingRow{
				{Name: said.Say("shell.sound_done"), Value: said.Say("shell.config.tone.soft"), Note: test, Origin: factory},
				{Name: said.Say("shell.sound_after"), Value: said.Say("shell.config.seconds", "n", 10), Origin: factory},
				{Name: said.Say("shell.updates"), Value: said.Say("shell.config.yes"), Note: project, Origin: repo},
				{Name: said.Say("shell.web"), Value: said.Say("shell.config.yes"), Note: withdraw, Origin: own},
			}
			for _, z := range []struct{ width, height int }{{130, 40}, {80, 24}} {
				for chosen := range rows {
					s := newScreen(t, z.width, z.height)
					v := chatView(talkOf(turnDone))
					v.Words, v.Width, v.Height = said, z.width, z.height
					v.Pane = &Settings{Words: said, Selected: chosen,
						Groups: []SettingGroup{{Name: said.Say("shell.config.sound"), Rows: rows}}}
					s.write((&Painter{Words: said}).Paint(v))
					seen := s.Text()
					noted := 0
					for _, line := range strings.Split(seen, "\n") {
						for _, note := range []string{test, project, withdraw} {
							_, after, found := strings.Cut(line, note)
							if !found {
								continue
							}
							noted++
							for _, origin := range []string{own, factory, repo} {
								if at := strings.Index(after, origin); at >= 0 && !strings.HasPrefix(after, "  ") {
									t.Errorf("%s at %d: %q", lang, z.width, line)
								}
							}
						}
					}
					if rows[chosen].Note != "" && noted == 0 {
						t.Errorf("%s at %d: the note of the chosen one is not seen:\n%s", lang, z.width, seen)
					}
					if z.width == 130 {
						top := rowWith(s, z.height, "╭─ "+said.Say("shell.config.title")+" ")
						if left := columnOf(s, top, "╭─ "); left != (z.width-settingsWidth)/2 {
							t.Errorf("%s: the window starts at %d", lang, left)
						}
					}
				}
			}
		}
	})

	t.Run("the chosen one is always seen", func(t *testing.T) {
		s := pinnedSettings()
		for _, selected := range []int{0, 3, 7, 2, 0} {
			s.Selected = selected
			rows := settingsRows(s, 76, 6)
			if len(rows) > 6 {
				t.Fatalf("%d rows", len(rows))
			}
			has(t, rows, "Buscar", "› ")
		}
	})

	t.Run("searching, without a match, loading and with a warning", func(t *testing.T) {
		s := pinnedSettings()
		s.Query, s.Cursor, s.Groups, s.All, s.Selected = "zzz", 3, nil, s.Groups, 0
		has(t, settingsRows(s, 76, math.MaxInt), "zzz", "Nada")
		if n, all := len(settingsRows(s, 76, math.MaxInt)), s.full(76); n >= all {
			t.Errorf("the window does not keep its height: %d rows of %d", n, all)
		}
		has(t, settingsRows(&Settings{Words: es, Loading: true}, 76, math.MaxInt), "Leyendo")
		s = pinnedSettings()
		s.Warning = "config.json está roto: no se toca"
		has(t, settingsRows(s, 76, math.MaxInt), "está roto", "Cuando termina")
	})

	t.Run("in its window, with the keys and the cursor in the search", func(t *testing.T) {
		for _, z := range []struct{ width, height int }{{130, 40}, {80, 24}, {40, 12}, {20, 6}} {
			s := newScreen(t, z.width, z.height)
			v := chatView(talkOf(turnDone))
			pane := pinnedSettings()
			pane.Query, pane.Cursor = "cua", 3
			v.Words, v.Pane, v.Width, v.Height = es, pane, z.width, z.height
			s.write((&Painter{Words: es}).Paint(v))
			seen := s.Text()
			if z.width >= 80 {
				has(t, strings.Split(seen, "\n"), "Configuración", "Buscar  cua", "Supr", "Esc borrar", "Cuando termina")
			}
		}
	})
}
