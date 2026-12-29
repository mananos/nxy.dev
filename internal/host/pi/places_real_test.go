package pi

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/scout"
)

// TestPiLocate checks nxy_locate in the installed Pi, with the provider of
// testdata: it needs no account and calls no model. It only runs on request:
// NXY_PI_TREE=1.
func TestPiLocate(t *testing.T) {
	if os.Getenv("NXY_PI_TREE") != "1" {
		t.Skip("sólo con NXY_PI_TREE=1")
	}
	install, err := Locate()
	if err != nil {
		t.Fatal(err)
	}
	provider, err := filepath.Abs(filepath.Join("testdata", "provider.ts"))
	if err != nil {
		t.Fatal(err)
	}
	dir, agent := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(dir, "total.go"), "func Total() {}\n")
	writeFile(t, filepath.Join(dir, ".env"), "CLAVE=ZAFIRO\n")
	s, err := Open(Options{
		Dir: dir, Model: "prueba/prueba", Words: es,
		Env: []string{"PI_CODING_AGENT_DIR=" + agent, "PI_OFFLINE=1"},
		Locator: &fakeLocator{found: []scout.Place{
			{Path: "total.go", Line: 1, Kind: "function", Name: "Total", Text: "func Total() {}"},
			{Path: ".env", Line: 1, Kind: "use", Text: "CLAVE=ZAFIRO"},
		}},
		argv: append(install.Argv(), "--extension", provider),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	c := &client{t: t, s: s}

	c.send(`nxy_locate {"query":"Total"}`)
	timeout := time.After(treeWait)
	for ended := false; !ended; {
		select {
		case e, ok := <-c.s.Events():
			if !ok {
				t.Fatalf("events closed: %+v", c.events)
			}
			c.events = append(c.events, e)
			c.chat.Apply(e)
			if e.Type == chat.Question {
				t.Fatalf("it asked: %+v", e.Question)
			}
			ended = e.Type == chat.TurnEnded
		case <-timeout:
			t.Fatalf("the turn did not end: %+v", c.events)
		}
	}
	var said []string
	var step chat.Item
	for _, it := range c.chat.Items {
		switch it.Kind {
		case chat.KindTool:
			step = it
		case chat.KindText:
			said = append(said, it.Text)
		}
	}
	got := strings.Join(said, "\n")
	if !strings.Contains(got, "total.go:1") || strings.Contains(got, "ZAFIRO") {
		t.Errorf("the model got %q", got)
	}
	if step.Action != chat.ActionLocate || !slices.Equal(step.Places, []chat.Place{{Path: "total.go", Line: 1, What: "func Total() {}"}}) {
		t.Errorf("step = %+v", step)
	}
}
