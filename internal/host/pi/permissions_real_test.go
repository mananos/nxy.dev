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

// TestPiPermissions checks the extension of permissions in the installed Pi,
// with the provider of testdata: it needs no account and calls no model. It only
// runs on request: NXY_PI_TREE=1.
func TestPiPermissions(t *testing.T) {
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
	start := func(t *testing.T, extension []byte) (*client, string) {
		t.Helper()
		dir, agent := t.TempDir(), t.TempDir()
		s, err := Open(Options{
			Dir: dir, Model: "prueba/prueba",
			Env:       []string{"PI_CODING_AGENT_DIR=" + agent, "PI_OFFLINE=1"},
			argv:      append(install.Argv(), "--extension", provider),
			extension: extension,
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() }) // runs before the folders are removed
		return &client{t: t, s: s}, dir
	}
	// run asks the model for a write, answers the permission and returns what
	// the model got back.
	run := func(t *testing.T, c *client, a chat.Answer) string {
		t.Helper()
		c.send(`write {"path":"marca.txt","content":"hecho"}`)
		timeout := time.After(treeWait)
		for {
			select {
			case e, ok := <-c.s.Events():
				if !ok {
					t.Fatalf("events closed: %+v", c.events)
				}
				c.events = append(c.events, e)
				c.chat.Apply(e)
				switch e.Type {
				case chat.Question:
					if e.Question.Kind != chat.AskPermission || e.Question.Title != "write" {
						t.Fatalf("question = %+v", e.Question)
					}
					c.answer(e.ID, a)
				case chat.TurnEnded:
					if c.count(chat.Question) != 1 {
						t.Fatalf("questions = %d: %+v", c.count(chat.Question), c.events)
					}
					return strings.Join(texts(c.chat), "\n")
				}
			case <-timeout:
				t.Fatalf("the turn did not end: %+v", c.events)
			}
		}
	}
	yes, no := true, false

	t.Run("negada no toca el disco", func(t *testing.T) {
		c, dir := start(t, nil)
		got := run(t, c, chat.Answer{Confirmed: &no, Value: "porque ZAFIRO"})
		if _, err := os.Stat(filepath.Join(dir, "marca.txt")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the tool ran: %v", err)
		}
		if !strings.Contains(got, "porque ZAFIRO") {
			t.Errorf("the model did not get the reason: %q", got)
		}
	})

	t.Run("permitida sí", func(t *testing.T) {
		c, dir := start(t, nil)
		got := run(t, c, chat.Answer{Confirmed: &yes})
		if b, err := os.ReadFile(filepath.Join(dir, "marca.txt")); err != nil || string(b) != "hecho" {
			t.Errorf("the tool did not run: %q, %v; %q", b, err, got)
		}
	})

	for name, source := range map[string]string{
		"que no compila":       "esto no es (",
		"que no registra nada": "export default function () {}\n",
	} {
		t.Run("extensión "+name+" no abre", func(t *testing.T) {
			c, _ := start(t, []byte(source))
			if err := c.s.Ready(); !errors.Is(err, ErrNoPermissions) {
				t.Fatalf("Ready = %v", err)
			}
		})
	}
}
