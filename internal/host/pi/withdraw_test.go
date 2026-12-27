package pi

import (
	"slices"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// tell makes the fake, in its mode of the queue, do something: see fakeQueue.
func (c *client) tell(what string) {
	c.t.Helper()
	if err := c.s.SetEffort("cola " + what); err != nil {
		c.t.Fatalf("tell %q: %v", what, err)
	}
}

func (c *client) withdraw(text string, later bool) <-chan withdrawn {
	got := make(chan withdrawn, 1)
	go func() {
		taken, err := c.s.Withdraw(text, later)
		got <- withdrawn{taken, err}
	}()
	return got
}

func (c *client) answeredWith(got <-chan withdrawn) withdrawn {
	c.t.Helper()
	select {
	case w := <-got:
		return w
	case <-time.After(testWait):
		c.t.Fatal("Withdraw did not return")
		return withdrawn{}
	}
}

// queueIs reads events until the queue is that one.
func (c *client) queueIs(steering, followUp []string) {
	c.t.Helper()
	is := func() bool {
		return slices.Equal(c.chat.Queue.Steering, steering) && slices.Equal(c.chat.Queue.FollowUp, followUp)
	}
	if !is() {
		c.until(func(chat.Event) bool { return is() })
	}
}

// queuing opens a chat in the middle of a response, with those messages waiting.
func queuing(t *testing.T, o Options, texts ...string) *client {
	t.Helper()
	o.grace = testWait
	c := open(t, o)
	c.send("cola")
	for _, text := range texts {
		c.send(text)
	}
	c.queueIs(texts, nil)
	return c
}

// after are the messages and the clear_queue Pi got, from the clear_queue on.
func (c *client) after() []string {
	var out []string
	for _, e := range c.received() {
		switch {
		case e.Type == "clear_queue":
			out = append(out, e.Type)
		case out != nil && e.Message != "":
			out = append(out, e.Message)
		}
	}
	return out
}

func TestWithdraw(t *testing.T) {
	t.Run("the others stay in their order, with their images, and the turn goes on", func(t *testing.T) {
		c := queuing(t, Options{}, "uno", "dos")
		image := chat.Image{Picture: chat.Picture{Name: "a.png"}, Type: "image/png", Data: []byte("img")}
		if err := c.s.Send("mira [image 1]", image); err != nil {
			t.Fatal(err)
		}
		c.send("uno")
		if err := c.s.SendLater("cuatro"); err != nil {
			t.Fatal(err)
		}
		c.queueIs([]string{"uno", "dos", "mira [image 1]", "uno"}, []string{"cuatro"})
		c.events = nil
		if w := c.answeredWith(c.withdraw("uno", false)); !w.taken || w.err != nil {
			t.Fatalf("withdraw = %+v", w)
		}
		c.queueIs([]string{"uno", "dos", "mira [image 1]"}, []string{"cuatro"})
		if n := c.count(chat.Queue); n != 1 {
			t.Errorf("queues = %d: %+v", n, c.events)
		}
		want := []string{"clear_queue", "uno", "dos", "mira [image 1]", "cuatro"}
		if got := c.after(); !slices.Equal(got, want) {
			t.Errorf("sent = %q", got)
		}
		if c.commands("abort") != 0 || c.count(chat.TurnEnded) != 0 {
			t.Errorf("events = %+v, sent = %+v", c.events, c.received())
		}
		images := 0 // once when it was sent and once when it was put back
		for _, e := range c.received() {
			for _, i := range e.Images {
				if string(i.Data) == "img" {
					images++
				}
			}
		}
		if images != 2 {
			t.Errorf("images sent = %d", images)
		}
		c.tell("entrega")
		c.tell("entrega")
		c.tell("entrega")
		c.until(func(e chat.Event) bool { return e.Type == chat.User && e.Text == "mira [image 1]" })
		if got := c.events[len(c.events)-1].Images; !slices.Equal(got, []chat.Picture{image.Picture}) {
			t.Errorf("delivered = %+v", got)
		}
	})

	t.Run("one that was already used", func(t *testing.T) {
		c := queuing(t, Options{}, "uno", "dos")
		c.tell("entrega")
		c.queueIs([]string{"dos"}, nil)
		if w := c.answeredWith(c.withdraw("uno", false)); w.taken || w.err != nil {
			t.Errorf("withdraw = %+v", w)
		}
		if w := c.answeredWith(c.withdraw("dos", true)); w.taken || w.err != nil {
			t.Errorf("of the other queue = %+v", w)
		}
		if n := c.commands("clear_queue"); n != 0 {
			t.Errorf("clear_queue = %d", n)
		}
	})

	for _, tc := range []struct {
		name, text string
		taken      bool
		left       []string
	}{
		{"waits for the next response and finds it used", "uno", false, []string{"dos"}},
		{"waits for the next response and takes another", "dos", true, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := queuing(t, Options{}, "uno", "dos")
			c.tell("fin respuesta")
			got := c.withdraw(tc.text, false)
			time.Sleep(200 * time.Millisecond)
			if n := c.commands("clear_queue"); n != 0 {
				t.Fatalf("clear_queue with nothing going on: %d", n)
			}
			sent := make(chan error, 1)
			go func() { sent <- c.s.Send("cinco") }()
			time.Sleep(200 * time.Millisecond)
			if slices.ContainsFunc(c.received(), func(e fakeEntry) bool { return e.Message == "cinco" }) {
				t.Fatal("a message went ahead of the withdrawal")
			}
			c.tell("entrega")
			c.tell("respuesta")
			if w := c.answeredWith(got); w.taken != tc.taken || w.err != nil {
				t.Errorf("withdraw = %+v", w)
			}
			if err := <-sent; err != nil {
				t.Fatal(err)
			}
			c.queueIs(append(slices.Clone(tc.left), "cinco"), nil)
		})
	}

	t.Run("an open tool is enough, and so is the end of the turn", func(t *testing.T) {
		c := queuing(t, Options{}, "uno", "dos")
		c.tell("fin respuesta")
		c.tell("herramienta")
		if w := c.answeredWith(c.withdraw("uno", false)); !w.taken || w.err != nil {
			t.Errorf("with a tool = %+v", w)
		}
		c.queueIs([]string{"dos"}, nil)
		c.tell("fin herramienta")
		got := c.withdraw("dos", false)
		time.Sleep(200 * time.Millisecond)
		c.tell("fin")
		if w := c.answeredWith(got); !w.taken || w.err != nil {
			t.Errorf("at the end = %+v", w)
		}
		c.queueIs(nil, nil)
	})

	t.Run("a stop in the middle gives back what was not put back", func(t *testing.T) {
		c := queuing(t, Options{}, "uno", "lento dos", "tres")
		got := c.withdraw("uno", false)
		c.logged(func(e fakeEntry) bool { return e.Type == "clear_queue" })
		for end := time.Now().Add(testWait); !slices.Equal(c.after(), []string{"clear_queue", "lento dos"}); {
			if time.Now().After(end) {
				t.Fatalf("sent = %q", c.after())
			}
			time.Sleep(10 * time.Millisecond)
		}
		q := c.stop()
		if !slices.Equal(q.Steering, []string{"lento dos", "tres"}) || len(q.FollowUp) != 0 {
			t.Errorf("queue = %+v", q)
		}
		if w := c.answeredWith(got); !w.taken || w.err != nil {
			t.Errorf("withdraw = %+v", w)
		}
		c.stopped()
		c.queueIs(nil, nil)
		if slices.Contains(c.after(), "tres") {
			t.Errorf("put back after the stop: %q", c.after())
		}
	})

	t.Run("a Pi that dies answers with an error", func(t *testing.T) {
		c := queuing(t, Options{}, "uno", "dos")
		c.tell("morir")
		if w := c.answeredWith(c.withdraw("uno", false)); w.taken || w.err == nil {
			t.Errorf("withdraw = %+v", w)
		}
		c.until(ofType(chat.TurnEnded))
		c.queueIs(nil, nil)
	})
}
