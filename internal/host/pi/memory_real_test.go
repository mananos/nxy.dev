package pi

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// TestPiMemory checks in the installed Pi, with the provider of testdata, that
// the model gets what the chat knows and the tools of the memory, the same
// after saving and after a relaunch, and that what it saves arrives. It only
// runs on request: NXY_PI_TREE=1.
func TestPiMemory(t *testing.T) {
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
	m := &fakeMemory{}
	dir, agent := t.TempDir(), t.TempDir()
	s, err := Open(Options{
		Dir: dir, Model: "prueba/prueba", Words: es, Brief: "REGLA-ZAFIRO", Memory: m,
		Env:  []string{"PI_CODING_AGENT_DIR=" + agent, "PI_OFFLINE=1"},
		argv: append(install.Argv(), "--extension", provider),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() }) // runs before the folders are removed
	c := &client{t: t, s: s}

	yes := true
	// say sends a message, answers yes to a rule and returns what the model said.
	say := func(message string) string {
		t.Helper()
		from := len(c.chat.Items)
		c.send(message)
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
					if e.Question.Kind != chat.AskConfirm {
						t.Fatalf("%s asked: %+v", message, e.Question)
					}
					c.answer(e.ID, chat.Answer{Confirmed: &yes})
				case chat.TurnEnded:
					var out []string
					for _, it := range c.chat.Items[from:] {
						if it.Kind == chat.KindText && it.Text != message {
							out = append(out, it.Text)
						}
					}
					return strings.Join(out, "\n")
				}
			case <-timeout:
				t.Fatalf("the turn did not end: %+v", c.events)
			}
		}
	}

	given := say("memoria")
	var got struct {
		Section string
		Tools   [][]any
	}
	if err := json.Unmarshal([]byte(given), &got); err != nil {
		t.Fatalf("%q: %v", given, err)
	}
	var names []any
	for _, tool := range got.Tools {
		names = append(names, tool[0])
	}
	if !strings.Contains(got.Section, "REGLA-ZAFIRO") || !slices.Equal(names, []any{"nxy_ask", "nxy_learn", "nxy_locate", "nxy_output", "nxy_recall", "nxy_rule", "nxy_tasks"}) {
		t.Fatalf("the model was given %q", given)
	}

	if out := say(`nxy_learn {"text":"la cola se vacia sola"}`); !strings.Contains(out, "A7") {
		t.Errorf("nxy_learn: %q", out)
	}
	if out := say(`nxy_rule {"text":"en centavos","question":"montos?"}`); !strings.Contains(out, "K3") {
		t.Errorf("nxy_rule: %q", out)
	}
	if out := say(`nxy_recall {"query":"montos"}`); !strings.Contains(out, "K1: los montos van en centavos") {
		t.Errorf("nxy_recall: %q", out)
	}
	learned, rules := m.saved()
	if !slices.Equal(learned, []string{"la cola se vacia sola"}) || !slices.Equal(rules, []string{"en centavos|montos?"}) {
		t.Errorf("saved %q and %q", learned, rules)
	}
	if again := say("memoria"); again != given {
		t.Errorf("after saving the model was given %q", again)
	}
	if err := c.s.Restart(); err != nil {
		t.Fatal(err)
	}
	if err := c.s.Ready(); err != nil {
		t.Fatal(err)
	}
	if again := say("memoria"); again != given {
		t.Errorf("after a relaunch the model was given %q", again)
	}
}
