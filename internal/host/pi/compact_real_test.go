package pi

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// TestPiCompact sums up a conversation with the installed Pi and the provider of
// testdata, which calls no model. It only runs on request: NXY_PI_TREE=1.
func TestPiCompact(t *testing.T) {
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
	// start opens a Pi whose settings keep that much of the recent conversation
	// out of a summary.
	start := func(t *testing.T, keep string) *client {
		t.Helper()
		agent := t.TempDir()
		settings := `{"compaction":{"reserveTokens":20000,"keepRecentTokens":` + keep + `}}`
		if err := os.WriteFile(filepath.Join(agent, "settings.json"), []byte(settings), 0o600); err != nil {
			t.Fatal(err)
		}
		s, err := Open(Options{
			Dir: t.TempDir(), Model: "prueba/prueba",
			Env:  []string{"PI_CODING_AGENT_DIR=" + agent, "PI_OFFLINE=1"},
			argv: append(install.Argv(), "--extension", provider),
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() }) // runs before the folders are removed
		return &client{t: t, s: s}
	}
	// until is the one of client, with the time a real Pi takes.
	until := func(t *testing.T, c *client, match func(chat.Event) bool) chat.Event {
		t.Helper()
		timeout := time.After(treeWait)
		for {
			select {
			case e, ok := <-c.s.Events():
				if !ok {
					t.Fatalf("events closed: %+v", c.events)
				}
				c.events = append(c.events, e)
				c.chat.Apply(e)
				if match(e) {
					return e
				}
			case <-timeout:
				t.Fatalf("no event: %+v", c.events)
			}
		}
	}
	say := func(t *testing.T, c *client) {
		t.Helper()
		for _, text := range []string{"carpeta", "herramientas"} {
			c.send(text)
			until(t, c, ofType(chat.TurnEnded))
		}
	}
	compact := func(c *client, notes string) <-chan error {
		done := make(chan error, 1)
		go func() { done <- c.s.Compact(notes) }()
		return done
	}
	ended := func(t *testing.T, done <-chan error) error {
		t.Helper()
		select {
		case err := <-done:
			return err
		case <-time.After(treeWait):
			t.Fatal("Compact did not return")
			return nil
		}
	}

	t.Run("sums up and says how much is left", func(t *testing.T) {
		c := start(t, "1")
		say(t, c)
		// the context comes after the turn, with what Pi is set to keep free
		e := until(t, c, func(e chat.Event) bool { return e.Type == chat.Context && e.Context.Limit != nil })
		if *e.Context.Limit != 80000 || e.Context.Used == nil || *e.Context.Used == 0 {
			t.Errorf("context = %+v", e.Context)
		}
		done := compact(c, "")
		e = until(t, c, ofType(chat.Compacted))
		if e.Failed || !strings.Contains(e.Text, "RESUMEN") {
			t.Errorf("compacted = %+v", e)
		}
		if err := ended(t, done); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("is stopped", func(t *testing.T) {
		c := start(t, "1")
		say(t, c)
		done := compact(c, "frenado")
		until(t, c, ofType(chat.Compacting))
		c.s.Stop()
		if err := ended(t, done); !errors.Is(err, ErrStopped) {
			t.Errorf("Compact = %v", err)
		}
		if e := until(t, c, ofType(chat.Compacted)); !e.Failed {
			t.Errorf("compacted = %+v", e)
		}
	})

	t.Run("there is nothing to sum up", func(t *testing.T) {
		c := start(t, "20000")
		say(t, c)
		err := ended(t, compact(c, ""))
		if err == nil || !strings.Contains(err.Error(), "Nothing to compact") {
			t.Errorf("Compact = %v", err)
		}
	})
}
