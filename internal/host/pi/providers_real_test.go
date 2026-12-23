package pi

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// TestPiProviders checks in the installed Pi that the folder of Claude is set
// only while the bridge is the chosen provider, with the provider of testdata
// under both names. It only runs on request: NXY_PI_TREE=1.
func TestPiProviders(t *testing.T) {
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
	// the folder the person had, which comes back on leaving the bridge
	const mine = "la-mia"
	own := filepath.Join(os.Getenv("NXY_HOME"), "pi", "claude")
	start := func(t *testing.T, model string) *client {
		t.Helper()
		agent := t.TempDir()
		s, err := Open(Options{
			Dir: t.TempDir(), Model: model,
			Env:  []string{"PI_CODING_AGENT_DIR=" + agent, "PI_OFFLINE=1", "CLAUDE_CONFIG_DIR=" + mine},
			argv: append(install.Argv(), "--extension", provider),
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() }) // runs before the folders are removed
		return &client{t: t, s: s}
	}
	// folder asks the model for the folder of Claude that is set.
	folder := func(t *testing.T, c *client, want string) {
		t.Helper()
		from := len(c.chat.Items)
		c.send("carpeta")
		timeout := time.After(treeWait)
		for {
			select {
			case e, ok := <-c.s.Events():
				if !ok {
					t.Fatalf("events closed: %+v", c.events)
				}
				c.events = append(c.events, e)
				c.chat.Apply(e)
				if e.Type != chat.TurnEnded {
					continue
				}
				for _, it := range c.chat.Items[from:] {
					if it.Kind == chat.KindText && it.Text == "carpeta: "+want+"." {
						return
					}
				}
				t.Fatalf("want %q: %+v", want, c.chat.Items[from:])
			case <-timeout:
				t.Fatalf("the turn did not end: %+v", c.events)
			}
		}
	}

	t.Run("al cambiar al puente y volver", func(t *testing.T) {
		c := start(t, "prueba/prueba")
		folder(t, c, mine)
		if err := c.s.SetModel("claude-bridge", "prueba"); err != nil {
			t.Fatal(err)
		}
		folder(t, c, own)
		if err := c.s.SetModel("prueba", "prueba"); err != nil {
			t.Fatal(err)
		}
		folder(t, c, mine)
	})

	t.Run("al abrir en el puente", func(t *testing.T) {
		folder(t, start(t, "claude-bridge/prueba"), own)
	})
}
