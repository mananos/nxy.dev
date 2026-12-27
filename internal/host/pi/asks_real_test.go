package pi

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// realChat opens a chat with the installed Pi and the provider of testdata,
// which needs no account and calls no model. It only runs on request:
// NXY_PI_TREE=1.
func realChat(t *testing.T) *client {
	t.Helper()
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
	s, err := Open(Options{
		Dir: dir, Model: "prueba/prueba", Words: es,
		Env:  []string{"PI_CODING_AGENT_DIR=" + agent, "PI_OFFLINE=1"},
		argv: append(install.Argv(), "--extension", provider),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() }) // runs before the folders are removed
	return &client{t: t, s: s}
}

func (c *client) take(e chat.Event, ok bool) {
	c.t.Helper()
	if !ok {
		c.t.Fatalf("events closed: %+v", c.events)
	}
	c.events = append(c.events, e)
	c.chat.Apply(e)
}

// waits is until with the time the installed Pi takes.
func (c *client) waits(match func(chat.Event) bool) chat.Event {
	c.t.Helper()
	timeout := time.After(treeWait)
	for {
		select {
		case e, ok := <-c.s.Events():
			c.take(e, ok)
			if match(e) {
				return e
			}
		case <-timeout:
			c.t.Fatalf("no event: %+v", c.events)
		}
	}
}

// replies waits for the turn to end and returns what the model said from the
// item from on.
func (c *client) replies(from int) string {
	c.t.Helper()
	c.waits(ofType(chat.TurnEnded))
	var out []string
	for _, it := range c.chat.Items[from:] {
		if it.Kind == chat.KindText {
			out = append(out, it.Text)
		}
	}
	return strings.Join(out, "\n")
}

const realAsk = `nxy_ask {"question":"¿Qué base usamos?","options":[{"label":"SQLite","about":"Un archivo"},{"label":"Postgres","about":"Un servidor"}]}`

// TestPiAsk checks in the installed Pi that the tools of the work are declared
// to the model without memory, that the question reaches the person and the
// answer the model, and that neither of the two is a step or asks permission.
func TestPiAsk(t *testing.T) {
	c := realChat(t)
	c.send("herramientas")
	if got := c.replies(0); !strings.Contains(got, "nxy_ask") || !strings.Contains(got, "nxy_tasks") {
		t.Fatalf("declared: %q", got)
	}

	for answer, want := range map[string]string{
		"SQLite":     "La persona eligió: SQLite",
		"una propia": "La persona contestó con sus palabras: una propia",
	} {
		from := len(c.chat.Items)
		c.send(realAsk)
		e := c.waits(ofType(chat.Question))
		if q := e.Question; q.Kind != chat.AskSelect || !q.Own || !slices.Equal(q.Options, []string{"SQLite", "Postgres"}) {
			t.Fatalf("question = %+v", q)
		}
		c.answer(e.ID, chat.Answer{Value: answer})
		if got := c.replies(from); !strings.Contains(got, want) {
			t.Errorf("the model got %q, want %q", got, want)
		}
	}

	from, asked := len(c.chat.Items), c.count(chat.Question)
	c.send(`nxy_tasks {"tasks":[{"text":"leer","state":"done"},{"text":"probar","state":"in_progress"}]}`)
	if got := c.replies(from); !strings.Contains(got, "1 de 2") {
		t.Errorf("nxy_tasks: %q", got)
	}
	want := []chat.Task{{Text: "leer", State: chat.TaskDone}, {Text: "probar", State: chat.TaskActive}}
	if !slices.Equal(c.chat.Tasks, want) {
		t.Errorf("tasks = %+v", c.chat.Tasks)
	}
	if c.count(chat.Question) != asked || c.count(chat.ToolStarted) != 0 {
		t.Errorf("events = %+v", c.events)
	}
}

// TestPiQueue takes one of three messages out of the queue of the installed Pi,
// with a tool under way: the others reach the model in their order.
func TestPiQueue(t *testing.T) {
	c := realChat(t)
	c.send(realAsk)
	question := c.waits(ofType(chat.Question))
	for _, text := range []string{"uno", "dos", "tres"} {
		c.send(text)
	}
	queued := func(want ...string) {
		t.Helper()
		if !slices.Equal(c.chat.Queue.Steering, want) {
			c.waits(func(chat.Event) bool { return slices.Equal(c.chat.Queue.Steering, want) })
		}
	}
	queued("uno", "dos", "tres")

	got := make(chan withdrawn, 1)
	go func() {
		taken, err := c.s.Withdraw("dos", false)
		got <- withdrawn{taken, err}
	}()
	timeout := time.After(treeWait)
	for out := false; !out; {
		select {
		case w := <-got:
			if !w.taken || w.err != nil {
				t.Fatalf("withdraw = %+v", w)
			}
			out = true
		case e, ok := <-c.s.Events():
			c.take(e, ok)
		case <-timeout:
			t.Fatalf("Withdraw did not return: %+v", c.events)
		}
	}
	queued("uno", "tres")

	from := len(c.chat.Items)
	c.answer(question.ID, chat.Answer{Value: "SQLite"})
	c.replies(from)
	var said []string
	for _, e := range c.events {
		if e.Type == chat.User && e.Text != realAsk {
			said = append(said, e.Text)
		}
	}
	if !slices.Equal(said, []string{"uno", "tres"}) {
		t.Errorf("delivered %q", said)
	}
}
