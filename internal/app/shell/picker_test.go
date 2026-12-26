package shell

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/input"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

func TestPicker(t *testing.T) {
	said := words.New("es")
	opt := func(value, text string, current bool) option {
		return option{value: value, entry: render.MenuEntry{Text: text, Current: current}}
	}
	three := func() []option {
		return []option{opt("a/uno", "Uno", false), opt("a/dos", "Dos", true), opt("b/tres", "Tres", false)}
	}
	key := func(k input.Kind) input.Key { return input.Key{Kind: k} }
	write := func(text string) input.Key { return input.Key{Kind: input.Rune, Text: text} }
	shows := func(t *testing.T, m *menu, selected int, texts ...string) {
		t.Helper()
		v := m.view(said, true)
		var got []string
		for _, e := range v.Entries {
			got = append(got, e.Text)
		}
		if !slices.Equal(got, texts) || v.Selected != selected {
			t.Fatalf("on %d of %q, not on %d of %q", v.Selected, got, selected, texts)
		}
	}

	t.Run("without a list no key is taken", func(t *testing.T) {
		m := &menu{}
		if chosen, _, taken := m.key(key(input.Enter), true); taken || chosen != nil || m.view(said, true) != nil {
			t.Fatal("there is none")
		}
	})

	t.Run("filter", func(t *testing.T) {
		m := &menu{}
		m.show(&picker{search: "busca", options: three()})
		m.key(write("o"), true)
		m.key(key(input.Down), true)
		shows(t, m, 1, "Uno", "Dos")
		m.key(write("s"), true)
		shows(t, m, 0, "Dos")
		m.key(key(input.Backspace), true)
		shows(t, m, 0, "Uno", "Dos")
		m.key(key(input.KillToStart), true)
		shows(t, m, 0, "Uno", "Dos", "Tres")

		m.show(&picker{options: three()}) // not searched
		m.key(write("s"), true)
		shows(t, m, 0, "Uno", "Dos", "Tres")
	})

	t.Run("what is chosen", func(t *testing.T) {
		m := &menu{}
		m.show(&picker{options: three()})
		for _, k := range []input.Kind{input.Down, input.Down, input.Down, input.Up} {
			m.key(key(k), true)
		}
		shows(t, m, 1, "Uno", "Dos", "Tres")
		if chosen, _, _ := m.key(key(input.CtrlS), true); chosen != nil || m.open == nil {
			t.Fatal("only a model is kept")
		}
		chosen, keep, taken := m.key(key(input.Enter), true)
		if !taken || keep || chosen == nil || chosen.value != "a/dos" || m.open != nil {
			t.Fatalf("Enter: %+v, keep %v", chosen, keep)
		}
		model := opt("a/uno", "Uno", false)
		model.model = true
		m.show(&picker{options: []option{model}})
		if chosen, _, _ := m.key(key(input.CtrlS), false); chosen != nil {
			t.Fatal("there is no way to keep it")
		}
		if chosen, keep, _ := m.key(key(input.CtrlS), true); chosen == nil || !keep || m.open != nil {
			t.Fatalf("Ctrl+S: %+v, keep %v", chosen, keep)
		}
	})

	t.Run("levels", func(t *testing.T) {
		m := &menu{}
		o := opt("a/uno", "Uno", false)
		o.effort = &efforts{levels: []string{"bajo", "alto"}, marked: -1}
		m.show(&picker{options: []option{o}})
		level := func(want int) {
			t.Helper()
			if got := m.view(said, true).Entries[0].Level; got != want {
				t.Fatalf("level %d, not %d", got, want)
			}
		}
		level(-1)
		m.key(key(input.Left), true)
		level(1)
		m.key(key(input.Right), true)
		level(1)
		m.key(key(input.Left), true)
		level(0)
	})

	t.Run("where it starts", func(t *testing.T) {
		m := &menu{}
		p := &picker{loading: true}
		m.show(p)
		if v := m.view(said, true); v.Empty != said.Say("shell.menu.loading") {
			t.Fatalf("loading: %q", v.Empty)
		}
		if !m.loaded(p, three(), nil) {
			t.Fatal("it is open")
		}
		shows(t, m, 1, "Uno", "Dos", "Tres") // on the one in use

		value := "b/tres"
		p = &picker{search: "busca", loading: true}
		m.show(p)
		m.startOn(func() string { return value })
		m.restand() // nothing to stand on yet
		m.loaded(p, three(), nil)
		shows(t, m, 2, "Uno", "Dos", "Tres")
		value = "a/uno"
		m.restand()
		shows(t, m, 0, "Uno", "Dos", "Tres")
		m.key(key(input.Down), true)
		m.restand() // the person moved: it stays
		shows(t, m, 1, "Uno", "Dos", "Tres")
	})

	t.Run("what comes late", func(t *testing.T) {
		m := &menu{}
		old, now := &picker{loading: true}, &picker{loading: true}
		m.show(old)
		m.show(now)
		if m.loaded(old, three(), nil) || !now.loading {
			t.Fatal("that one was closed")
		}
		if !m.loaded(now, nil, errors.New("no")) || m.open != nil {
			t.Fatal("a list that failed is closed")
		}
		if m.loaded(now, three(), nil) {
			t.Fatal("it was closed")
		}

		c := &completion{on: true}
		dropped, a := &arguments{name: "effort"}, &arguments{name: "effort"}
		c.args = a
		c.loaded(dropped, three())
		if found := c.offering("/effort ", said); len(found) != 0 {
			t.Fatalf("of one no longer written: %d", len(found))
		}
		c.loaded(a, three())
		if found := c.offering("/effort ", said); len(found) != 3 || found[c.marked(found, "/effort ")].key != "a/dos" {
			t.Fatalf("on the one in use: %d", len(found))
		}

		of, ok := c.wantCommands()
		if !ok {
			t.Fatal("none was asked for")
		}
		if _, ok := c.wantCommands(); ok {
			t.Fatal("one read at a time")
		}
		c.another()
		c.commandsRead(engineCommands{of: of, commands: []chat.CommandInfo{{Name: "vieja"}}})
		if found := c.offering("/vieja", said); len(found) != 0 || c.args != nil {
			t.Fatal("it is of the conversation that was left")
		}
	})

	t.Run("the marked one of the list over the box", func(t *testing.T) {
		c := &completion{}
		if !c.wrote(input.Rune, "", "/") || !c.on {
			t.Fatal("a command being written opens it and asks for the commands")
		}
		if c.wrote(input.Rune, "/", "/m") {
			t.Fatal("they were asked for when it opened")
		}
		found := c.offering("/m", said)
		if len(found) < 2 || c.marked(found, "/m") != 0 {
			t.Fatalf("found: %d", len(found))
		}
		c.move(found, 0, -1)
		if at := c.marked(found, "/m"); at != len(found)-1 {
			t.Fatalf("up from the first: %d", at)
		}
		c.move(found, len(found)-1, 1)
		if at := c.marked(found, "/m"); at != 0 {
			t.Fatalf("down from the last: %d", at)
		}
		c.move(found, 0, 1)
		c.wrote(input.Rune, "/m", "/me")
		if c.picked != "" {
			t.Fatal("writing goes back to the first")
		}
		c.wrote(input.Up, "/me", "antes")
		if c.on {
			t.Fatal("a message gone back to does not open it")
		}
		if len(c.offering("hola", said)) != 0 {
			t.Fatal("a message is offered nothing")
		}
	})

	t.Run("the names of models and providers", func(t *testing.T) {
		n := &modelNames{}
		if !n.wants("a/uno") || n.wants("a/uno") {
			t.Fatal("asked once")
		}
		n.read(map[string]string{"a/uno": "Uno", "a/dos": "Dos"})
		if n.wants("a/dos") || n.of("a/dos") != "Dos" || n.of("a/tres") != "" {
			t.Fatal("it has a name already")
		}
		if !n.wantsProviders() || n.wantsProviders() {
			t.Fatal("the providers are asked once")
		}
		n.learn([]chat.Provider{{ID: "a", Name: "La A"}, {ID: "b"}})
		if n.group("a") != "La A" || n.group("b") != "b" || n.group("c") != "c" {
			t.Fatalf("groups: %q %q %q", n.group("a"), n.group("b"), n.group("c"))
		}
	})

	t.Run("the files", func(t *testing.T) {
		f := &projectFiles{}
		now := time.Now()
		if !f.due(now) || f.due(now.Add(2*filesEvery)) {
			t.Fatal("one read at a time")
		}
		f.took([]string{"docs/uno.md", "uno/dos.go", "mal\x1b.go"})
		if f.due(now.Add(filesEvery / 2)) {
			t.Fatal("they have not been there a while")
		}
		names := func(found []suggestion) (out []string) {
			for _, s := range found {
				out = append(out, s.word)
			}
			return out
		}
		if got := names(f.offering("uno")); !slices.Equal(got, []string{"docs/uno.md", "uno/dos.go"}) {
			t.Fatalf("by name first: %q", got)
		}
		if !f.due(now.Add(filesEvery)) {
			t.Fatal("again after a while")
		}
		f.took([]string{"uno.txt"})
		if got := names(f.offering("uno")); !slices.Equal(got, []string{"uno.txt"}) {
			t.Fatalf("of the files read again: %q", got)
		}
	})
}
