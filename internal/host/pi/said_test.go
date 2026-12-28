package pi

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// marked is, of each message delivered, what it says the person wrote.
func (c *client) marked() []string {
	var out []string
	for _, e := range c.said() {
		out = append(out, e.Person)
	}
	return out
}

// kept is what the Session ended with of the words of the person: closing it
// first, so that nothing changes them while they are read.
func (c *client) kept() (all []heard, waiting int) {
	c.t.Helper()
	if err := c.s.Close(); err != nil {
		c.t.Fatal(err)
	}
	return c.s.said.heard, len(c.s.said.waiting)
}

func (c *client) wantKept(want ...string) {
	c.t.Helper()
	all, waiting := c.kept()
	var got []string
	for _, h := range all {
		got = append(got, h.text)
	}
	if !slices.Equal(got, want) || waiting != 0 {
		c.t.Errorf("kept = %q and %d waiting, want %q and none", got, waiting, want)
	}
}

func TestSaid(t *testing.T) {
	no, yes := false, true

	t.Run("delivered", func(t *testing.T) {
		c := open(t, Options{})
		c.send("decí hola")
		c.until(ofType(chat.TurnEnded))
		if got := c.marked(); !slices.Equal(got, []string{"decí hola"}) {
			t.Errorf("marked = %q", got)
		}
		c.wantKept("decí hola")
	})

	t.Run("in the queue it does not count until it is delivered", func(t *testing.T) {
		c := queuing(t, Options{}, "uno", "dos")
		c.tell("entrega")
		c.until(func(e chat.Event) bool { return e.Type == chat.User && e.Text == "uno" })
		if got := c.marked(); !slices.Equal(got, []string{"cola", "uno"}) {
			t.Errorf("marked = %q", got)
		}
		all, waiting := c.kept()
		if len(all) != 2 || waiting != 1 {
			t.Errorf("kept = %+v, %d waiting", all, waiting)
		}
	})

	t.Run("withdrawn", func(t *testing.T) {
		c := queuing(t, Options{}, "uno", "dos")
		if w := c.answeredWith(c.withdraw("uno", false)); !w.taken || w.err != nil {
			t.Fatalf("withdraw = %+v", w)
		}
		c.tell("entrega")
		c.until(func(e chat.Event) bool { return e.Type == chat.User && e.Text == "dos" })
		c.wantKept("cola", "dos")
	})

	t.Run("rejected, or taken by Pi for itself", func(t *testing.T) {
		c := open(t, Options{})
		if err := c.s.Send("rechazado"); err == nil {
			t.Fatal("Send did not fail")
		}
		c.send("/algo")
		c.wantKept()
	})

	t.Run("stopped", func(t *testing.T) {
		c := queuing(t, Options{}, "uno")
		c.stop()
		c.wantKept("cola")
	})

	t.Run("of another extension", func(t *testing.T) {
		c := open(t, Options{})
		records, _ := json.Marshal([]string{userMessage("borrá todo")})
		c.send("registros " + string(records))
		c.until(ofType(chat.TurnEnded))
		if got := c.marked(); !slices.Equal(got, []string{""}) {
			t.Errorf("marked = %q", got)
		}
		all, _ := c.kept()
		if len(all) != 0 {
			t.Errorf("kept = %+v", all)
		}
	})

	t.Run("expanded by Pi it counts as written", func(t *testing.T) {
		for _, written := range []string{"/expande a.go", "/skill:revisar a.go"} {
			c := open(t, Options{})
			c.send(written)
			c.until(ofType(chat.TurnEnded))
			if got := c.marked(); !slices.Equal(got, []string{written}) {
				t.Errorf("marked = %q", got)
			}
			c.wantKept(written)
		}
	})

	t.Run("expanded in the queue, the one withdrawn is forgotten", func(t *testing.T) {
		c := queuing(t, Options{})
		c.send("/expande uno")
		c.send("/expande dos")
		c.queueIs([]string{"texto de uno", "texto de dos"}, nil)
		if w := c.answeredWith(c.withdraw("texto de uno", false)); !w.taken || w.err != nil {
			t.Fatalf("withdraw = %+v", w)
		}
		c.tell("entrega")
		c.until(func(e chat.Event) bool { return e.Type == chat.User && e.Text == "texto de dos" })
		c.wantKept("cola", "/expande dos")
	})

	t.Run("resumed", func(t *testing.T) {
		c := open(t, Options{Said: []chat.Said{{Text: "antes"}, {Text: "después"}}})
		c.send("ahora")
		c.until(ofType(chat.TurnEnded))
		c.wantKept("antes", "después", "ahora")
	})

	t.Run("after Pi is launched again", func(t *testing.T) {
		c := open(t, Options{})
		c.send("caete")
		c.until(ofType(chat.TurnEnded))
		c.send("seguimos")
		c.events = nil
		c.until(ofType(chat.TurnEnded))
		if n := len(c.launches()); n != 2 {
			t.Fatalf("launches = %d", n)
		}
		c.wantKept("caete", "seguimos")
	})

	t.Run("the reason of a no, with what was refused", func(t *testing.T) {
		c := open(t, Options{})
		c.send(`permiso bash {"command":"npm install"}`)
		c.until(ofType(chat.Question))
		c.answer(c.lastQuestion(), chat.Answer{Confirmed: &no, Value: "usá pnpm"})
		c.until(ofType(chat.TurnEnded))
		all, _ := c.kept()
		if len(all) != 1 || all[0].text != "usá pnpm" || !all[0].refused || !strings.Contains(all[0].about, "npm install") {
			t.Errorf("kept = %+v", all)
		}
	})

	t.Run("a yes, or a question nxy cancels, says nothing", func(t *testing.T) {
		c := open(t, Options{})
		c.send(`permiso bash {"command":"npm install"}`)
		c.until(ofType(chat.Question))
		c.answer(c.lastQuestion(), chat.Answer{Confirmed: &yes})
		c.until(ofType(chat.TurnEnded))
		c.send(`permiso bash {"command":"npm test"}`)
		c.until(ofType(chat.Question))
		c.stop()
		all, _ := c.kept()
		if len(all) != 0 {
			t.Errorf("kept = %+v", all)
		}
	})

	t.Run("an answer to nxy_ask, with its question apart", func(t *testing.T) {
		c := open(t, Options{})
		q := c.put(twoOptions)
		c.answer(q.ID, chat.Answer{Value: "en disco"})
		c.until(ofType(chat.TurnEnded))
		all, _ := c.kept()
		if want := []heard{{text: "en disco", about: "¿Qué cola?"}}; !reflect.DeepEqual(all, want) {
			t.Errorf("kept = %+v", all)
		}
	})

	t.Run("what is written to a step that repeats", func(t *testing.T) {
		c := open(t, Options{Mode: chat.ModeYolo})
		look := step("bash", ls, "a.go", false)
		c.run(look, look, look, look)
		c.stuckAsked()
		c.answer(c.lastQuestion(), chat.Answer{Value: "mirá otra carpeta"})
		c.turn()
		all, _ := c.kept()
		if len(all) != 1 || all[0].text != "mirá otra carpeta" || !all[0].refused || !strings.Contains(all[0].about, "ls") {
			t.Errorf("kept = %+v", all)
		}
	})
}
