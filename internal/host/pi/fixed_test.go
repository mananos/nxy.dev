package pi

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// TestFixedStart checks that what a chat starts with, which the cache of the
// provider holds, does not change in the middle of it.
func TestFixedStart(t *testing.T) {
	// say sends a message and waits for the end of its turn.
	say := func(c *client, message string) {
		t.Helper()
		from := c.count(chat.TurnEnded)
		c.send(message)
		c.until(func(chat.Event) bool { return c.count(chat.TurnEnded) > from })
	}
	relaunch := func(c *client) {
		t.Helper()
		if err := c.s.Restart(); err != nil {
			t.Fatal(err)
		}
		if err := c.s.Ready(); err != nil {
			t.Fatal(err)
		}
	}
	// starts are the brief and the tools of each Pi that was launched.
	starts := func(c *client) (briefs, tools []string) {
		for _, e := range c.received() {
			if e.Argv != nil {
				briefs, tools = append(briefs, e.Brief), append(tools, e.Tools)
			}
		}
		return briefs, tools
	}
	names := func(value string) (out []string) {
		var tools []struct{ Name string }
		if err := json.Unmarshal([]byte(value), &tools); err != nil {
			t.Fatalf("%q: %v", value, err)
		}
		for _, tool := range tools {
			out = append(out, tool.Name)
		}
		return out
	}

	var off atomic.Bool
	c := open(t, Options{
		Brief: "REGLA-ZAFIRO", Memory: &fakeMemory{}, Locator: &fakeLocator{},
		Trim: func() bool { return !off.Load() },
	})
	say(c, "hola")
	say(c, "otra vez")
	off.Store(true) // shell.trim off in /config
	say(c, "sin recorte")
	relaunch(c)
	say(c, "después de relanzar")

	programs := t.TempDir()
	for _, name := range []string{"rtk", "rg", "codegraph"} {
		for _, file := range []string{name, name + ".exe"} {
			if err := os.WriteFile(filepath.Join(programs, file), nil, 0o700); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Setenv("PATH", programs+string(os.PathListSeparator)+os.Getenv("PATH"))
	relaunch(c)
	say(c, "con los programas")

	briefs, tools := starts(c)
	if len(tools) != 3 {
		t.Fatalf("%d launches", len(tools))
	}
	for i := range tools {
		if briefs[i] != "REGLA-ZAFIRO" || tools[i] != tools[0] {
			t.Errorf("launch %d was given %q and %q", i, briefs[i], tools[i])
		}
	}
	got := names(tools[0])
	for _, name := range []string{"nxy_ask", "nxy_output", "nxy_locate", "nxy_recall"} {
		if !slices.Contains(got, name) {
			t.Errorf("no %s in %q", name, got)
		}
	}

	// the "before" of the measure: all of it but the tools that spend less
	before := open(t, Options{Brief: "REGLA-ZAFIRO", Memory: &fakeMemory{}, noSavers: true})
	say(before, "hola")
	_, tools = starts(before)
	want := slices.DeleteFunc(got, func(name string) bool { return name == outputTool || name == locateTool })
	if len(tools) != 1 || !slices.Equal(names(tools[0]), want) {
		t.Errorf("without the new tools: %q, want %q", tools, want)
	}
}
